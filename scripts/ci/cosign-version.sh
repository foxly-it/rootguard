#!/usr/bin/env bash
# Prints the cosign release rootguard-core bundles, e.g. v3.1.6.
#
# release-alpha.yml installs that release to check each candidate image's
# attestation before promoting it, the same check the bundled binary runs
# at deploy time (stack.RequireAttestation). The workflow used to keep its
# own copy of the version, and that copy drifted: Dependabot's base-image
# bump #847 moved both Dockerfiles to v3.1.6, the workflow stayed on v3.1.4.
# Dependabot only ever touches the Dockerfiles, so they are the source.
# rootguard-updater bundles cosign as well and must pin the same image.
#
# Usage: cosign-version.sh [repo root]   (defaults to this checkout)
set -Eeuo pipefail

root="${1:-$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)}"

# Prints the one cosign image a Dockerfile's FROM lines name.
cosign_image() {
  local file="$1" images
  images="$(grep -E '^FROM[[:space:]]' "$file" \
    | grep -oE 'ghcr\.io/sigstore/cosign/cosign:[^[:space:]]+' || true)"
  if [[ -z "$images" || "$images" == *$'\n'* ]]; then
    echo "::error::${file}: expected exactly one FROM ghcr.io/sigstore/cosign/cosign:<tag> line" >&2
    return 1
  fi
  echo "$images"
}

core="$(cosign_image "$root/rootguard-core/Dockerfile")"
updater="$(cosign_image "$root/rootguard-updater/Dockerfile")"
if [[ "$core" != "$updater" ]]; then
  echo "::error::rootguard-core and rootguard-updater bundle different cosign images: ${core} vs ${updater}" >&2
  exit 1
fi

version="${core#ghcr.io/sigstore/cosign/cosign:}"
version="${version%%@*}"
if [[ ! "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "::error::${core}: the tag is not a cosign release (vX.Y.Z)" >&2
  exit 1
fi
echo "$version"
