# Digest-pinned, not just tag-pinned - found in review: two builds of the
# same commit could otherwise pull different content if the tag moved
# between them, and a compromised/re-pushed upstream tag would be pulled
# without any change to this file. Same reasoning already applied to
# cosign below and to rootguard-unbound/rootguard-blockpage's base images.
# Compiles natively on the build host, cross-compiled for the target
# platform, instead of under QEMU for arm64 (#736).
FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS builder
ARG TARGETOS TARGETARCH

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /rootguard-core ./cmd/rootguard

# Bumped from v3.0.6 - found live via the new trivy-image-scan.sh step
# (round 13): that pin's own bundled binary carried 39 HIGH findings of
# its own (mostly the same Go-stdlib CVEs docker:29-cli's own CLI binary
# has, since it embedded the same stale toolchain, plus a handful of
# sigstore/fulcio-specific ones), none of which the review's own scan had
# surfaced. v3.1.3 also fixes GHSA-fx35-mq7g-6g98, a real signature-
# verification bypass via an unexpected public key in a legacy bundle -
# directly relevant here, since this exact binary is what
# stack.RequireAttestation (rootguard-core/internal/stack) calls at
# deploy time to verify a published image's attestation before trusting
# it. release-alpha.yml installs the same release for its own attestation
# check, read from this line by scripts/ci/cosign-version.sh, and
# rootguard-updater must pin the same image (that script fails otherwise).
# v3.1.4 (#766): bundles klauspost/compress v1.20.1, fixing CVE-2026-63209.
# v3.1.6 since #847. v3.1.7 (2026-12-18): x/net 0.64.0 and
# klauspost/compress 1.20.3, which clears CVE-2026-116591. Still built
# with Go 1.27.4, see .trivyignore.yaml.
FROM ghcr.io/sigstore/cosign/cosign:v3.1.7@sha256:14c59b6bf8c81a92558aef3628978860e0ca4997797cff8d1bb363d61266134d AS cosign

# #801, 2026-11-10: docker 29.9.3 with compose 5.7.0 (x/net 0.60.0). That
# clears CVE-2026-78669 and four vulnerabilities govulncheck finds called in
# compose 5.6.1 (GO-2026-6603, -6611, -6612, -6617).
# #822, 2026-11-19: docker 29.10.0 with compose 5.7.1, both built with Go
# 1.27.4, which clears CVE-2026-97054 (GO-2026-6859) in both binaries.
# govulncheck finds nothing in docker; compose keeps x/net 0.60.0, see
# .trivyignore.yaml. The base now ships git 2.54.1-r0 itself.
# 2026-12-11: docker 29.10.2, built with Go 1.27.5 (CVE-2026-97044, -97047,
# -97048, -97049, -97050, -97053), and compose 5.8.1, whose
# klauspost/compress 1.20.5 clears CVE-2026-116591. compose and cosign still
# use Go 1.27.4. Only builds on Alpine 3.25 ship that compose, so the base
# moves from 3.24.
FROM docker:29-cli@sha256:cc8dfc3346c62e18fef4a763004e6a4a09edbe23c2796b5a531bc416fea27439

ARG VERSION=dev
ARG COMMIT=unknown
ARG CREATED=unknown
LABEL org.opencontainers.image.title="RootGuard Core" \
      org.opencontainers.image.description="Privileged orchestration and configuration for RootGuard" \
      org.opencontainers.image.source="https://github.com/foxly-it/rootguard" \
      org.opencontainers.image.licenses="AGPL-3.0-or-later" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${CREATED}"

