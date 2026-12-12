#!/usr/bin/env bash
set -Eeuo pipefail

script_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf -- "$tmp"' EXIT

fail() { echo "FAIL: $*" >&2; exit 1; }

a="sha256:$(printf 'a%.0s' {1..64})"
b="sha256:$(printf 'b%.0s' {1..64})"
pin="FROM ghcr.io/sigstore/cosign/cosign:v3.1.6@${a} AS cosign"

# repo <name> <core lines> <updater lines>: a checkout with just the two
# Dockerfiles, each followed by an unrelated stage.
repo() {
  mkdir -p "$tmp/$1/rootguard-core" "$tmp/$1/rootguard-updater"
  printf '%s\nFROM alpine:3.25 AS runtime\n' "$2" >"$tmp/$1/rootguard-core/Dockerfile"
  printf '%s\nFROM alpine:3.25 AS runtime\n' "$3" >"$tmp/$1/rootguard-updater/Dockerfile"
}
# expect <name> <exit code> <printed version>
expect() {
  local out rc=0
  out="$("$script_dir/cosign-version.sh" "$tmp/$1" 2>/dev/null)" || rc=$?
  (( rc == $2 )) || fail "$1: exit ${rc}, want $2"
  [[ "$out" == "$3" ]] || fail "$1: printed '${out}', want '$3'"
}

repo same "$pin" "$pin"
expect same 0 v3.1.6
repo platform "FROM --platform=\$BUILDPLATFORM ghcr.io/sigstore/cosign/cosign:v3.1.6@${a} AS cosign" "$pin"
expect platform 0 v3.1.6
repo comment "# FROM ghcr.io/sigstore/cosign/cosign:v3.1.4@${b} AS cosign"$'\n'"$pin" "$pin"
expect comment 0 v3.1.6
repo version-drift "$pin" "FROM ghcr.io/sigstore/cosign/cosign:v3.1.5@${a} AS cosign"
expect version-drift 1 ""
repo digest-drift "$pin" "FROM ghcr.io/sigstore/cosign/cosign:v3.1.6@${b} AS cosign"
expect digest-drift 1 ""
repo missing "FROM alpine:3.25 AS cosign" "$pin"
expect missing 1 ""
repo twice "$pin"$'\n'"$pin" "$pin"
expect twice 1 ""
repo latest "FROM ghcr.io/sigstore/cosign/cosign:latest@${a} AS cosign" "FROM ghcr.io/sigstore/cosign/cosign:latest@${a} AS cosign"
expect latest 1 ""

# The real Dockerfiles: a PR that moves only one of them fails here.
real="$("$script_dir/cosign-version.sh")" || fail "this checkout: Core and Updater must bundle the same cosign image"
[[ "$real" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || fail "this checkout: printed '${real}'"

echo "All cosign-version.sh tests passed (this checkout bundles cosign ${real})."
