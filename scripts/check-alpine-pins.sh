#!/usr/bin/env bash
# Alpine counterpart of check-debian-pins.sh (#712): checks every exact
# `apk add pkg=ver-rN` pin in the given Dockerfiles against the newest build
# the final-stage base image's own repository serves. Alpine's mirrors drop
# superseded builds, so a stale pin breaks the build outright ("unable to
# select packages") - found live four times before this existed.
#
# Every pin is checked once per published platform: Alpine builds each
# architecture separately, and one can fall behind the other for days.
# Found live 2026-12-17 (#872): x86_64 got BusyBox 1.38.0-r13 while aarch64
# stalled on r9, the amd64-only check moved the pin to r13, and the arm64
# build broke. When the platforms disagree on the newest build, no pin
# installs everywhere, so the pin stays as it is and is reported as SKEW
# instead of DRIFT. SKEW alone does not change the exit code: it clears up
# once the lagging architecture catches up, and the next run then fixes the
# drift as usual.
#
# Usage: ./scripts/check-alpine-pins.sh [--fix] [Dockerfile...]
#   (defaults to Core, Updater and Blockpage)
# ALPINE_PIN_PLATFORMS overrides the platform list (space-separated, default
# "linux/amd64 linux/arm64", the platforms release-alpha.yml publishes).
# Querying a foreign architecture needs QEMU binfmt (docker/setup-qemu-action).
# Exit codes: 0=current/fixed, 1=fixable drift, 2=unfixable repository data;
# operational failures such as docker pull errors retain their own code.
set -Eeuo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
fix=0
[[ "${1:-}" == "--fix" ]] && { fix=1; shift; }
(( $# )) || set -- rootguard-core/Dockerfile rootguard-updater/Dockerfile rootguard-blockpage/Dockerfile
read -r -a platforms <<<"${ALPINE_PIN_PLATFORMS:-linux/amd64 linux/arm64}"
if (( ${#platforms[@]} == 0 )); then
  echo "ERROR  ALPINE_PIN_PLATFORMS is empty" >&2
  exit 2
fi

status=0
skewed=0
for dockerfile in "$@"; do
  # Final stage's base: the last literal FROM line.
  base="$(awk '/^FROM / {b=$2} END {print b}' "${dockerfile}")"
  mapfile -t pins < <(grep -vE '^[[:space:]]*#' "${dockerfile}" \
    | grep -oE '[a-z0-9][a-z0-9._+-]*=[0-9][A-Za-z0-9._+~]*-r[0-9]+' | sort -u)
  if [[ -z "${base}" || "${#pins[@]}" -eq 0 ]]; then
    echo "ERROR  ${dockerfile}: no base image or apk pins found - check the parsing" >&2
    exit 2
  fi
  echo "${dockerfile}: ${#pins[@]} pin(s) against ${base} (${platforms[*]})"

  # newest[i]: "pkg=version" lines as platforms[i]'s variant of the base sees them.
  # A plain assignment, so a failed docker run (pull error, no QEMU) still
  # stops the script with its own exit code under set -e.
  newest=()
  for platform in "${platforms[@]}"; do
    answer="$(docker run --rm --platform "${platform}" --entrypoint sh "${base}" -c '
      apk update -q >/dev/null 2>&1
      for pkg do
        printf "%s=%s\n" "$pkg" "$(apk policy "$pkg" 2>/dev/null \
          | awk "/^  [^ ]/ {v=\$1; sub(/:\$/, \"\", v)} /:\\/\\// {c=v} END {print c}")"
      done
    ' -- "${pins[@]%%=*}")"
    newest+=("${answer}")
  done

  expressions=()
  for pin in "${pins[@]}"; do
    name="${pin%%=*}" pinned="${pin#*=}"
    candidate="" missing=0 skew=0
    seen=()
    for i in "${!platforms[@]}"; do
      version="$(awk -F= -v n="${name}" '$1 == n {print $2; exit}' <<<"${newest[i]}")"
      if [[ -z "${version}" ]]; then
        echo "ERROR  ${name}: no repository version found for ${platforms[i]}" >&2; missing=1; continue
      fi
      seen+=("${platforms[i]#*/}=${version}")
      if [[ -z "${candidate}" ]]; then candidate="${version}"
      elif [[ "${version}" != "${candidate}" ]]; then skew=1
      fi
    done
    if (( missing )); then status=2; continue; fi
    if (( skew )); then
      echo "SKEW   ${name}: pinned=${pinned} ${seen[*]} - newest builds differ by architecture, pin left as is"
      skewed=$(( skewed + 1 ))
      continue
    fi
    [[ "${candidate}" == "${pinned}" ]] && continue
    echo "DRIFT  ${name}: pinned=${pinned} newest=${candidate}"
    (( status )) || status=1
    # Whole tokens only (#767): "curl=" also occurs inside "libcurl=".
    pattern="${name//./\\.}=${pinned//./\\.}"
    expressions+=(-e "s#(^|[[:space:]])${pattern//+/\\+}([[:space:]]|\$)#\\1${name}=${candidate}\\2#g")
  done

  # Rewrite via a same-directory temp file so a failed run never leaves a
  # half-edited Dockerfile behind.
  if (( fix && ${#expressions[@]} )) && [[ "${status}" -ne 2 ]]; then
    tmp="$(mktemp "${dockerfile}.tmp.XXXXXX")"
    sed -E "${expressions[@]}" "${dockerfile}" >"${tmp}" && mv -- "${tmp}" "${dockerfile}"
    echo "FIXED  ${dockerfile}"
  fi
done

if (( status == 0 && skewed )); then
  echo "No apk pin to move; ${skewed} pin(s) left as is because the architectures disagree (SKEW above)."
elif (( status == 0 )); then echo "All apk pins are current."
elif (( fix && status == 1 )); then status=0
fi
exit "${status}"
