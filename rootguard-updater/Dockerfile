# Digest-pinned, not just tag-pinned - see rootguard-core/Dockerfile's
# identical comment for why.
# Compiles natively on the build host, cross-compiled for the target
# platform, instead of under QEMU for arm64 (#736).
FROM --platform=$BUILDPLATFORM golang:1.26-alpine@sha256:d8fb4fff81351d1107e8cf6e1e542e556dcb78bb55e70631c65813e4a4e685dd AS builder
ARG TARGETOS TARGETARCH

WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /rootguard-updater .

# Bumped from v3.0.6 - see rootguard-core/Dockerfile's identical comment
# for the full rationale (39 HIGH findings in the old pin's own binary,
# plus a real signature-verification-bypass fix in v3.1.3; v3.1.4 for
# CVE-2026-63209 in klauspost/compress, #766; v3.1.7 for CVE-2026-116591).
# Must stay the same image as Core's, scripts/ci/cosign-version.sh checks.
FROM ghcr.io/sigstore/cosign/cosign:v3.1.7@sha256:14c59b6bf8c81a92558aef3628978860e0ca4997797cff8d1bb363d61266134d AS cosign

# #801, 2026-11-10: same digest bump as rootguard-core/Dockerfile.
# #822, 2026-11-19: same again, docker 29.10.0 and compose 5.7.1 on Go
# 1.27.4 for CVE-2026-97054.
# 2026-12-11: same again, docker 29.10.2 on Go 1.27.5 and compose 5.8.1 on
# Alpine 3.25 for CVE-2026-116591.
FROM docker:29-cli@sha256:cc8dfc3346c62e18fef4a763004e6a4a09edbe23c2796b5a531bc416fea27439

ARG VERSION=dev
ARG COMMIT=unknown
ARG CREATED=unknown
LABEL org.opencontainers.image.title="RootGuard Updater" \
      org.opencontainers.image.description="Isolated control-plane update and rollback helper for RootGuard" \
      org.opencontainers.image.source="https://github.com/foxly-it/rootguard" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${CREATED}" \
      org.opencontainers.image.licenses="AGPL-3.0-or-later"

# Found in review: both packages used to be apk-installed here unpinned
# (a real reproducible-builds gap) but are already present in this exact
# pinned docker:29-cli digest - ca-certificates from its own base
# Dockerfile's `apk add ca-certificates ...`, docker-cli-compose (the
# CLI-plugin form, matching how this codebase actually invokes it -
# `docker compose ...`, see manager.go's m.run calls) bundled as
# /usr/local/libexec/docker/cli-plugins/docker-compose. Removing the
# install entirely closes the reproducibility gap outright rather than
# merely pinning packages that were never needed - see
# rootguard-core/Dockerfile's identical finding/fix for the full
# verification.
#
# Found in review: see rootguard-core/Dockerfile's identical comment for
# the full CVE-2026-14456 and unused-buildx-plugin rationale - this exact
# pinned digest is the same one Core uses, so both stopgaps apply here
# too. OpenSSH is removed because RootGuard never uses ssh:// Docker
# contexts. The #703 digest bump left only the OpenSSL pin; libexpat is
# pinned again for CVE-2026-77214 (#745), brotli-libs for CVE-2026-111497
# (#778), libcurl for CVE-2026-92392 (#784), git and git-init-template
# for CVE-2026-105437/-111760/-114466 (#816), busybox, busybox-binsh and
# ssl_client for CVE-2026-140044 (2026-12-05) and CVE-2026-124747 (r13,
# pinned again 2026-12-25 after Alpine's aarch64 builders caught up - see
# rootguard-core/Dockerfile).
RUN apk del openssh-client \
    && apk add --no-cache --upgrade \
        libssl3=3.5.10-r0 libcrypto3=3.5.10-r0 libexpat=2.11.0-r0 brotli-libs=1.2.1-r0 \
        libcurl=8.24.0-r0 \
        git=2.56.1-r0 git-init-template=2.56.1-r0 \
        busybox=1.38.0-r13 busybox-binsh=1.38.0-r13 ssl_client=1.38.0-r13 \
    && rm -f /usr/local/libexec/docker/cli-plugins/docker-buildx

COPY --from=builder /rootguard-updater /usr/local/bin/rootguard-updater
COPY --from=cosign /ko-app/cosign /usr/local/bin/cosign

# Deliberately no USER instruction: like Core, the Updater no longer holds
# the real Docker socket at all (rootguard-docker-proxy does - see the
# matching note in rootguard-core/Dockerfile for the full rationale,
# including why dropping root is a separate, not-yet-done follow-up).
# Suppressed for this file specifically in .trivyignore.yaml
# (AVD-DS-0002), not inline - trivy's inline-ignore comments only attach
# to a specific line, and this check has none.
EXPOSE 8082
ENTRYPOINT ["rootguard-updater"]
