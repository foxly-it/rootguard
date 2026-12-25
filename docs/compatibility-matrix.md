# Compatibility matrix

What RootGuard actually proves works together, and where that proof comes
from. Each axis below is backed by a real, currently-passing CI check or a
verified test run - not a claim without evidence.

## RootGuard version (upgrade continuity)

Upgrading from the immediately preceding published pre-release to the
current one is exercised on every release: `release-alpha.yml`'s
`upgrade-test` job deploys the previous release exactly as it shipped
(its own pinned Compose model and images), completes guided setup, verifies
DNS, then upgrades Core and WebApp in place through the real control-plane
updater - never a synthetic fixture - to the version being published, and
verifies the running images and DNS resolution afterward.

Since `1.0.14` (#814) `upgrade-journey.yml` also tests the path an
operator actually takes, daily against the published releases: it
installs an older release, signs in, and takes every update the WebGUI
offers through its own API and the real Docker proxy - Core and WebApp,
Updater and Attestation Proxy, then the data plane - up to the newest
release. One leg starts from the
release directly before the newest (Linux `amd64`), one from three
releases back (Linux `arm64`), because the WebGUI always offers the
newest release and operators do skip versions.

Further back than that nothing is tested automatically. Releases before
`1.0.5` are never picked: upgrading from them needs a manual Docker-proxy
refresh first (`scripts/ci/upgrade-prerequisites.txt`, procedure in
`docs-site/docs/operations.md`, "Updating the Docker proxy by hand").

See [upgrading-to-1.0.md](upgrading-to-1.0.md) for what's specific to
landing on `1.0.0` itself, including where this general path doesn't
apply (a compose-topology change) and what rolling back actually looks
like once an update has already succeeded.

## Docker platform and engine

See [platform-support.md](platform-support.md) for the full verification
matrix and how to repeat it. Currently verified: Linux `amd64`/`arm64` on
GitHub-hosted runners, and Docker Desktop on Apple Silicon.

Rootless Docker daemons are a separate axis from the platform matrix above
- fully verified end to end (a full stack deployment, AdGuard's own
per-client filtering, and the backup/restore migration path from an
existing rootful installation) as of 2026-09-19, `install.sh` detects and
adapts to a rootless daemon automatically. See
[rootless-docker.md](rootless-docker.md) for the operator-facing
requirements this depends on: the `pasta` network/port driver (client-IP
preservation depends on it, the default doesn't work), `0.0.0.0` as the
guided setup's DNS bind address rather than a specific host IP, and
`net.ipv4.ip_unprivileged_port_start` for privileged port binding.

## AdGuard Home channel

`ci-adguard-compat.yml` runs the full bootstrap -> status -> filtering
toggle -> DNS resolution -> filter-check surface against both channels
RootGuard's guided setup offers (`adguard_channel: stable` or `beta`), on a
matrix so a channel-specific break doesn't mask the other. Runs on every
push/PR touching the AdGuard integration code, plus weekly on a schedule to
catch upstream drift independent of RootGuard's own commits.

## Unbound version

Not an operator choice - RootGuard builds and pins its own patched Unbound
release from upstream source (see `rootguard-unbound/Dockerfile` and
`docs/threat-model.md`). `ci-unbound.yml` verifies `unbound-checkconf`,
DNSSEC/identity/version behavior, and trust-anchor volume compatibility
natively on both `amd64` and `arm64` before any multi-arch image is
published, plus a dedicated `scenario-tests` job exercising real guided
configurations (home network, VLANs, split DNS, IPv6-only records, broken
upstreams, DNSSEC failures) against a live resolver.