# Found in review: docker-cli-compose used to be apk-installed here
# unpinned (a real reproducible-builds gap - the exact package version
# fetched could drift between two builds of the same commit). Verified
# against the upstream docker-library/docker source, correlated to this
# exact pinned digest's own build date (2026-10-09, via `docker buildx
# imagetools inspect`) rather than that source's current HEAD - a
# follow-up review correctly caught that the two can disagree - that
# docker:29-cli already bundles docker compose (v5.6.0 as of this
# digest) as a CLI plugin at
# /usr/local/libexec/docker/cli-plugins/docker-compose - one of Docker
# CLI's standard plugin search paths, and exactly where `docker compose
# ...` (the subcommand form this codebase actually invokes, see
# internal/installer/manager.go's m.run calls) looks - so the apk
# install was purely redundant, not filling a real gap. Removing it
# entirely closes the reproducibility gap outright instead of merely
# pinning a package version that was never needed.
#
# Found in review: this exact pinned digest also needs the package fixes
# and runtime reductions below. Replace the version pins with a plain
# digest bump once a docker:29-cli build contains those fixes upstream;
# the unused-tool removals remain intentional across future digest bumps.
#   - libssl3/libcrypto3 3.5.7-r0 here has CVE-2026-14456, fixed in
#     3.5.8-r0 - already published on Alpine 3.24's own `main` repo
#     (confirmed live via pkgs.alpinelinux.org), just not yet what this
#     digest's own image layer has baked in.
#   - the bundled buildx CLI plugin
#     (/usr/local/libexec/docker/cli-plugins/docker-buildx, confirmed via
#     the upstream docker-library/docker Dockerfile this digest is built
#     from) is dead weight, not a stopgap: nothing in this codebase's own
#     `docker ...` invocations (m.run calls, see above) or in any of the
#     managed containers ever calls `docker buildx` - only this repo's own
#     CI (release-alpha.yml) does, on the runner's Docker CLI, entirely
#     separate from this image. Removing it is a real image-content
#     reduction (fewer packages a scanner can find something in), not
#     something a later digest bump would ever need to add back.
#   - docker:29-cli installs OpenSSH only for optional ssh:// Docker
#     contexts. RootGuard deliberately uses the mounted local Docker socket
#     and never creates or selects a remote context, so remove OpenSSH
#     instead of carrying and continuously patching an unused SSH client.
#   - Found live, round 15: libexpat 2.8.2-r0 here (a different package
#     from Blockpage's own nginx-base libexpat pin - this is
#     docker:29-cli's own bundled copy) has CVE-2026-66046/CVE-2026-76641
#     (both "Expat through 2.8.3" DoS), fixed in 2.8.4-r0 - already
#     published on Alpine 3.24's own `main` repo (confirmed live). Same
#     stopgap pattern as the rest of this block.
#   - Found live, 2026-10-04 (#692): the mirror dropped 3.5.8-r0/2.8.4-r0
#     for 3.5.9-r0/2.8.5-r0 (libexpat 2.8.5 also fixes CVE-2026-93990),
#     breaking `apk add` outright. Bumped to what `apk policy` reports
#     installable against this digest. pcre2 (pulled in by the base's git)
#     newly pinned at 10.49-r0 for 4 HIGH CVEs (CVE-2026-86145/-89157/
#     -89161/-103111), fixable instead of suppressed.
#   - #703, 2026-10-09: digest bumped to the build shipping Docker CLI
#     29.9.0 (Go 1.26.9), compose 5.6.0 and Alpine 3.24.2. That base
#     already carries libexpat 2.8.5-r0 and pcre2 10.49-r0, so both pins
#     are gone; it still ships OpenSSL 3.5.8-r0, so that pin stays.
#   - #745, 2026-10-18: trivy now rates CVE-2026-77214 (expat heap
#     information disclosure) HIGH for the base's libexpat 2.8.5-r0;
#     Alpine 3.24 `main` published the fix, 2.9.0-r0, on 2026-10-17.
#     libexpat pinned again.
#   - #766, 2026-10-21: digest bumped to the Docker CLI 29.9.1 build (same
#     Alpine 3.24.2, so the pins above still apply). Its docker (Go
#     1.26.9) and compose (Go 1.26.8) binaries still predate the
#     crypto/x509 fix in Go 1.26.10 - see .trivyignore.yaml.
#   - #778, 2026-10-24: trivy rates CVE-2026-111497 HIGH for the base's
#     brotli-libs 1.2.0-r1; Alpine 3.24 `main` ships 1.2.1-r0 since
#     2026-10-22. Pinned like libexpat; the pin bot keeps it current.
#   - #784, 2026-10-30: trivy rates CVE-2026-92392 (HTTP/2 upload
#     use-after-free) HIGH for the base's libcurl 8.22.0-r0 (pulled in by
#     its git); Alpine 3.24 `main` ships 8.23.0-r0. Pinned the same way.
#   - #816, 2026-11-13: trivy rates CVE-2026-105437, CVE-2026-111760 and
#     CVE-2026-114466 HIGH for the base's git and git-init-template
#     2.54.0-r0; Alpine 3.24 `main` ships 2.54.1-r0 for both
#     architectures. Pinned the same way. Nothing in RootGuard runs git,
#     it only comes with the base image.
#   - 2026-12-05: trivy rates CVE-2026-140044 HIGH for the base's busybox,
#     busybox-binsh and ssl_client 1.37.0-r31 (one busybox source package);
#     Alpine 3.24 `main` ships 1.37.0-r32 since 2026-12-01 (secdb). The
#     advisory itself is about busybox-extras' httpd service, which this
#     image doesn't have, but busybox is the base's /bin/sh, so it is
#     upgraded rather than argued away. Pinned the same way.
#   - 2026-12-11: the digest bump above moves the base from Alpine 3.24 to
#     3.25, which ships every package pinned here at exactly the pinned
#     build (confirmed against the 3.25 `main` index for x86_64 and
#     aarch64). git and busybox have new version numbers there. The pins
#     stay: they are what the pin bot watches between digest bumps.
#   - 2026-12-19 to 2026-12-25, temporarily unpinned: trivy rates
#     CVE-2026-124747 (heap overflow in busybox wget's FTP resume) HIGH for
#     1.38.0-r9, fixed in r12, and Alpine 3.25 `main` shipped 1.38.0-r13
#     for x86_64 only while Alpine's aarch64 builders published nothing
#     from 2026-12-15 to 2026-12-23. With no build both architectures
#     served, the pins came out (#873, behind a short .trivyignore.yaml
#     exception). Both indexes have served r13 since 2026-12-23: pinned
#     again, exception gone. Since #874 the pin bot checks every
#     architecture and leaves such a pin alone (SKEW) instead of moving it.
RUN apk del openssh-client \
    && apk add --no-cache --upgrade \
        libssl3=3.5.10-r0 libcrypto3=3.5.10-r0 libexpat=2.11.0-r0 brotli-libs=1.2.1-r0 \
        libcurl=8.24.0-r0 \
        git=2.56.1-r0 git-init-template=2.56.1-r0 \
        busybox=1.38.0-r13 busybox-binsh=1.38.0-r13 ssl_client=1.38.0-r13 \
    && rm -f /usr/local/libexec/docker/cli-plugins/docker-buildx \
    && mkdir -p /var/lib/rootguard/unbound

COPY --from=builder /rootguard-core /usr/local/bin/rootguard-core
COPY --from=cosign /ko-app/cosign /usr/local/bin/cosign

# Deliberately no USER instruction: Core no longer holds the real Docker
# socket at all (rootguard-docker-proxy does - see compose.release.yaml
# and docs/threat-model.md, actor 1), so the original reason for running
# as root here is gone. Not yet dropped, though - real installations have
# existing volumes (rootguard-data, unbound-config, adguard-auth)
# currently owned by root, and switching this image to a non-root UID
# without a matching migration would break every one of them on their
# next update. Tracked as its own follow-up in ROADMAP.md, not an
# oversight. Suppressed for this file specifically in .trivyignore.yaml
# (AVD-DS-0002), not inline - trivy's inline-ignore comments only attach
# to a specific line, and this check (like AVD-DS-0026 below) has none:
# it's a whole-file absence check, so an inline comment anywhere in the
# file can never match it.
EXPOSE 8081
ENTRYPOINT ["rootguard-core"]
