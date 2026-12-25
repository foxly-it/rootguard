# Clean-install platform verification

Tracked by [issue #39](https://github.com/foxly-it/rootguard/issues/39).

RootGuard uses one immutable Compose model on every supported Docker
platform. The clean-install verifier proves more
than image
availability: it starts the control plane, signs in, runs the AIO preflight,
deploys AdGuard Home and Unbound, resolves a public name, and verifies that an
invalid DNSSEC chain is rejected.

## Verification matrix

| Platform | Architecture | Verification | When |
| --- | --- | --- | --- |
| Linux, GitHub-hosted Ubuntu 24.04 | `amd64` | Native automated runner | Every release, plus `clean-install.yml` on every PR |
| Linux, GitHub-hosted Ubuntu 24.04 | `arm64` | Native automated runner | Every release, plus `clean-install.yml` on every PR |
| Docker Desktop 4.x on macOS | Apple Silicon / `arm64` | Same portable verifier, run by hand | Last 2026-07-28 |

The Docker Desktop result used Docker Engine 29.6.2 and Docker Compose 5.3.1.
It installed the immutable `v0.1.0-alpha.2` images, completed the managed DNS
deployment, returned a recursive IPv4 answer, and rejected
`dnssec-failed.org` with `SERVFAIL`.

Docker Desktop on Intel uses the same published `amd64` manifests but is not a
separately verified platform in the current verification matrix.

## Repeat the test

This test is intended only for an empty disposable Docker environment:

```sh
git clone https://github.com/foxly-it/rootguard.git
cd rootguard
./scripts/verify-clean-install.sh
```

Requirements are Docker Engine or Docker Desktop with Compose v2, `curl`,
`dig`, and `jq`. Set `ROOTGUARD_TEST_ARCH=amd64` or `arm64` to require an exact
Docker architecture.

The verifier refuses to start if any RootGuard container, named data volume, or
DNS network already exists. On a clean host it creates only RootGuard resources
and removes those resources when the test finishes. It never calls a global
Docker prune command and does not inspect or delete unrelated containers,
images, networks, or volumes.

## Automated evidence

The `Public clean install` workflow executes the verifier on native
GitHub-hosted `amd64` and `arm64` Linux runners. Each job records the runner,
Docker architecture, Docker Engine version, and Compose version in its job
summary. A failed install prints bounded control-plane and DNS-service logs
before cleaning up its own resources.

Upgrade (`release-alpha.yml`'s `upgrade-test`, a real N-1 → N upgrade
through the control-plane updater) and backup/restore
(`backup-restore.yml`, a real export → teardown → fresh install → restore
cycle) run on the identical native `amd64`/`arm64` matrix, not just clean
install - found in review: `upgrade-test` had been `amd64`-only since it
was first added, an unintentional narrower platform claim than the 1.0
gate ("installation... upgrades, and restore are repeatable on every
supported platform") actually requires.

The first complete native matrix passed in
[GitHub Actions run 30353823582](https://github.com/foxly-it/rootguard/actions/runs/30353823582).

## Supported platforms (frozen for 0.9)

- **Linux** (any distribution) with Docker Engine + Compose v2, `amd64` or
  `arm64` - the primary, fully verified target (native CI matrix above).
- **Docker Desktop on macOS**, Apple Silicon (`arm64`) - verified by hand,
  last on 2026-07-28; Intel
  Macs use the same published `amd64` manifests but aren't separately
  tested.
- **Docker Desktop on Windows** (WSL2 backend) - not yet in the verification
  matrix. Expected to work (same Compose model, same published images) but
  unverified; treat as best-effort until a native run is added.

Not supported: bare-metal/systemd installs and multi-node deployments are
explicitly out of scope for 1.0 (`ROADMAP.md`'s "Post-1.0 / Future"
section) - RootGuard 1.0 is a single-node Docker appliance only.

## Docker Engine version

RootGuard's Core and Updater containers call `docker cp` in three places
(backup export, backup restore, and update rollback - see their own
package docs). Three `docker cp` vulnerabilities, CVE-2026-41567,
CVE-2026-41568, and CVE-2026-42306, were fixed upstream in Docker Engine
29.5.1 ([release notes](https://docs.docker.com/engine/release-notes/29/));
any one of them is exploitable by a container running under the same
Docker Engine as RootGuard's own controllers. **Run Docker Engine 29.5.1
or later**, or confirm your distribution's own package has backported all
three fixes - some distributions patch security issues without bumping
the version string they report, so a version below 29.5.1 is not on its
own proof of being unpatched, only a reason to check.

The installer's own preflight surfaces this as a non-blocking advisory
check (`docker_engine_cp_cve`) whenever it can read Docker Engine's
version unambiguously as below 29.5.1 - it warns instead of failing
preflight specifically because a backported distro package is common
enough here (Debian/Ubuntu's own `docker.io`, e.g.) that blocking on the
version string alone would produce real false positives.

A separate, lower-confidence advisory (`docker_engine_cp_cve_unknown`)
fires instead when the reported version looks version-shaped but
couldn't be parsed as a plain `major.minor.patch` string with
confidence - some vendor builds append a distro/build suffix preflight
doesn't try to interpret. This is deliberately distinct from staying
silent: "we genuinely can't tell whether you have the fix" is worth
surfacing differently from "we checked, you're fine". Preflight stays
non-blocking either way; the advisory just asks you to confirm your
Docker Engine is 29.5.1+ (or backported) yourself.

## Minimum requirements

No hard minimum is enforced by the installer, but
[the 0.9 performance baseline](performance-baseline.md) measured RootGuard's
full stack (Core, WebApp, Updater, AdGuard Home, Unbound) running
comfortably on a constrained 1 vCPU / 2 GB RAM host at light-to-moderate
query load (steady-state memory well under 100 MB across all five
containers). A 1 vCPU host is not recommended as a real target - it becomes
the throughput ceiling under sustained load, not RootGuard itself (see that
document's medium-network section). Practical recommendation: **2 vCPU,
2 GB RAM** as a comfortable floor for a real household network; more only
matters for very large query volumes or the `large` Unbound resource
profile's bigger caches.

## Known limitations

- **Single-node only.** No high availability, no failover between
  instances - see [the disaster-recovery runbook](disaster-recovery.md) for
  what to do when the one node fails.
- **Upgrades are tested from the previous release and from three releases
  back** - the release pipeline tests N-1 → N, and the daily
  `upgrade-journey.yml` takes N-1 (`amd64`) and N-3 (`arm64`) through every
  WebGUI update to the newest release; see
  [the compatibility matrix](compatibility-matrix.md). The WebGUI update
  always offers the newest release, so stepping through each release in
  sequence isn't something an operator can do from there; if an
  installation is further behind, read the skipped releases' notes first
  (and `scripts/ci/upgrade-prerequisites.txt` for manual steps).
- **Restore is a clean-replacement operation, not an in-place merge** - see
  [the backup/restore docs](backup-export.md). It deploys into a fresh,
  never-installed target; it cannot be run against an already-installed
  instance without tearing it down first.
- **Keep a fallback**: since `1.0.0` the README calls the core paths
  production-ready, but as with any network infrastructure, keep backups
  and an alternative DNS path available.

## Support policy

- Each `1.0.x` release is supported until the next one ships - only the
  current release receives fixes; older releases aren't maintained in
  parallel.
- Security-relevant fixes land as a new patch release rather than being
  backported. There is no separate security-only channel: since `1.0.7`
  `security-release.yml` proposes the next patch release on its own once
  the published images have findings `main` already fixes, and it ships
  after the maintainer's approval through the normal release pipeline.
- A concrete support window per release line, promised here for after
  `1.0.0`, hasn't been decided yet; until it is, the two rules above are
  the whole policy.
