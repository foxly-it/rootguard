#!/usr/bin/env bash
set -Eeuo pipefail

repository_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -f -- "$tmp"/bin/docker "$tmp"/images "$tmp"/repo/scripts/check-alpine-pins.sh "$tmp"/repo/a/Dockerfile "$tmp"/repo/b/Dockerfile; rmdir -- "$tmp"/bin "$tmp"/repo/scripts "$tmp"/repo/a "$tmp"/repo/b "$tmp"/repo "$tmp"' EXIT
mkdir -p "$tmp/bin" "$tmp/repo/scripts" "$tmp/repo/a" "$tmp/repo/b"
cp "$repository_dir/scripts/check-alpine-pins.sh" "$tmp/repo/scripts/"

# Stub docker: records the platform and image it was asked to run, answers
# per package and platform. "skew*" modes model #872: x86_64 already has a
# newer build that aarch64 does not serve yet.
cat >"$tmp/bin/docker" <<'EOF'
#!/usr/bin/env bash
platform=""; after=0; want_platform=0
for arg in "$@"; do
  if (( after )); then
    arch="${platform#*/}"
    [[ "$PIN_TEST_MODE:$arch" == arm-down:arm64 ]] && exit 125
    case "$arg:$PIN_TEST_MODE" in
      libssl3:drift|libcrypto3:drift) v=3.5.10-r0 ;;
      libssl3:skew*|libcrypto3:skew*) if [[ "$arch" == amd64 ]]; then v=3.5.10-r0; else v=3.5.9-r0; fi ;;
      libssl3:*|libcrypto3:*) v=3.5.9-r0 ;;
      curl:curl-only|curl:skew-drift) v=8.23.0-r0 ;;
      curl:*|libcurl:*) v=8.22.0-r0 ;;
      tiff:missing) v="" ;;
      tiff:arm-missing) if [[ "$arch" == amd64 ]]; then v=4.7.2-r0; else v=""; fi ;;
      tiff:*) v=4.7.2-r0 ;;
      *) exit 3 ;;
    esac
    printf '%s=%s\n' "$arg" "$v"
  elif (( want_platform )); then platform="$arg"; want_platform=0
  elif [[ "$arg" == "--platform" ]]; then want_platform=1
  elif [[ "$arg" == "--" ]]; then after=1
  elif [[ "$arg" == *@sha256:* ]]; then echo "$platform $arg" >>"$PIN_TEST_IMAGES"
  fi
done
EOF
chmod +x "$tmp/bin/docker"
export PATH="$tmp/bin:$PATH" PIN_TEST_IMAGES="$tmp/images"
unset ALPINE_PIN_PLATFORMS

write_fixtures() {
  cat >"$tmp/repo/a/Dockerfile" <<'EOF'
FROM golang:1-alpine@sha256:builder AS builder
FROM docker:29-cli@sha256:runtime
# libssl3=3.5.0-r0 in a comment must be ignored
RUN apk add --no-cache \
        libssl3=3.5.9-r0 libcrypto3=3.5.9-r0 \
    && true
EOF
  cat >"$tmp/repo/b/Dockerfile" <<'EOF'
FROM nginx:1-alpine@sha256:nginx
RUN apk add --no-cache \
        libcurl=8.22.0-r0 curl=8.22.0-r0 \
        tiff=4.7.2-r0
EOF
  : >"$PIN_TEST_IMAGES"
}
run() { (cd "$tmp/repo" && PIN_TEST_MODE="$1" ./scripts/check-alpine-pins.sh "${@:2}" a/Dockerfile b/Dockerfile); }
fail() { echo "FAIL: $*" >&2; exit 1; }

write_fixtures
out="$(run current)" || fail "current pins should exit 0"
grep -q "All apk pins are current." <<<"$out" || fail "missing all-clear message"
expected_images=$'linux/amd64 docker:29-cli@sha256:runtime\nlinux/arm64 docker:29-cli@sha256:runtime'
expected_images+=$'\nlinux/amd64 nginx:1-alpine@sha256:nginx\nlinux/arm64 nginx:1-alpine@sha256:nginx'
[[ "$(cat "$PIN_TEST_IMAGES")" == "$expected_images" ]] \
  || fail "wrong platforms or base images: $(tr '\n' ' ' <"$PIN_TEST_IMAGES")"

write_fixtures
set +e; out="$(run drift)"; rc=$?; set -e
(( rc == 1 )) || fail "drift should exit 1, got $rc"
grep -q "DRIFT  libssl3: pinned=3.5.9-r0 newest=3.5.10-r0" <<<"$out" || fail "drift not reported"
grep -q "libssl3=3.5.9-r0 libcrypto3=3.5.9-r0" "$tmp/repo/a/Dockerfile" || fail "report-only run modified the Dockerfile"

