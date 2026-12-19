############################################################
# RootGuard Unbound - reproducible upstream build on Debian 13
############################################################

ARG UNBOUND_VERSION="1.25.2"
ARG UNBOUND_SHA256="0d92275c703d5f5f8baba3dab22117dd8c29b495588a5c229768ed6581566600"

# Literal FROM lines (not an ARG) so Dependabot can bump the digest (#721).
FROM debian:13-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0 AS builder

ARG UNBOUND_VERSION
ARG UNBOUND_SHA256
ARG DEBIAN_FRONTEND=noninteractive

# Direct build inputs are version-pinned. Debian verifies every downloaded
# package against its signed repository metadata; the base image is pinned by
# its multi-architecture OCI digest above.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        build-essential=12.12 \
        ca-certificates=20250419+deb13u1 \
        curl=8.14.1-2+deb13u7 \
        libevent-dev=2.1.13-stable-1~deb13u1 \
        libexpat1-dev=2.9.0-1~deb13u1 \
        libssl-dev=3.5.10-1~deb13u1 \
        pkg-config=1.8.1-4 \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /build

RUN curl --fail --show-error --silent --location \
        --output unbound.tar.gz \
        "https://nlnetlabs.nl/downloads/unbound/unbound-${UNBOUND_VERSION}.tar.gz" \
    && printf '%s  %s\n' "${UNBOUND_SHA256}" unbound.tar.gz | sha256sum --check --strict \
    && mkdir source \
    && tar --extract --gzip --file unbound.tar.gz --directory source --strip-components=1

WORKDIR /build/source

# Found live, 2026-11-05 (#790): unbound-anchor is removed from the install
# below - see the runtime stage's libexpat1 comment for why. configure still
# insists on expat.h, so libexpat1-dev stays in this builder stage.
RUN ./configure \
        --prefix=/usr \
        --sysconfdir=/etc \
        --localstatedir=/var \
        --runstatedir=/run \
        --with-chroot-dir= \
        --with-libevent \
        --with-pthreads \
        --with-ssl=/usr \
        --with-libexpat=/usr \
        --disable-rpath \
        --disable-static \
    && make -j"$(nproc)" \
    && make DESTDIR=/out install \
    && /out/usr/sbin/unbound -V | grep -F "Version ${UNBOUND_VERSION}" \
    && rm -f /out/usr/sbin/unbound-anchor /out/usr/share/man/man8/unbound-anchor.8

FROM debian:13-slim@sha256:8aa5a7bf5a1955bddbe7d74fcdd0b91ab30e74362a8b73af672b0481b35b44a0

ARG UNBOUND_VERSION
ARG UNBOUND_SHA256
ARG DEBIAN_FRONTEND=noninteractive
# COMMIT/CREATED default to a placeholder for local `docker build` (the
# release pipeline always passes real values) rather than staying unset -
# an empty label reads as "field missing" to the Stack Center's metadata
# completeness check the same way an absent one does.
ARG COMMIT=unknown
ARG CREATED=unknown

LABEL org.opencontainers.image.title="RootGuard Unbound" \
      org.opencontainers.image.description="DNSSEC-validating Unbound resolver built reproducibly from verified upstream source" \
      org.opencontainers.image.source="https://github.com/foxly-it/rootguard" \
      org.opencontainers.image.licenses="AGPL-3.0-or-later" \
      org.opencontainers.image.version="${UNBOUND_VERSION}" \
      org.opencontainers.image.revision="${COMMIT}" \
      org.opencontainers.image.created="${CREATED}" \
      io.rootguard.unbound.source="https://nlnetlabs.nl/downloads/unbound/unbound-${UNBOUND_VERSION}.tar.gz" \
      io.rootguard.unbound.source.sha256="${UNBOUND_SHA256}" \
      io.rootguard.base.digest="sha256:020c0d20b9880058cbe785a9db107156c3c75c2ac944a6aa7ab59f2add76a7bd"

RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        bind9-dnsutils=1:9.20.30-1~deb13u1 \
        bind9-libs=1:9.20.30-1~deb13u1 \
        ca-certificates=20250419+deb13u1 \
        dns-root-data=2025080400~deb13u1 \
        libevent-2.1-7t64=2.1.13-stable-1~deb13u1 \
        libgssapi-krb5-2=1.21.3-5+deb13u2 \
        libk5crypto3=1.21.3-5+deb13u2 \
        libkrb5-3=1.21.3-5+deb13u2 \
        libkrb5support0=1.21.3-5+deb13u2 \
        libpcre2-8-0=10.46-1~deb13u3 \
        libssl3t64=3.5.10-1~deb13u1 \
        openssl=3.5.10-1~deb13u1 \
        openssl-provider-legacy=3.5.10-1~deb13u1 \
    # Found live, 2026-11-28: trixie-security fixed all 14 krb5 CVEs that
    # .trivyignore.yaml carried since #801/#816 (1.21.3-5+deb13u2), and the
    # same full scan of the 1.0.17 image showed two more fixes the published
    # image lacked: zstd's CVE-2026-124851 (DSA-6657-1, which broke the
    # nightly scan) and zlib's CVE-2026-85091 (DSA-6613-1). A fresh build
    # would already pull the krb5 fix as bind9-libs' dependency, but this
    # layer's gha cache only rebuilds when this line's text changes (see
    # libpcre2-8-0 below), so the four krb5 client libraries bind9-libs
    # needs are pinned here, all from the one krb5 source package.
    # libzstd1 and zlib1g ship with the base image, so the second install
    # below upgrades them explicitly, the same way as apt and util-linux.
    # Found live, 2026-11-21 (#830): Debian's trixie point release moved
    # openssl to 3.5.9-1~deb13u1 ("Import 3.5.9", superseding the
    # 3.5.7-1~deb13u3 security update this line used to pin). openssl and
    # openssl-provider-legacy were unpinned (ca-certificates depends on
    # openssl), so the nightly build had already picked up the 3.5.9
    # command on top of the pinned 3.5.7 library. Every package from the
    # openssl source package (libssl-dev in the builder) is now pinned to
    # the same version so they cannot drift apart again - same reasoning as
    # bind9-libs below. The QUIC CVEs that needed .trivyignore.yaml entries
    # meanwhile (CVE-2026-124709, CVE-2026-107494) are fixed in
    # 3.5.10-1~deb13u1 (DSA-6682-1, 2026-12-05).
    # Found live, 2026-11-05 (#790): libexpat1 used to be pinned here, and
    # is deliberately gone. Of everything Unbound installs, only
    # unbound-anchor links it (the one -lexpat in Unbound's Makefile.in;
    # confirmed against the 1.25.2 source), and this image never runs that
    # tool - docker-entrypoint.sh seeds root.key from dns-root-data and
    # Unbound keeps it current through auto-trust-anchor-file. No package in
    # this stage depends on libexpat1 either (confirmed against the trixie
    # package index), so it only ever gave the scanner something to find:
    # CVE-2026-113351/-117610/-118370, unfixed in trixie. Same reasoning as
    # Core's removal of OpenSSH and the buildx plugin.
    # Found live, 2026-09-18: bind9-dnsutils' own pin went stale on its
    # own - Debian shipped a bind9 security update (bind9-libs
    # 1:9.20.29-1~deb13u1 on trixie-security, superseding the
    # 1:9.20.26-1~deb13u1 this line used to pin), which broke the build
    # outright rather than silently missing the fix: bind9-dnsutils
    # still resolved at its old pinned version, but its exact-match
    # dependency on that same-versioned bind9-libs could no longer be
    # satisfied once only the newer bind9-libs remained on the mirrors.
    # bind9-libs is now pinned explicitly too (previously transitive,
    # same reasoning as libpcre2-8-0 below) so the two can never drift
    # apart like this again.
    # Found in a v1.0.0 correctness review: libpcre2-8-0 (transitively
    # pulled in, not one of the packages this list previously named)
    # carried two HIGH CVEs (CVE-2026-86145, CVE-2026-89161), fixed by
    # Debian in 10.46-1~deb13u2 - already the current trixie version,
    # confirmed live against packages.debian.org, not merely a
    # trixie-security-only fix. The unpinned package didn't pick up the
    # fix on its own even after a same-day rebuild: this RUN
    # instruction's own gha cache layer (ci-unbound.yml; scopes
    # `unbound-amd64`/`unbound-arm64` since #736) keys purely on this
    # command's literal text, so as long as no pinned version on this
    # line changes, Buildx keeps reusing the layer from whenever it was
    # last actually executed against a live mirror - "apt-get update"
    # inside a cached layer never truly re-runs. Same root cause as the
    # util-linux family below; explicit pin added for the same reason:
    # it's the only way to force this layer to rebuild against a
    # current mirror snapshot.
    # Found in review, round 14: the debian:13-slim base's own util-linux
    # family (transitively present, not one of the packages listed above -
    # confirmed live these 9 binary packages all build from the one
    # util-linux source package) carried four HIGH CVEs
    # (CVE-2026-53612..53615), fixed by Debian in 2.41.5-0+deb13u1
    # (confirmed live via the Debian Security Tracker and
    # packages.debian.org - already the current trixie version, not just
    # trixie-security). Explicit upgrade, not a version bump anywhere
    # else in this file, since none of these were pinned to begin with.
    # Two of the nine don't share that plain version string, confirmed
    # live per-package against packages.debian.org rather than assumed:
    # bsdutils carries an epoch ("1:"), and login - historically its own
    # "shadow" source package, later folded into util-linux's own build -
    # keeps its own upstream version number with the util-linux release
    # appended ("+really2.41.5-0+deb13u1").
    # Found live, 2026-11-05 (#790): the base's apt 3.0.3 has CVE-2026-109518
    # (an on-path attacker turns a retried package download into root code
    # execution), fixed by DSA-6607-1 in 3.0.4 on trixie-security. Same
    # explicit upgrade as the util-linux family, with apt's own library.
    # Found live, 2026-12-09 (#864): the base's glibc 2.41-12+deb13u5 has
    # CVE-2026-136270 (OUTPUT_CHARSET reaches setuid programs
    # unsanitized, a local privilege escalation), fixed by DSA-6693-1 in
    # 2.41-12+deb13u6 on trixie-security. libc6 and libc-bin are the only
    # two glibc packages in this stage, upgraded together.
    # Found live, 2026-12-15 (#871): the base's shadow 1:4.17.4-2 has
    # CVE-2026-150246 (a crafted "--prefix=" argument to usermod and
    # friends, plus a symlink race, overwrites the password file), fixed by
    # DSA-6714-1 in 1:4.17.5-0+deb13u1. passwd and login.defs are the two
    # shadow packages here; useradd below comes from passwd.
    && apt-get install -y --no-install-recommends \
        apt=3.0.4 \
        bsdutils=1:2.41.5-0+deb13u1 \
        libapt-pkg7.0=3.0.4 \
        libblkid1=2.41.5-0+deb13u1 \
        libc-bin=2.41-12+deb13u6 \
        libc6=2.41-12+deb13u6 \
        liblastlog2-2=2.41.5-0+deb13u1 \
        libmount1=2.41.5-0+deb13u1 \
        libsmartcols1=2.41.5-0+deb13u1 \
        libuuid1=2.41.5-0+deb13u1 \
        libzstd1=1.5.7+dfsg-1+deb13u1 \
        login=1:4.16.0-2+really2.41.5-0+deb13u1 \
        login.defs=1:4.17.5-0+deb13u1 \
        mount=2.41.5-0+deb13u1 \
        passwd=1:4.17.5-0+deb13u1 \
        util-linux=2.41.5-0+deb13u1 \
        zlib1g=1:1.3.dfsg+really1.3.1-1+deb13u1 \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 101 unbound \
    && useradd --uid 100 --gid 101 --system --home-dir /var/lib/unbound --no-create-home --shell /usr/sbin/nologin unbound \
    && test "$(id -u unbound)" = "100" \
    && test "$(id -g unbound)" = "101"

COPY --from=builder /out/ /

RUN mkdir -p /var/lib/unbound /run/unbound /etc/unbound/unbound.d \
    && chown -R unbound:unbound /var/lib/unbound /run/unbound /etc/unbound/unbound.d

COPY unbound.conf /etc/unbound/unbound.conf
COPY unbound.d/ /etc/unbound/unbound.d/
COPY docker-entrypoint.sh /docker-entrypoint.sh
COPY healthcheck.sh /healthcheck.sh

RUN chmod 0755 /docker-entrypoint.sh /healthcheck.sh \
    && chown -R unbound:unbound /etc/unbound/unbound.d \
    && unbound -V | grep -F "Version ${UNBOUND_VERSION}" \
    && cp /usr/share/dns/root.key /var/lib/unbound/root.key \
    && unbound-checkconf /etc/unbound/unbound.conf \
    && rm /var/lib/unbound/root.key

EXPOSE 5335/tcp
EXPOSE 5335/udp

USER unbound

HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
    CMD ["/bin/sh", "/healthcheck.sh"]

ENTRYPOINT ["/docker-entrypoint.sh"]
CMD ["unbound", "-d", "-c", "/etc/unbound/unbound.conf"]
