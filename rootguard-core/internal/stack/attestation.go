package stack

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

const (
	attestationCacheTTL = 10 * time.Minute
	// attestationUnavailableTTL is deliberately short: "unavailable" says
	// nothing about the image, only that GHCR/Sigstore couldn't be reached
	// in time, so it must not hold off a retry for the full
	// attestationCacheTTL. Still cached at all so a dashboard polling
	// through an outage doesn't start a fresh 20s cosign run per request.
	attestationUnavailableTTL = time.Minute
)

type attestationPolicy struct {
	imagePrefix string
	repository  string
	identity    string
}

// releaseRepository and releaseWorkflowIdentity describe the single signer
// every RootGuard-built image shares: all 5 components are published by the
// same release-alpha.yml matrix build in the monorepo, so only the image
// itself differs between policies below.
const (
	releaseRepository       = "foxly-it/rootguard"
	releaseWorkflowIdentity = `^https://github\.com/foxly-it/rootguard/\.github/workflows/release-alpha\.yml@refs/(tags/v[^/]+|heads/main)$`
)

func releasePolicy(image string) attestationPolicy {
	return attestationPolicy{
		imagePrefix: "ghcr.io/foxly-it/" + image,
		repository:  releaseRepository,
		identity:    releaseWorkflowIdentity,
	}
}

var attestationPolicies = map[string]attestationPolicy{
	"core": releasePolicy("rootguard-core"),
	// Stale until now: this still pointed at the archived, read-only
	// per-component repo and its build.yml, both gone since the monorepo
	// migration - webapp is published by release-alpha.yml in
	// foxly-it/rootguard now, the same as core. A real, validly signed
	// release image would have failed this policy's repository/workflow
	// check, since cosign's actual certificate identity names the
	// monorepo, not the archived repo this used to require.
	"webapp":            releasePolicy("rootguard-webapp"),
	"updater":           releasePolicy("rootguard-updater"),
	"unbound":           releasePolicy("rootguard-unbound"),
	"blockpage":         releasePolicy("rootguard-blockpage"),
	"attestation-proxy": releasePolicy("rootguard-attestation-proxy"),
	"docker-proxy":      releasePolicy("rootguard-docker-proxy"),
}

type attestationResult struct {
	status    string
	checkedAt string
	expires   time.Time
}

var attestationCache = struct {
	sync.Mutex
	items map[string]attestationResult
}{items: make(map[string]attestationResult)}

type attestationRunner func(context.Context, string, ...string) ([]byte, error)

// attestationRun is swapped out in tests so CheckStackAttestations's real
// wiring (which services it actually checks, not just what
// verifyReleaseAttestationWith itself can do in isolation) can be verified
// end-to-end without invoking the real cosign binary.
var attestationRun attestationRunner = runAttestationCommand

func verifyReleaseAttestation(ctx context.Context, service, image string) (string, string) {
	return verifyReleaseAttestationWith(ctx, service, image, attestationRun, time.Now)
}

// RequireAttestation gates activation, not just display: found in review
// that CheckStackAttestations above was only ever wired into the stack
// status API (what the dashboard shows), never into the updater's actual
// update() path - a pulled, digest-resolved image gets activated as soon
// as its post-swap health check passes, with no attestation check in
// between at all, contradicting docs/threat-model.md's explicit claim that
// releases are "checked via Cosign against the signed SLSA provenance
// before activation". Call this right before the point of no return
// (selectImage/compose up) instead. A service with no RootGuard signing
// policy (AdGuard - a third-party image, see attestationPolicies) has
// nothing to attest and is deliberately let through; every other service
// must come back "verified" and nothing else - "missing", "failed",
// "unavailable", and even an unexpected "not_applicable" (e.g. image not
// yet digest-qualified, which should never happen at this call site but
// fails closed if it somehow does) are all refused.
func RequireAttestation(ctx context.Context, service, image string) error {
	if _, supported := attestationPolicies[service]; !supported {
		return nil
	}
	// Checked directly here, not folded into the cached dashboard status
	// below (which stays exactly the existing five-value enum the
	// frontend already type-checks against - see
	// rootguard-webapp/frontend/src/api/client.ts) - a distinct,
	// specific error for exactly this one condition, surfaced only on
	// the activation-gating path an update actually fails on, not on
	// the dashboard's own read-only attestation display.
	if err := CheckAttestationProxyReachable(); err != nil {
		return fmt.Errorf("release attestation for %s (%s): %w", service, image, err)
	}
	status, _ := verifyReleaseAttestation(ctx, service, image)
	// One fresh attempt when the first answer was only "unavailable" -
	// found live in the 1.0.19 upgrade journey (2026-12-06): one cosign
	// run hung on the Sigstore round-trip on amd64 while the identical
	// check took 4s on arm64. The first answer may also be a dashboard
	// check's cached "unavailable", so the entry is dropped first to make
	// sure cosign really runs again. Still fails closed: only "verified"
	// activates, and "missing"/"failed" are never retried.
	if status == "unavailable" && ctx.Err() == nil {
		forgetAttestation(image)
		status, _ = verifyReleaseAttestation(ctx, service, image)
	}
	if status == "verified" {
		return nil
	}
	return fmt.Errorf("release attestation for %s (%s) is %s, refusing to activate", service, image, status)
}