write_fixtures
run drift --fix >/dev/null || fail "--fix should exit 0"
grep -q "libssl3=3.5.10-r0 libcrypto3=3.5.10-r0 \\\\" "$tmp/repo/a/Dockerfile" || fail "multi-pin line not rewritten"
grep -q "libssl3=3.5.0-r0 in a comment" "$tmp/repo/a/Dockerfile" || fail "comment was rewritten"
grep -q "tiff=4.7.2-r0" "$tmp/repo/b/Dockerfile" || fail "current pin changed"

# #767: a pin must only match its own name - "curl=" also occurs inside
# "libcurl=", and only curl moves here.
write_fixtures
run curl-only --fix >/dev/null || fail "curl-only --fix should exit 0"
grep -q "libcurl=8.22.0-r0 curl=8.23.0-r0 \\\\" "$tmp/repo/b/Dockerfile" \
  || fail "curl fix touched libcurl: $(grep curl "$tmp/repo/b/Dockerfile")"

write_fixtures
set +e; run missing --fix >/dev/null 2>&1; rc=$?; set -e
(( rc == 2 )) || fail "missing repository version should exit 2, got $rc"

# #872: a build only one architecture serves is no fix. The pin stays, the
# run reports SKEW, and SKEW alone is no drift.
write_fixtures
out="$(run skew --fix)" || fail "skew alone should exit 0"
grep -q "SKEW   libssl3: pinned=3.5.9-r0 amd64=3.5.10-r0 arm64=3.5.9-r0" <<<"$out" \
  || fail "skew not reported: $out"
grep -q "DRIFT" <<<"$out" && fail "skewed pin reported as drift: $out"
grep -q "2 pin(s) left as is" <<<"$out" || fail "missing skew summary: $out"
grep -q "libssl3=3.5.9-r0 libcrypto3=3.5.9-r0 \\\\" "$tmp/repo/a/Dockerfile" \
  || fail "skewed pins were rewritten: $(grep libssl3 "$tmp/repo/a/Dockerfile")"

# ...while drift every architecture agrees on still exits 1 and gets fixed.
write_fixtures
set +e; out="$(run skew-drift)"; rc=$?; set -e
(( rc == 1 )) || fail "drift next to skew should exit 1, got $rc"
grep -q "DRIFT  curl: pinned=8.22.0-r0 newest=8.23.0-r0" <<<"$out" || fail "drift next to skew not reported"
write_fixtures
run skew-drift --fix >/dev/null || fail "skew-drift --fix should exit 0"
grep -q "libcurl=8.22.0-r0 curl=8.23.0-r0 \\\\" "$tmp/repo/b/Dockerfile" || fail "drift next to skew not fixed"
grep -q "libssl3=3.5.9-r0 libcrypto3=3.5.9-r0 \\\\" "$tmp/repo/a/Dockerfile" || fail "skewed pins rewritten next to drift"

write_fixtures
set +e; run arm-missing >/dev/null 2>&1; rc=$?; set -e
(( rc == 2 )) || fail "a package one architecture lacks should exit 2, got $rc"

# A failed run on the second platform keeps docker's own code (no QEMU, pull error).
write_fixtures
set +e; run arm-down --fix >/dev/null 2>&1; rc=$?; set -e
(( rc == 125 )) || fail "docker failure on arm64 should exit 125, got $rc"
grep -q "libssl3=3.5.9-r0 libcrypto3=3.5.9-r0 \\\\" "$tmp/repo/a/Dockerfile" || fail "failed run modified the Dockerfile"

# ALPINE_PIN_PLATFORMS narrows the check, e.g. for a local run without QEMU.
write_fixtures
set +e
out="$(cd "$tmp/repo" && ALPINE_PIN_PLATFORMS=linux/amd64 PIN_TEST_MODE=skew ./scripts/check-alpine-pins.sh a/Dockerfile b/Dockerfile)"
rc=$?
set -e
(( rc == 1 )) || fail "amd64-only run should see plain drift, got $rc"
grep -q "DRIFT  libssl3: pinned=3.5.9-r0 newest=3.5.10-r0" <<<"$out" || fail "amd64-only drift not reported"
grep -q "linux/arm64" "$PIN_TEST_IMAGES" && fail "amd64-only run still queried arm64"

echo "All check-alpine-pins.sh tests passed."