func forgetAttestation(image string) {
	attestationCache.Lock()
	delete(attestationCache.items, image)
	attestationCache.Unlock()
}

// dialProxy is swapped out in tests so
// CheckAttestationProxyReachable's own logic can be verified without a
// real TCP dial.
var dialProxy = func(network, addr string) (net.Conn, error) {
	return net.DialTimeout(network, addr, 3*time.Second)
}

// CheckAttestationProxyReachable gives operators a specific, actionable
// diagnosis instead of cosign's own generic network-error text for the
// single most likely cause of an attestation failure on this network:
// found live, cutting 1.0.0-rc.2, that self-update can never deliver a
// compose-topology change (a new service, a new network, a new env
// var) to an existing installation - it only ever swaps container
// images in place (docs/release-process.md, "Self-update can never
// deliver a compose-topology change"). An operator who updated via the
// WebGUI alone from a release that predates rootguard-attestation-proxy
// ends up running the new attestation-gating code with the old
// topology: no proxy service, no `egress` network, no
// ROOTGUARD_ATTESTATION_PROXY_URL. Checked *before* invoking cosign at
// all - a bare "unavailable" from cosign's own network error doesn't
// tell an operator this is a known, structural gap with a known fix
// (reinstall or a manual compose.release.yaml refresh), not a transient
// hiccup worth simply retrying.
//
// A real HTTP GET against the proxy's own /healthz endpoint
// (rootguard-attestation-proxy/proxy.go), not just a TCP dial-and-close -
// found in review: a bare TCP connect succeeds against anything that
// merely accepts connections without speaking the proxy's protocol at
// all (a misconfigured or placeholder listener on the same port), which
// this check would have reported as healthy right before the real
// cosign call failed anyway. dialProxy still supplies the underlying
// connection (swapped out in tests, see attestation_test.go), so this
// stays a fast, dependency-free check - just one that actually verifies
// the proxy speaks HTTP and reports itself healthy, not merely that
// something is listening on the port.
//
// Found in a second-pass review: a bare "host:port" value (accepted
// fine by the old TCP-dial version, which only ever stripped an
// optional scheme prefix) fails url.Parse's scheme detection here
// instead - "host" before the first colon reads as a URI scheme, not a
// hostname, producing a confusing "unsupported protocol scheme" instead
// of an actual reachability check. Every value this repository itself
// ever sets already includes "http://", but a hand-edited or
// copy-pasted override without one shouldn't silently change failure
// mode. Restores the old tolerance by defaulting to "http://" when the
// configured value has no scheme at all.
func CheckAttestationProxyReachable() error {
	proxyURL := os.Getenv("ROOTGUARD_ATTESTATION_PROXY_URL")
	if proxyURL == "" {
		return errors.New("no attestation proxy configured (ROOTGUARD_ATTESTATION_PROXY_URL is unset) - this installation's compose topology likely predates rootguard-attestation-proxy; a fresh install or a manual compose.release.yaml refresh is required, see docs/release-process.md")
	}
	if !strings.Contains(proxyURL, "://") {
		proxyURL = "http://" + proxyURL
	}
	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(_ context.Context, network, addr string) (net.Conn, error) {
				return dialProxy(network, addr)
			},
		},
		// Comfortably longer than dialProxy's own fixed 3s dial timeout -
		// found in a second-pass review: DialContext ignores the request
		// context and dialProxy's real implementation runs its own
		// independent net.DialTimeout, so a dial that takes close to 3s
		// used to leave almost no budget in an equal 3s client Timeout for
		// the actual GET round-trip, misreporting a merely-slow-to-accept
		// proxy as unreachable.
		Timeout: 5 * time.Second,
	}
	response, err := client.Get(strings.TrimSuffix(proxyURL, "/") + "/healthz")
	if err != nil {
		return fmt.Errorf("attestation proxy configured (%s) but unreachable: %w - this installation's compose topology may be missing the rootguard-attestation-proxy service or its egress network; a fresh install or a manual compose.release.yaml refresh is required, see docs/release-process.md", proxyURL, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("attestation proxy configured (%s) but unhealthy: /healthz returned %s - this installation's compose topology may be missing the rootguard-attestation-proxy service or its egress network; a fresh install or a manual compose.release.yaml refresh is required, see docs/release-process.md", proxyURL, response.Status)
	}
	return nil
}

func verifyReleaseAttestationWith(ctx context.Context, service, image string, run attestationRunner, now func() time.Time) (string, string) {
	policy, supported := attestationPolicies[service]
	// Anchored to the delimiter immediately after the repo name - either
	// "@" (a bare digest reference, what the self-update path's
	// digestFromPullOutput produces) or ":" (a tag kept alongside the
	// digest, what a release's own pre-pinned env vars carry, e.g.
	// "ghcr.io/foxly-it/rootguard-unbound:1.0.0-rc.3@sha256:...") - so a
	// same-prefix sibling image name (e.g. "rootguard-core-evil") can't
	// pass the "core" policy just because "rootguard-core" is a string-
	// prefix of it, found in review, without also rejecting the
	// legitimate tag-carrying shape. Found live, breaking 1.0.0-rc.3's
	// very first fresh install: the original "@"-only anchor rejected
	// every installer-managed image (Unbound/AdGuard/Blockpage), which
	// arrive already tag-qualified from .env.release.example and are
	// never re-stripped of their tag - only the self-update path's own
	// digest resolution happens to produce a tag-less reference. Real
	// exploitation of the sibling-name gap still requires the image to
	// separately pass cosign verification against the exact release
	// workflow identity below, so this tightens a check rather than
	// closing an active bypass.
	afterPrefix, hasPrefix := strings.CutPrefix(image, policy.imagePrefix)
	validAnchor := hasPrefix && len(afterPrefix) > 0 && (afterPrefix[0] == '@' || afterPrefix[0] == ':')
	if !supported || !validAnchor || !strings.Contains(image, "@sha256:") {
		return "not_applicable", ""
	}

	attestationCache.Lock()
	if cached, ok := attestationCache.items[image]; ok && now().Before(cached.expires) {
		attestationCache.Unlock()
		return cached.status, cached.checkedAt
	}
	attestationCache.Unlock()

	checkCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	output, err := run(checkCtx, "cosign", "verify-attestation",
		"--type", "https://slsa.dev/provenance/v1",
		"--certificate-identity-regexp", policy.identity,
		"--certificate-oidc-issuer", "https://token.actions.githubusercontent.com",
		"--certificate-github-workflow-repository", policy.repository,
		image,
	)
	status := classifyAttestationResult(output, err)
	// Found live in the 1.0.19 upgrade journey (2026-12-06): a cosign
	// killed by checkCtx's deadline comes back from exec.CommandContext as
	// a plain exit error ("signal: killed"), never as
	// context.DeadlineExceeded, so classifyAttestationResult's own context
	// check never matched and a slow Sigstore round-trip was reported as
	// "failed" - read as a bad signature - and cached as such for
	// attestationCacheTTL. The same happened whenever the dashboard request
	// that started the check went away (CheckStackAttestations runs on the
	// request's context). A check its context cut short reached no verdict
	// about the image at all, whatever cosign printed before dying.
	if status != "verified" && checkCtx.Err() != nil {
		status = "unavailable"
	}
	ttl := attestationCacheTTL
	if status == "unavailable" {
		ttl = attestationUnavailableTTL
	}
	checkedAt := now().UTC().Format(time.RFC3339)
	attestationCache.Lock()
	attestationCache.items[image] = attestationResult{status: status, checkedAt: checkedAt, expires: now().Add(ttl)}
	attestationCache.Unlock()
	return status, checkedAt
}

func classifyAttestationResult(output []byte, err error) string {
	if err == nil {
		return "verified"
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return "unavailable"
	}
	lower := strings.ToLower(string(output) + " " + err.Error())
	if strings.Contains(lower, "no attestations") || strings.Contains(lower, "no signatures") ||
		strings.Contains(lower, "manifest unknown") || strings.Contains(lower, "not found") {
		return "missing"
	}
	if strings.Contains(lower, "connection") || strings.Contains(lower, "timeout") ||
		strings.Contains(lower, "temporary") || strings.Contains(lower, "tls handshake") {
		return "unavailable"
	}
	return "failed"
}

// runAttestationCommand's own subprocess environment is one of two
// places this repository routes traffic through
// rootguard-attestation-proxy (the other is cmd/rootguard/main.go's
// githubReleaseTransport, for the GitHub Releases self-update-discovery
// check) - found live, cutting 1.0.0-rc.2: Core runs only on the
// `control` Docker network, deliberately `internal: true` (no route to
// the internet at all), so cosign's own outbound calls to GHCR/Sigstore
// can never succeed unmodified. Setting HTTPS_PROXY/HTTP_PROXY only on
// this exec.Cmd's own Env (never on the container's ambient
// environment) scopes the proxy to exactly this one subprocess.
// ROOTGUARD_ATTESTATION_PROXY_URL unset/empty (local dev's compose.yaml
// without the proxy service, unit tests, the integration/E2E fixtures)
// means no proxy env is set at all - unchanged, pre-proxy behavior.
func runAttestationCommand(ctx context.Context, name string, arguments ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, arguments...)
	if proxyURL := os.Getenv("ROOTGUARD_ATTESTATION_PROXY_URL"); proxyURL != "" {
		cmd.Env = append(os.Environ(), "HTTPS_PROXY="+proxyURL, "HTTP_PROXY="+proxyURL)
	}
	return cmd.CombinedOutput()
}
