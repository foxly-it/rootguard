package installer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPreflightRejectsInvalidNetworkValues(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(),
		Run: func(_ context.Context, _ ...string) ([]byte, error) {
			return []byte("ok"), nil
		},
	})

	report := manager.Preflight(context.Background(), Config{
		DNSBindAddress: "not-an-ip",
		DNSPort:        70000,
	})

	if report.Ready {
		t.Fatal("expected preflight to reject invalid settings")
	}
	if len(report.Checks) != 6 {
		t.Fatalf("expected six checks, got %d", len(report.Checks))
	}
}

func TestPreflightDefaultsAdGuardChannelToStable(t *testing.T) {
	manager := NewManager(Options{DataDir: t.TempDir(), Run: successfulDockerRun})
	report := manager.Preflight(context.Background(), Config{DNSBindAddress: "192.168.1.2", DNSPort: 53})
	if !report.Ready || report.Config.AdGuardChannel != "stable" {
		t.Fatalf("expected stable default, got %#v", report)
	}
}

func TestPreflightRejectsUnknownAdGuardChannel(t *testing.T) {
	manager := NewManager(Options{DataDir: t.TempDir(), Run: successfulDockerRun})
	report := manager.Preflight(context.Background(), Config{DNSBindAddress: "192.168.1.2", DNSPort: 53, AdGuardChannel: "edge"})
	if report.Ready || report.Checks[0].Code != "invalid_adguard_channel" {
		t.Fatalf("expected rejected channel, got %#v", report)
	}
}

func TestWriteComposeSelectsBetaImage(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(), UnboundImage: "unbound:test", AdGuardImage: "adguard:stable",
		AdGuardBetaImage: "adguard:beta", DNSNetworkCIDR: "172.29.53.0/24",
	})
	path, err := manager.writeCompose(Config{DNSBindAddress: "0.0.0.0", DNSPort: 53, AdGuardChannel: "beta"}, manager.unboundImage, manager.blockpageImage)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "image: adguard:beta") || strings.Contains(string(content), "image: adguard:stable") {
		t.Fatalf("expected beta image, got:\n%s", content)
	}
}

const (
	testAdGuard079 = "adguard/adguardhome:v0.107.79@sha256:aba9e3bf0613be3ba3755e1fc311b126e2c24bec25e18b6483894a88283074f0"
	testAdGuard080 = "adguard/adguardhome:v0.107.80@sha256:e2e1b48c832f0000000000000000000000000000000000000000000000000000"
	testAdGuard100 = "adguard/adguardhome:v1.0.0@sha256:f00a586f0d1caa74f149340bfb225014960310488ffa838406b89256900a96c2"
	testAdGuardB2  = "adguard/adguardhome:beta@sha256:2b77703b27730000000000000000000000000000000000000000000000000000"
)

// adGuardVersionRun fakes the two lookups keepNewerRunningAdGuard makes.
// running is "<Config.Image>|<version label>" of rootguard-adguard, or "" for
// no such container.
func adGuardVersionRun(running string) CommandRunner {
	labels := map[string]string{testAdGuard079: "v0.107.79", testAdGuard080: "v0.107.80", testAdGuard100: "v1.0.0", testAdGuardB2: "v1.0.0-b.2"}
	return func(_ context.Context, arguments ...string) ([]byte, error) {
		last := arguments[len(arguments)-1]
		switch {
		case arguments[0] == "container" && arguments[1] == "inspect" && last == "rootguard-adguard":
			if running == "" {
				return []byte("Error: No such container: rootguard-adguard"), errors.New("exit status 1")
			}
			return []byte(running + "\n"), nil
		case arguments[0] == "image" && arguments[1] == "inspect" && strings.Contains(strings.Join(arguments, " "), "org.opencontainers.image.version"):
			return []byte(labels[last] + "\n"), nil
		}
		return []byte("ok"), nil
	}
}

// TestRedeployNeverTakesAdGuardBackToAnOlderVersion covers keepNewerRunningAdGuard:
// setup run again on an installed stack must not recreate AdGuard from an
// install-day pin older than what an update installed, since AdGuard v0.107.x
// cannot read the schema v1.0.0 migrates to.
func TestRedeployNeverTakesAdGuardBackToAnOlderVersion(t *testing.T) {
	tests := map[string]struct {
		channel, stable, beta, running, want string
	}{
		"stable redeploy keeps the updated v1":       {channel: "stable", stable: testAdGuard079, running: testAdGuard100 + "|v1.0.0", want: testAdGuard100},
		"beta switch keeps v1 over an older beta":    {channel: "beta", stable: testAdGuard079, beta: testAdGuardB2, running: testAdGuard100 + "|v1.0.0", want: testAdGuard100},
		"a newer configured image still upgrades":    {channel: "stable", stable: testAdGuard100, running: testAdGuard080 + "|v0.107.80", want: testAdGuard100},
		"the same version keeps the configured pin":  {channel: "stable", stable: testAdGuard100, running: testAdGuard100 + "|v1.0.0", want: testAdGuard100},
		"no container yet uses the configured image": {channel: "stable", stable: testAdGuard079, running: "", want: testAdGuard079},
		"an unlabelled container changes nothing":    {channel: "stable", stable: testAdGuard079, running: "custom/adguard:mine|", want: testAdGuard079},
		"unknown output changes nothing":             {channel: "stable", stable: testAdGuard079, running: "healthy", want: testAdGuard079},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			manager := NewManager(Options{
				DataDir: t.TempDir(), AdGuardImage: test.stable, AdGuardBetaImage: test.beta,
				Run: adGuardVersionRun(test.running),
			})
			config := Config{AdGuardChannel: test.channel}
			if got := manager.keepNewerRunningAdGuard(context.Background(), manager.configuredAdGuardImage(config)); got != test.want {
				t.Fatalf("got %s, want %s", got, test.want)
			}
		})
	}
}

// TestResolveAndPinDigestsWritesTheKeptAdGuardImage proves the redeploy path
// actually writes keepNewerRunningAdGuard's choice into the stack definition.
func TestResolveAndPinDigestsWritesTheKeptAdGuardImage(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(), UnboundImage: "unbound:test", AdGuardImage: testAdGuard079,
		DNSNetworkCIDR: "172.29.53.0/24", Run: adGuardVersionRun(testAdGuard100 + "|v1.0.0"),
	})
	path, _, _, err := manager.resolveAndPinDigests(context.Background(), Config{DNSBindAddress: "0.0.0.0", DNSPort: 53, AdGuardChannel: "stable"})
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(content), "  adguard:\n    image: "+testAdGuard100+"\n") || strings.Contains(string(content), testAdGuard079) {
		t.Fatalf("expected the running v1.0.0 image in the stack definition, got:\n%s", content)
	}
}

const (
	testUnbound1010   = "ghcr.io/foxly-it/rootguard-unbound:1.0.10@sha256:1010000000000000000000000000000000000000000000000000000000000000"
	testUnbound1021   = "ghcr.io/foxly-it/rootguard-unbound@sha256:1021000000000000000000000000000000000000000000000000000000000000"
	testUnbound1022   = "ghcr.io/foxly-it/rootguard-unbound:1.0.22@sha256:1022000000000000000000000000000000000000000000000000000000000000"
	testBlockpage1010 = "ghcr.io/foxly-it/rootguard-blockpage:1.0.10@sha256:b010000000000000000000000000000000000000000000000000000000000000"
	testBlockpage1021 = "ghcr.io/foxly-it/rootguard-blockpage@sha256:b021000000000000000000000000000000000000000000000000000000000000"

	// The real build times of those releases (org.opencontainers.image.created).
	built1010 = "2026-11-05T15:45:48Z"
	built1021 = "2026-12-19T09:59:46Z"
	built1022 = "2026-12-25T15:07:30Z"
)

// releaseBuildRun fakes the lookups keepNewerRunningRelease makes. running
// maps a container name to "<Config.Image>|<created label>"; a missing entry
// means no such container.
func releaseBuildRun(running map[string]string) CommandRunner {
	built := map[string]string{
		testUnbound1010: built1010, testUnbound1021: built1021, testUnbound1022: built1022,
		testBlockpage1010: built1010, testBlockpage1021: built1021,
		"ghcr.io/foxly-it/rootguard-unbound:dev": "unknown",
	}
	return func(_ context.Context, arguments ...string) ([]byte, error) {
		last := arguments[len(arguments)-1]
		joined := strings.Join(arguments, " ")
		switch {
		case arguments[0] == "container" && arguments[1] == "inspect" && strings.Contains(joined, imageCreatedLabel):
			value, ok := running[last]
			if !ok {
				return []byte("Error: No such container: " + last), errors.New("exit status 1")
			}
			return []byte(value + "\n"), nil
		case arguments[0] == "image" && arguments[1] == "inspect" && strings.Contains(joined, imageCreatedLabel):
			return []byte(built[last] + "\n"), nil
		}
		return []byte("ok"), nil
	}
}

// TestRedeployNeverTakesUnboundOrBlockpageBackToAnOlderRelease covers
// keepNewerRunningRelease: setup run again on an installed stack took Unbound
// and the Blockpage from 1.0.21 back to the install-day 1.0.10 pins.
func TestRedeployNeverTakesUnboundOrBlockpageBackToAnOlderRelease(t *testing.T) {
	tests := map[string]struct {
		container, candidate, running, want string
	}{
		"redeploy keeps the updated Unbound":         {container: unboundContainer, candidate: testUnbound1010, running: testUnbound1021 + "|" + built1021, want: testUnbound1021},
		"redeploy keeps the updated Blockpage":       {container: blockpageContainer, candidate: testBlockpage1010, running: testBlockpage1021 + "|" + built1021, want: testBlockpage1021},
		"a newer configured image still upgrades":    {container: unboundContainer, candidate: testUnbound1022, running: testUnbound1021 + "|" + built1021, want: testUnbound1022},
		"the same image keeps the configured pin":    {container: unboundContainer, candidate: testUnbound1022, running: testUnbound1022 + "|" + built1022, want: testUnbound1022},
		"no container yet uses the configured image": {container: unboundContainer, candidate: testUnbound1010, running: "", want: testUnbound1010},
		"an unparsable build time changes nothing":   {container: unboundContainer, candidate: testUnbound1010, running: testUnbound1021 + "|unknown", want: testUnbound1010},
		"an unlabelled candidate changes nothing":    {container: unboundContainer, candidate: "ghcr.io/foxly-it/rootguard-unbound:dev", running: testUnbound1021 + "|" + built1021, want: "ghcr.io/foxly-it/rootguard-unbound:dev"},
		"a newer image without digest is not kept":   {container: unboundContainer, candidate: testUnbound1010, running: "ghcr.io/foxly-it/rootguard-unbound:1.0.21|" + built1021, want: testUnbound1010},
		"unknown output changes nothing":             {container: unboundContainer, candidate: testUnbound1010, running: "healthy", want: testUnbound1010},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			running := map[string]string{}
			if test.running != "" {
				running[test.container] = test.running
			}
			manager := NewManager(Options{DataDir: t.TempDir(), Run: releaseBuildRun(running)})
			if got := manager.keepNewerRunningRelease(context.Background(), test.container, test.candidate); got != test.want {
				t.Fatalf("got %s, want %s", got, test.want)
			}
		})
	}
}

// TestResolveAndPinDigestsKeepsUpdatedReleaseImages proves the redeploy path
// writes the kept Unbound and Blockpage images into the stack definition and
// hands exactly those to the attestation check.
func TestResolveAndPinDigestsKeepsUpdatedReleaseImages(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(), UnboundImage: testUnbound1010, BlockpageImage: testBlockpage1010, AdGuardImage: testAdGuard100,
		DNSNetworkCIDR: "172.29.53.0/24",
		Run: releaseBuildRun(map[string]string{
			unboundContainer:   testUnbound1021 + "|" + built1021,
			blockpageContainer: testBlockpage1021 + "|" + built1021,
		}),
	})
	path, unboundImage, blockpageImage, err := manager.resolveAndPinDigests(context.Background(), Config{DNSBindAddress: "192.168.1.2", DNSPort: 53, AdGuardChannel: "stable", BlockpageEnabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if unboundImage != testUnbound1021 || blockpageImage != testBlockpage1021 {
		t.Fatalf("attestation would check %s and %s, want the running 1.0.21 images", unboundImage, blockpageImage)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"  unbound:\n    image: " + testUnbound1021 + "\n", "  blockpage:\n    image: " + testBlockpage1021 + "\n"} {
		if !strings.Contains(string(content), want) {
			t.Fatalf("expected %q in the stack definition, got:\n%s", want, content)
		}
	}
	if strings.Contains(string(content), testUnbound1010) || strings.Contains(string(content), testBlockpage1010) {
		t.Fatalf("stack definition still names an install-day pin:\n%s", content)
	}
}

// noopAttestationVerifier lets tests that aren't specifically about the
// attestation gate itself exercise a real deploy()/restoreDeploy() flow
// without needing actual cosign infrastructure - stack.RequireAttestation
// (the real default) fails closed on a non-matching image for any
// service with a real signing policy, "unbound"/"blockpage" included,
// which every fixture image here is.
func noopAttestationVerifier(context.Context, string, string) error { return nil }

func successfulDockerRun(_ context.Context, arguments ...string) ([]byte, error) {
	if arguments[0] == "ps" {
		return []byte(""), nil
	}
	return []byte("ok"), nil
}

func TestInitialStatusUsesEmptyStepsArray(t *testing.T) {
	manager := NewManager(Options{DataDir: t.TempDir()})
	status := manager.Status()
	if status.Steps == nil {
		t.Fatal("expected an empty steps array, got nil")
	}
}

func TestPreflightRequiresDockerAndCompose(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(),
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if arguments[0] == "compose" {
				return nil, errors.New("missing")
			}
			return []byte("ok"), nil
		},
	})

	report := manager.Preflight(context.Background(), Config{
		DNSBindAddress: "192.168.1.2",
		DNSPort:        53,
	})

	if report.Ready {
		t.Fatal("expected missing compose plugin to fail preflight")
	}
}

// TestPreflightWarnsAboutUnpatchedDockerCPVersion covers the advisory
// added in review: RootGuard calls `docker cp` in three places
// (backupexport, backuprestore, updater rollback), so an Engine predating
// 29.5.1 - which fixed CVE-2026-41567, CVE-2026-41568, and
// CVE-2026-42306, all three docker cp vulnerabilities - is a real
// exposure. Deliberately never fails Preflight (see dockerCPPatchWarning's
// own doc comment on why).
func TestPreflightWarnsAboutUnpatchedDockerCPVersion(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(),
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if arguments[0] == "version" {
				return []byte("29.4.0\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	report := manager.Preflight(context.Background(), Config{
		DNSBindAddress: "192.168.1.2",
		DNSPort:        53,
	})

	if !report.Ready {
		t.Fatal("an unpatched-looking Docker Engine version must not fail preflight")
	}
	var warning *Check
	for i := range report.Checks {
		if report.Checks[i].Code == "docker_engine_cp_cve" {
			warning = &report.Checks[i]
		}
	}
	if warning == nil {
		t.Fatal("expected a docker_engine_cp_cve advisory check for Docker Engine 29.4.0")
	}
	if !warning.OK || warning.Level != "warning" || warning.Detail != "29.4.0" {
		t.Fatalf("unexpected advisory check: %#v", warning)
	}
}

// TestPreflightSkipsDockerCPAdvisoryForPatchedOrNonVersionValues covers
// the two genuinely silent cases: a Docker Engine already at or past
// 29.5.1 (nothing to report), and a value that isn't version-shaped at
// all (this package's own test suite's generic "ok" CommandRunner
// stand-in included - see dockerVersionLike's own doc comment on why
// that specifically must never gain an advisory of its own, or most of
// this file's other Preflight tests would need updating for an advisory
// they have nothing to do with).
func TestPreflightSkipsDockerCPAdvisoryForPatchedOrNonVersionValues(t *testing.T) {
	for _, version := range []string{"29.5.1", "29.6.0", "30.0.0", "ok"} {
		t.Run(version, func(t *testing.T) {
			manager := NewManager(Options{
				DataDir: t.TempDir(),
				Run: func(_ context.Context, arguments ...string) ([]byte, error) {
					if arguments[0] == "version" {
						return []byte(version + "\n"), nil
					}
					return []byte("ok"), nil
				},
			})

			report := manager.Preflight(context.Background(), Config{
				DNSBindAddress: "192.168.1.2",
				DNSPort:        53,
			})

			for _, check := range report.Checks {
				if check.Code == "docker_engine_cp_cve" || check.Code == "docker_engine_cp_cve_unknown" {
					t.Fatalf("did not expect a docker-cp advisory for version %q, got %#v", version, check)
				}
			}
		})
	}
}

// TestPreflightWarnsWhenDockerCPPatchLevelIsUnknown covers the case
// found in review: a version string that looks like a real attempt at a
// version (a distro-packaging suffix, e.g.) but that dockerCPPatchWarning
// can't read with the confidence dockerCPFixedVersion comparison needs -
// previously indistinguishable from "confirmed patched" (both produced
// total silence); now a distinct, lower-confidence advisory instead,
// still never failing Ready.
func TestPreflightWarnsWhenDockerCPPatchLevelIsUnknown(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(),
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if arguments[0] == "version" {
				return []byte("24.0.7-1ubuntu1\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	report := manager.Preflight(context.Background(), Config{
		DNSBindAddress: "192.168.1.2",
		DNSPort:        53,
	})

	if !report.Ready {
		t.Fatal("an unreadable Docker Engine version must not fail preflight")
	}
	var warning *Check
	for i := range report.Checks {
		if report.Checks[i].Code == "docker_engine_cp_cve_unknown" {
			warning = &report.Checks[i]
		}
	}
	if warning == nil {
		t.Fatal("expected a docker_engine_cp_cve_unknown advisory check for an unreadable version")
	}
	if !warning.OK || warning.Level != "warning" || warning.Detail != "24.0.7-1ubuntu1" {
		t.Fatalf("unexpected advisory check: %#v", warning)
	}
}

func TestPreflightReportsOccupiedDockerDNSPort(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(),
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if arguments[0] == "ps" {
				return []byte("existing-dns|0.0.0.0:53->53/tcp, 0.0.0.0:53->53/udp\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	report := manager.Preflight(context.Background(), Config{
		DNSBindAddress: "192.168.1.2",
		DNSPort:        53,
	})
	if report.Ready {
		t.Fatal("expected occupied DNS port to fail preflight")
	}
	check := report.Checks[len(report.Checks)-1]
	if check.Code != "dns_port_occupied" || check.Detail != "existing-dns" || check.Action == "" {
		t.Fatalf("unexpected occupied-port diagnostic: %#v", check)
	}
	// Pins the exact wording checkPortAvailable's extraction (found in
	// review) must preserve - it must not drift towards the blockpage
	// check's own, differently-worded action text.
	if check.Message != "DNS port 192.168.1.2:53 is already published." {
		t.Fatalf("unexpected occupied-port message: %q", check.Message)
	}
	if check.Action != "Stop or reconfigure the conflicting DNS service, then run the preflight again." {
		t.Fatalf("unexpected occupied-port action: %q", check.Action)
	}
}

// TestPreflightProbesHostPortWhenDockerPsIsClean covers a `docker ps` blind
// spot: a non-Docker process (e.g. systemd-resolved's stub listener) can
// hold the requested port without ever showing up as a container. The
// real-publish probe must catch it even though the docker-ps-based check
// alone would have reported the port free.
//
// The fake runner deliberately returns a generic error ("exit status 1")
// with the actual diagnostic text only in the output bytes, mirroring
// os/exec's CombinedOutput() split - the production runDocker happens to
// fold output into err.Error() too, but the CommandRunner contract doesn't
// require that, so the classification must work from output alone.
func TestPreflightProbesHostPortWhenDockerPsIsClean(t *testing.T) {
	manager := NewManager(Options{
		DataDir:       t.TempDir(),
		CoreContainer: "rootguard-core",
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			switch {
			case arguments[0] == "ps":
				return []byte(""), nil
			case arguments[0] == "run":
				return []byte("Bind for 0.0.0.0:53 failed: port is already allocated"), errors.New("exit status 1")
			}
			return []byte("ok"), nil
		},
	})

	report := manager.Preflight(context.Background(), Config{
		DNSBindAddress: "192.168.1.2",
		DNSPort:        53,
	})
	if report.Ready {
		t.Fatal("expected the host-port probe to fail preflight")
	}
	check := report.Checks[len(report.Checks)-1]
	if check.Code != "dns_port_occupied" || check.Detail == "" || check.Action == "" {
		t.Fatalf("unexpected probe diagnostic: %#v", check)
	}
}

// TestPreflightPassesWhenHostPortIsFree ensures the added probe doesn't
// introduce a false positive on the ordinary clean-host path.
func TestPreflightPassesWhenHostPortIsFree(t *testing.T) {
	manager := NewManager(Options{DataDir: t.TempDir(), CoreContainer: "rootguard-core", Run: successfulDockerRun})
	report := manager.Preflight(context.Background(), Config{DNSBindAddress: "192.168.1.2", DNSPort: 53})
	if !report.Ready {
		t.Fatalf("expected a free port to pass preflight, got %#v", report)
	}
}

// TestPreflightReportsOccupiedBlockpagePort is the regression test for a
// gap found in review: Preflight only ever checked the DNS port, so a host
// with something already bound to :80 (a common case - many hosts run a web
// server) was reported "ready", then failed only later, during deployment,
// when the blockpage container's own port publish collided with it. Mirrors
// TestPreflightReportsOccupiedDockerDNSPort, but for the blockpage's fixed
// port 80 with BlockpageEnabled set - the setting that actually gates
// whether that port gets published at all (see composeDNSFile).
func TestPreflightReportsOccupiedBlockpagePort(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(),
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if arguments[0] == "ps" {
				return []byte("existing-web|0.0.0.0:80->80/tcp\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	report := manager.Preflight(context.Background(), Config{
		DNSBindAddress:   "192.168.1.2",
		DNSPort:          53,
		BlockpageEnabled: true,
	})
	if report.Ready {
		t.Fatal("expected occupied blockpage port to fail preflight")
	}
	check := report.Checks[len(report.Checks)-1]
	if check.Code != "blockpage_port_occupied" || check.Detail != "existing-web" || check.Action == "" {
		t.Fatalf("unexpected occupied-blockpage-port diagnostic: %#v", check)
	}
	// Pins the exact wording checkPortAvailable's extraction (found in
	// review) must preserve - "or disable the blockpage" is specific to
	// this check and must not bleed into (or vanish from) the DNS one.
	if check.Message != "Blockpage port 192.168.1.2:80 is already published." {
		t.Fatalf("unexpected occupied-blockpage-port message: %q", check.Message)
	}
	if check.Action != "Stop or reconfigure the conflicting service, or disable the blockpage, then run the preflight again." {
		t.Fatalf("unexpected occupied-blockpage-port action: %q", check.Action)
	}
}

// TestPreflightSkipsBlockpagePortCheckWhenDisabled ensures a host with
// something on port 80 doesn't fail preflight when the blockpage - the only
// thing that would ever publish that port - isn't even enabled.
func TestPreflightSkipsBlockpagePortCheckWhenDisabled(t *testing.T) {
	manager := NewManager(Options{
		DataDir: t.TempDir(),
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if arguments[0] == "ps" {
				return []byte("existing-web|0.0.0.0:80->80/tcp\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	report := manager.Preflight(context.Background(), Config{
		DNSBindAddress:   "192.168.1.2",
		DNSPort:          53,
		BlockpageEnabled: false,
	})
	if !report.Ready {
		t.Fatalf("expected a disabled blockpage to skip the port-80 check, got %#v", report)
	}
}

// TestPreflightAcceptsPortsTheStackItselfPublishes is the regression test for
// a second setup run on an installed host, seen on the test VM with 1.0.23:
// occupiedDockerPort already ignores rootguard-* containers, but the host
// probe then tried to bind the very port RootGuard's own AdGuard Home or
// blockpage holds, so the preflight called DNS and port 80 busy - even for an
// unchanged config or just another AdGuard channel. The fake probe reports
// every bind as taken, like a host where those containers run, and records
// which publications it was asked about: a case that must still be probed
// therefore fails, which is what proves the probe ran.
func TestPreflightAcceptsPortsTheStackItselfPublishes(t *testing.T) {
	cases := []struct {
		name      string
		ps        string
		bind      string
		port      int
		blockpage bool
		probed    []string // publications the host probe was asked about
		failed    string   // code of the failing check; empty means ready
	}{
		{
			name: "unchanged config with the blockpage",
			ps: "rootguard-adguard|192.168.178.7:53->53/tcp, 192.168.178.7:53->53/udp\n" +
				"rootguard-blockpage|192.168.178.7:80->8080/tcp\n" +
				"rootguard-webapp|0.0.0.0:8080->8080/tcp, [::]:8080->8080/tcp\n",
			bind: "192.168.178.7", port: 53, blockpage: true,
		},
		{
			name: "own wildcard publication, specific address requested",
			ps:   "rootguard-adguard|0.0.0.0:53->53/tcp, [::]:53->53/tcp, 0.0.0.0:53->53/udp, [::]:53->53/udp\n",
			bind: "192.168.1.2", port: 53,
		},
		{
			name: "own publication on another port",
			ps:   "rootguard-adguard|192.168.1.2:53->53/tcp\n",
			bind: "192.168.1.2", port: 5353,
			probed: []string{"192.168.1.2:5353:1"}, failed: "dns_port_occupied",
		},
		{
			name: "own publication on another address",
			ps:   "rootguard-adguard|192.168.1.3:53->53/tcp\n",
			bind: "192.168.1.2", port: 53,
			probed: []string{"192.168.1.2:53:1"}, failed: "dns_port_occupied",
		},
		{
			name: "wildcard requested while the own publication is specific",
			ps:   "rootguard-adguard|192.168.1.2:53->53/tcp\n",
			bind: "0.0.0.0", port: 53,
			probed: []string{"0.0.0.0:53:1"}, failed: "dns_port_occupied",
		},
		{
			name: "port 80 held by the WebApp, not the blockpage",
			ps: "rootguard-adguard|192.168.1.2:53->53/tcp\n" +
				"rootguard-webapp|192.168.1.2:80->8080/tcp\n",
			bind: "192.168.1.2", port: 53, blockpage: true,
			probed: []string{"192.168.1.2:80:1"}, failed: "blockpage_port_occupied",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var probed []string
			manager := NewManager(Options{
				DataDir:       t.TempDir(),
				CoreContainer: "rootguard-core",
				Run: func(_ context.Context, arguments ...string) ([]byte, error) {
					switch arguments[0] {
					case "ps":
						return []byte(tc.ps), nil
					case "run":
						for i, argument := range arguments {
							if argument == "-p" && i+1 < len(arguments) {
								probed = append(probed, strings.TrimSuffix(arguments[i+1], "/tcp"))
								break
							}
						}
						return []byte("Bind failed: port is already allocated"), errors.New("exit status 125")
					}
					return []byte("ok"), nil
				},
			})

			report := manager.Preflight(context.Background(), Config{
				DNSBindAddress:   tc.bind,
				DNSPort:          tc.port,
				BlockpageEnabled: tc.blockpage,
			})
			if strings.Join(probed, ",") != strings.Join(tc.probed, ",") {
				t.Fatalf("host probe ran for %q, want %q", probed, tc.probed)
			}
			if tc.failed != "" {
				if report.Ready {
					t.Fatalf("expected %s, got a ready preflight: %#v", tc.failed, report.Checks)
				}
				for _, check := range report.Checks {
					if check.Code == tc.failed && !check.OK {
						return
					}
				}
				t.Fatalf("expected a failed %s check, got %#v", tc.failed, report.Checks)
			}
			if !report.Ready {
				t.Fatalf("expected the stack's own publications to pass, got %#v", report.Checks)
			}
			owners := map[string]string{"dns_port_available": adGuardContainer, "blockpage_port_available": blockpageContainer}
			seen := 0
			for _, check := range report.Checks {
				owner, ok := owners[check.ID]
				if !ok {
					continue
				}
				seen++
				if check.Code != check.ID || !strings.Contains(check.Detail, owner) {
					t.Fatalf("expected %s to name %s as the holder, got %#v", check.ID, owner, check)
				}
			}
			if want := map[bool]int{false: 1, true: 2}[tc.blockpage]; seen != want {
				t.Fatalf("expected %d port checks, got %d: %#v", want, seen, report.Checks)
			}
		})
	}
}

// TestRunComposeUpRetriesTransientPortBindConflict covers the race a static
// `docker ps` preflight check cannot rule out: a container that just
// stopped can hold its published port for a moment after it's gone from
// `docker ps`, so the very next `up -d` on that port needs a short retry
// instead of failing the whole deployment outright.
//
// As in TestPreflightProbesHostPortWhenDockerPsIsClean, the diagnostic text
// lives only in the output bytes, not err.Error(), to prove the retry
// doesn't depend on the production runner's convention of folding output
// into the error text.
func TestRunComposeUpRetriesTransientPortBindConflict(t *testing.T) {
	var attempts int
	manager := NewManager(Options{
		DataDir:                t.TempDir(),
		ComposeUpRetryAttempts: 3,
		ComposeUpRetryDelay:    time.Millisecond,
		Run: func(_ context.Context, _ ...string) ([]byte, error) {
			attempts++
			if attempts < 3 {
				return []byte("Bind for 0.0.0.0:53 failed: port is already allocated"), errors.New("exit status 1")
			}
			return []byte("ok"), nil
		},
	})

	if _, err := manager.runComposeUp(context.Background(), "compose", "up", "-d"); err != nil {
		t.Fatalf("expected the third attempt to succeed, got: %v", err)
	}
	if attempts != 3 {
		t.Fatalf("expected exactly 3 attempts, got %d", attempts)
	}
}

// TestRunComposeUpDoesNotRetryUnrelatedErrors ensures the retry is scoped
// to the specific transient port-bind race - any other failure (a bad
// image reference, a misconfigured mount, ...) must fail immediately
// rather than silently retrying and delaying the user's error by seconds.
func TestRunComposeUpDoesNotRetryUnrelatedErrors(t *testing.T) {
	var attempts int
	manager := NewManager(Options{
		DataDir:                t.TempDir(),
		ComposeUpRetryAttempts: 3,
		ComposeUpRetryDelay:    time.Millisecond,
		Run: func(_ context.Context, _ ...string) ([]byte, error) {
			attempts++
			return nil, errors.New("no such image: adguard:missing")
		},
	})

	if _, err := manager.runComposeUp(context.Background(), "compose", "up", "-d"); err == nil {
		t.Fatal("expected the unrelated error to be returned")
	}
	if attempts != 1 {
		t.Fatalf("expected exactly 1 attempt for a non-port-bind error, got %d", attempts)
	}
}

func TestDeploymentErrorsUseStableDiagnosticCodes(t *testing.T) {
	tests := []struct {
		phase string
		err   error
		code  string
	}{
		{"pull", errors.New("registry unavailable"), "image_pull_failed"},
		{"start", errors.New("Bind for 0.0.0.0:53 failed: port is already allocated"), "dns_port_occupied"},
		{"start", errors.New("listen tcp: cannot assign requested address"), "host_address_unavailable"},
		{"prepare", errors.New("read-only file system"), "state_write_failed"},
	}
	for _, test := range tests {
		diagnostic := classifyDeploymentError(test.phase, test.err)
		if diagnostic.Code != test.code || diagnostic.Phase != test.phase || diagnostic.Action == "" || !diagnostic.Retryable {
			t.Fatalf("unexpected diagnostic for %s: %#v", test.code, diagnostic)
		}
	}
}

func TestInterruptedDeploymentGetsRecoverableDiagnostic(t *testing.T) {
	dataDir := t.TempDir()
	data := `{"state":"deploying","steps":[{"id":"pull","status":"running","message":"pulling"}],"updated_at":"2026-07-28T00:00:00Z"}`
	if err := os.WriteFile(filepath.Join(dataDir, "status.json"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	manager := NewManager(Options{DataDir: dataDir})
	status := manager.Status()
	if status.State != StateFailed || status.Diagnostic == nil ||
		status.Diagnostic.Code != "deployment_interrupted" || !status.Diagnostic.Retryable {
		t.Fatalf("unexpected interrupted status: %#v", status)
	}
}

func TestRenderedComposeKeepsAdministrationPrivate(t *testing.T) {
	content, err := renderCompose(
		Config{DNSBindAddress: "192.168.1.2", DNSPort: 53},
		"ghcr.io/foxly-it/rootguard-unbound:latest",
		"adguard/adguardhome:v0.107.78",
		"ghcr.io/foxly-it/rootguard-blockpage:latest",
		"172.29.53.0/24",
	)
	if err != nil {
		t.Fatal(err)
	}

	for _, expected := range []string{
		`"192.168.1.2:53:53/tcp"`,
		`"192.168.1.2:53:53/udp"`,
		`io.rootguard.managed: "true"`,
		`external: true`,
		// AdGuard needs its own pinned address, not a dynamically assigned
		// one - unpinned, it can grab unbound's reserved 172.29.53.2 slot
		// whenever that happens to be free (e.g. while unbound is being
		// recreated during an update), permanently blocking unbound from
		// reclaiming its own statically configured address.
		"ipv4_address: 172.29.53.4",
	} {
		if !strings.Contains(content, expected) {
			t.Fatalf("rendered compose is missing %q", expected)
		}
	}
	if strings.Contains(content, "3000:3000") || strings.Contains(content, "80:80") {
		t.Fatal("AdGuard administration must not be published")
	}
}

func TestRenderedComposeBlockpageIsOptional(t *testing.T) {
	enabled, err := renderCompose(
		Config{DNSBindAddress: "192.168.1.2", DNSPort: 53, BlockpageEnabled: true},
		"rootguard-unbound:test",
		"adguard:test",
		"ghcr.io/foxly-it/rootguard-blockpage:latest",
		"172.29.53.0/24",
	)
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{
		"rootguard-blockpage",
		"ghcr.io/foxly-it/rootguard-blockpage:latest",
		`"192.168.1.2:80:8080/tcp"`,
		`io.rootguard.component: "blockpage"`,
		"cap_add: [CHOWN, SETUID, SETGID]",
		"ipv4_address: 172.29.53.3",
		"rootguard-adguard-auth:/etc/nginx/secrets:ro",
		"- /etc/nginx/conf.d",
		"rootguard-adguard-auth:\n    external: true",
	} {
		if !strings.Contains(enabled, expected) {
			t.Fatalf("expected enabled compose to contain %q:\n%s", expected, enabled)
		}
	}

	disabled, err := renderCompose(
		Config{DNSBindAddress: "192.168.1.2", DNSPort: 53, BlockpageEnabled: false},
		"rootguard-unbound:test",
		"adguard:test",
		"ghcr.io/foxly-it/rootguard-blockpage:latest",
		"172.29.53.0/24",
	)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(disabled, "blockpage") {
		t.Fatalf("expected disabled compose to omit the blockpage service:\n%s", disabled)
	}
}

func TestDeploymentPersistsCompletedState(t *testing.T) {
	dataDir := t.TempDir()
	var mu sync.Mutex
	var commands []string
	manager := NewManager(Options{
		DataDir:             dataDir,
		CoreContainer:       "rootguard-core",
		UnboundImage:        "rootguard-unbound:test",
		AdGuardImage:        "adguard:test",
		DNSNetworkCIDR:      "172.29.53.0/24",
		AttestationVerifier: noopAttestationVerifier,
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			mu.Lock()
			commands = append(commands, strings.Join(arguments, " "))
			mu.Unlock()
			if len(arguments) >= 2 && arguments[0] == "container" && arguments[1] == "inspect" {
				return []byte("healthy\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	_, err := manager.Start(context.Background(), Config{
		DNSBindAddress: "192.168.1.2",
		DNSPort:        53,
	})
	if err != nil {
		t.Fatal(err)
	}

	waitForDeploymentDone(t, manager)
	if status := manager.Status(); status.State != StateInstalled {
		t.Fatalf("expected installed state, got %#v", status)
	}

	reloaded := NewManager(Options{DataDir: dataDir})
	if status := reloaded.Status(); status.State != StateInstalled {
		t.Fatalf("expected persisted installed state, got %#v", status)
	}

	mu.Lock()
	allCommands := strings.Join(commands, "\n")
	mu.Unlock()
	for _, expected := range []string{
		"compose version", "compose --project-name rootguard-dns", "inspect --format",
		// Pinned, not a bare "network connect" - an unpinned connect lets
		// Docker hand the controller whatever address happens to be free,
		// including unbound's or blockpage's own reserved slot if that
		// service is down at the moment the controller (re)connects.
		"network connect --ip 172.29.53.5 rootguard-dns",
	} {
		if !strings.Contains(allCommands, expected) {
			t.Fatalf("expected command containing %q in:\n%s", expected, allCommands)
		}
	}
	if strings.Contains(allCommands, "rootguard-blockpage") {
		t.Fatalf("expected no blockpage config reload when the blockpage is disabled:\n%s", allCommands)
	}
}

func TestReconcilePinsControllerNetworkAddress(t *testing.T) {
	dataDir := t.TempDir()
	var mu sync.Mutex
	var commands []string
	manager := NewManager(Options{
		DataDir:             dataDir,
		CoreContainer:       "rootguard-core",
		UnboundImage:        "rootguard-unbound:test",
		AdGuardImage:        "adguard:test",
		DNSNetworkCIDR:      "172.29.53.0/24",
		AttestationVerifier: noopAttestationVerifier,
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			mu.Lock()
			commands = append(commands, strings.Join(arguments, " "))
			mu.Unlock()
			if len(arguments) >= 2 && arguments[0] == "container" && arguments[1] == "inspect" {
				return []byte("healthy\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	if _, err := manager.Start(context.Background(), Config{DNSBindAddress: "192.168.1.2", DNSPort: 53}); err != nil {
		t.Fatal(err)
	}
	waitForDeploymentDone(t, manager)

	mu.Lock()
	commands = nil
	mu.Unlock()

	if err := manager.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}

	mu.Lock()
	allCommands := strings.Join(commands, "\n")
	mu.Unlock()
	if !strings.Contains(allCommands, "network connect --ip 172.29.53.5 rootguard-dns rootguard-core") {
		t.Fatalf("expected Reconcile to reconnect with a pinned address, got:\n%s", allCommands)
	}
}

func TestDeploymentRestartsBlockpageAfterBootstrapWhenEnabled(t *testing.T) {
	dataDir := t.TempDir()
	var mu sync.Mutex
	var commands []string
	manager := NewManager(Options{
		DataDir:             dataDir,
		CoreContainer:       "rootguard-core",
		UnboundImage:        "rootguard-unbound:test",
		AdGuardImage:        "adguard:test",
		BlockpageImage:      "ghcr.io/foxly-it/rootguard-blockpage:latest",
		DNSNetworkCIDR:      "172.29.53.0/24",
		AttestationVerifier: noopAttestationVerifier,
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			mu.Lock()
			commands = append(commands, strings.Join(arguments, " "))
			mu.Unlock()
			if len(arguments) >= 2 && arguments[0] == "container" && arguments[1] == "inspect" {
				return []byte("healthy\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	_, err := manager.Start(context.Background(), Config{
		DNSBindAddress:   "192.168.1.2",
		DNSPort:          53,
		BlockpageEnabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	waitForDeploymentDone(t, manager)
	if status := manager.Status(); status.State != StateInstalled {
		t.Fatalf("expected installed state, got %#v", status)
	}

	mu.Lock()
	allCommands := strings.Join(commands, "\n")
	mu.Unlock()
	for _, expected := range []string{
		"exec rootguard-blockpage sh /docker-entrypoint.d/19-render-blockpage-conf.sh",
		"exec rootguard-blockpage nginx -s reload",
	} {
		if !strings.Contains(allCommands, expected) {
			t.Fatalf("expected blockpage config to be re-rendered and reloaded after bootstrap so it picks up its AdGuard auth token, missing %q in:\n%s", expected, allCommands)
		}
	}
	if strings.Contains(allCommands, "restart rootguard-blockpage") {
		t.Fatalf("expected a config reload, not a container restart (races AdGuard's dynamic IP for blockpage's static one), got:\n%s", allCommands)
	}
}

func TestRenderedComposeRejectsInvalidInternalNetwork(t *testing.T) {
	_, err := renderCompose(
		Config{DNSBindAddress: "0.0.0.0", DNSPort: 53},
		"rootguard-unbound:test",
		"adguard:test",
		"rootguard-blockpage:test",
		"not-a-network",
	)
	if err == nil {
		t.Fatal("expected invalid internal network to be rejected")
	}
}

// TestPersistLockedReportsFailureViaOnPersistError is the regression
// test for a review finding: nearly every call site of persistLocked
// discards its returned error entirely ("_ = m.persistLocked()"), so a
// full disk or permissions problem could leave Status silently out of
// date with no visibility anywhere. persistLocked now reports any
// failure through the injectable OnPersistError hook before returning
// it, regardless of what the caller does with the return value.
func TestPersistLockedReportsFailureViaOnPersistError(t *testing.T) {
	// A regular file where DataDir expects a directory - os.MkdirAll
	// reliably fails against this on every OS.
	blocker := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(blocker, "installation")

	var reported error
	manager := NewManager(Options{
		DataDir:        dataDir,
		OnPersistError: func(err error) { reported = err },
	})

	if err := manager.persist(); err == nil {
		t.Fatal("expected persist to fail against a path blocked by a file")
	}
	if reported == nil {
		t.Fatal("expected OnPersistError to be called with the failure")
	}
}

// TestStatusSurfacesPersistFailureAndSelfHeals is the regression test for a
// follow-up review finding: OnPersistError above made a failed write
// diagnosable from the container's own logs, but Status() itself still
// reported whatever the in-memory state was with no indication the on-disk
// record backing it might be stale. PersistError/PersistErrorAt must
// appear in Status() the moment a persist fails, and disappear again the
// moment a later persist succeeds - self-healing once the underlying
// disk/permissions problem does, without any caller needing to notice or
// retry anything itself.
func TestStatusSurfacesPersistFailureAndSelfHeals(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocker, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(blocker, "installation")

	manager := NewManager(Options{DataDir: dataDir})

	if err := manager.persist(); err == nil {
		t.Fatal("expected persist to fail against a path blocked by a file")
	}
	status := manager.Status()
	if status.PersistError == "" {
		t.Fatal("expected Status() to report a persist error")
	}
	if status.PersistErrorAt.IsZero() {
		t.Fatal("expected Status() to report when the persist error occurred")
	}

	// Repoint at a real, writable directory - the same recovery an
	// operator fixing a full disk or a permissions problem would perform -
	// and confirm the very next successful persist clears both fields.
	manager.dataDir = t.TempDir()
	if err := manager.persist(); err != nil {
		t.Fatal(err)
	}
	status = manager.Status()
	if status.PersistError != "" {
		t.Fatalf("expected PersistError to clear after a successful persist, got %q", status.PersistError)
	}
	if !status.PersistErrorAt.IsZero() {
		t.Fatalf("expected PersistErrorAt to clear after a successful persist, got %v", status.PersistErrorAt)
	}
}

// TestDeployRefusesActivationWhenAttestationFails is the regression test
// for a review finding: RequireAttestation was wired into both updater
// packages, but never into this one, so a fresh install's very first
// Unbound activation - often the only deployment event most
// installations ever have - skipped the check entirely. Uses a fake
// verifier rather than a real cosign binary; DiscoverHosts-style unit
// tests can't exercise the real cosign path anyway.
func TestDeployRefusesActivationWhenAttestationFails(t *testing.T) {
	dataDir := t.TempDir()
	manager := NewManager(Options{
		DataDir:        dataDir,
		CoreContainer:  "rootguard-core",
		UnboundImage:   "rootguard-unbound:test",
		AdGuardImage:   "adguard:test",
		DNSNetworkCIDR: "172.29.53.0/24",
		AttestationVerifier: func(_ context.Context, service, _ string) error {
			return fmt.Errorf("attestation for %s is missing", service)
		},
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if len(arguments) >= 2 && arguments[0] == "container" && arguments[1] == "inspect" {
				return []byte("healthy\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	if _, err := manager.Start(context.Background(), Config{DNSBindAddress: "192.168.1.2", DNSPort: 53}); err != nil {
		t.Fatal(err)
	}
	waitForDeploymentDone(t, manager)
	status := manager.Status()
	if status.State != StateFailed {
		t.Fatalf("expected the deployment to fail closed on a failed attestation, got %#v", status)
	}
	if !strings.Contains(status.Error, "attestation") {
		t.Fatalf("expected the failure to mention attestation, got %q", status.Error)
	}
}

// TestDeployResolvesDigestBeforeAttestation is the regression test for a
// follow-up review finding: TestDeployRefusesActivationWhenAttestationFails
// above uses a fake AttestationVerifier, which happily accepts whatever
// image string it's handed - it can't catch a bug in what deploy() actually
// hands the real verifier. In production, deploy() passed
// Options.UnboundImage straight through unchanged: a plain "repo:tag"
// reference. stack.RequireAttestation (the real, default verifier) requires
// an explicit "repo@sha256:..." reference and short-circuits to
// "not_applicable" - itself a hard refusal, see RequireAttestation's own
// doc comment - for anything else, without ever invoking cosign at all. So
// every real deploy, even of a correctly signed release, failed here
// exactly the same way a forged one would have, just for a different
// reason. This test leaves AttestationVerifier unset (defaults to the real
// stack.RequireAttestation) and gives Run a "docker pull" stub that
// reports a digest the same way the real docker CLI does ("Digest:
// sha256:...", once pulling finishes) - deploy() must resolve that
// digest and hand stack.RequireAttestation a "@sha256:"-qualified
// reference, so the
// resulting failure comes from an actual (failing, since no real cosign
// binary or signed image exists in this test) attestation attempt, not
// from the short-circuit that made every deploy fail closed regardless of
// whether the image was ever really attested.
func TestDeployResolvesDigestBeforeAttestation(t *testing.T) {
	dataDir := t.TempDir()
	const digest = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	manager := NewManager(Options{
		DataDir:        dataDir,
		CoreContainer:  "rootguard-core",
		UnboundImage:   "rootguard-unbound:test",
		AdGuardImage:   "adguard:test",
		DNSNetworkCIDR: "172.29.53.0/24",
		// AttestationVerifier intentionally left unset: NewManager defaults
		// it to the real stack.RequireAttestation, not a fake.
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if len(arguments) >= 2 && arguments[0] == "pull" && arguments[1] == "rootguard-unbound:test" {
				return []byte("Status: Downloaded newer image\nDigest: " + digest + "\n"), nil
			}
			if len(arguments) >= 2 && arguments[0] == "container" && arguments[1] == "inspect" {
				return []byte("healthy\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	if _, err := manager.Start(context.Background(), Config{DNSBindAddress: "192.168.1.2", DNSPort: 53}); err != nil {
		t.Fatal(err)
	}
	waitForDeploymentDone(t, manager)
	status := manager.Status()
	if status.State != StateFailed {
		t.Fatalf("expected deployment to fail closed (no real cosign attestation available in tests), got %#v", status)
	}
	if !strings.Contains(status.Error, "attestation") {
		t.Fatalf("expected the failure to mention attestation, got %q", status.Error)
	}
	if strings.Contains(status.Error, "not_applicable") {
		t.Fatalf("attestation must have been checked against a digest-qualified image, not short-circuited as not_applicable: %q", status.Error)
	}
	written, err := os.ReadFile(filepath.Join(dataDir, "compose.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(written), "rootguard-unbound@"+digest) {
		t.Fatalf("expected the stack definition to be pinned to the resolved digest, got:\n%s", written)
	}
	if strings.Contains(string(written), "rootguard-unbound:test") {
		t.Fatalf("expected the mutable tag reference to be replaced, got:\n%s", written)
	}
}

// TestResolveDigestPrefersPullOutputOverStaleRepoDigests is the
// regression test for a follow-up review finding: resolveDigest used to
// inspect the local image object's full .RepoDigests list and take the
// *first* entry matching this repo - a real, previously-hit failure mode
// (see digestFromPullOutput's own doc comment) if that list ever
// contains more than one digest for the same repo, since a local image
// object isn't scoped to "what was just pulled". Gives the pull mock the
// *correct*, freshly-pulled digest and the image-inspect fallback mock a
// deliberately different, stale one - resolveDigest must return the
// pull-reported digest, proving the primary path is actually used
// instead of silently falling through to the stale fallback.
func TestResolveDigestPrefersPullOutputOverStaleRepoDigests(t *testing.T) {
	const freshDigest = "sha256:2222222222222222222222222222222222222222222222222222222222222222"
	const staleDigest = "sha256:9999999999999999999999999999999999999999999999999999999999999999"
	manager := NewManager(Options{
		DataDir: t.TempDir(),
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if len(arguments) >= 2 && arguments[0] == "pull" {
				return []byte("Digest: " + freshDigest + "\n"), nil
			}
			if len(arguments) >= 2 && arguments[0] == "image" && arguments[1] == "inspect" {
				// Simulates a local image object carrying more than one
				// RepoDigest for this repo - the stale one deliberately
				// listed first, matching the exact shape that used to
				// fool the old first-match loop.
				return []byte("rootguard-unbound@" + staleDigest + "|rootguard-unbound@" + freshDigest + "|\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	got := manager.resolveDigest(context.Background(), "rootguard-unbound:test")
	want := "rootguard-unbound@" + freshDigest
	if got != want {
		t.Fatalf("resolveDigest() = %q, want %q (must prefer the freshly-pulled digest over a stale .RepoDigests entry)", got, want)
	}
}

// TestResolveDigestFallsBackToRepoDigestsWhenPullOutputIsUnparsable
// covers the deliberate fallback path: an unexpected pull-output shape
// (or a failed pull) must not leave resolveDigest returning the original
// mutable tag when the local image-inspect fallback can still answer.
func TestResolveDigestFallsBackToRepoDigestsWhenPullOutputIsUnparsable(t *testing.T) {
	const digest = "sha256:3333333333333333333333333333333333333333333333333333333333333333"
	manager := NewManager(Options{
		DataDir: t.TempDir(),
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			if len(arguments) >= 2 && arguments[0] == "pull" {
				return []byte("Status: Image is up to date\n"), nil // no "Digest:" line
			}
			if len(arguments) >= 2 && arguments[0] == "image" && arguments[1] == "inspect" {
				return []byte("rootguard-unbound@" + digest + "|\n"), nil
			}
			return []byte("ok"), nil
		},
	})

	got := manager.resolveDigest(context.Background(), "rootguard-unbound:test")
	want := "rootguard-unbound@" + digest
	if got != want {
		t.Fatalf("resolveDigest() = %q, want %q (must fall back to the RepoDigests lookup)", got, want)
	}
}

// TestImageRepoHandlesRegistryPort is the regression test for a follow-up
// review finding: the previous strings.Cut(image, ":") (first colon)
// mis-split any image reference naming a registry host:port, e.g.
// "registry.example:5000/rootguard-unbound:tag" became repo=
// "registry.example" - silently breaking the digest lookup for that
// entire class of reference. imageRepo instead only treats a colon after
// the last "/" as the tag separator.
func TestImageRepoHandlesRegistryPort(t *testing.T) {
	tests := map[string]struct {
		wantRepo string
		wantOK   bool
	}{
		"rootguard-unbound:test":                         {"rootguard-unbound", true},
		"registry.example:5000/rootguard-unbound:tag":    {"registry.example:5000/rootguard-unbound", true},
		"registry.example:5000/ns/rootguard-unbound:tag": {"registry.example:5000/ns/rootguard-unbound", true},
		"ghcr.io/foxly-it/rootguard-unbound:1.0.0-rc.1":  {"ghcr.io/foxly-it/rootguard-unbound", true},
		"registry.example:5000/rootguard-unbound":        {"", false}, // registry:port, no tag
		"rootguard-unbound":                              {"", false}, // no tag at all
	}
	for image, want := range tests {
		repo, ok := imageRepo(image)
		if repo != want.wantRepo || ok != want.wantOK {
			t.Errorf("imageRepo(%q) = (%q, %v), want (%q, %v)", image, repo, ok, want.wantRepo, want.wantOK)
		}
	}
}

// TestRestoreRefusesActivationWhenAttestationFails is
// TestDeployRefusesActivationWhenAttestationFails's counterpart for the
// separate restoreDeploy code path (Restore), which has its own point of
// no return before compose up.
func TestRestoreRefusesActivationWhenAttestationFails(t *testing.T) {
	dataDir := t.TempDir()
	manager := NewManager(Options{
		DataDir:        dataDir,
		CoreContainer:  "rootguard-core",
		UnboundImage:   "rootguard-unbound:test",
		AdGuardImage:   "adguard:test",
		DNSNetworkCIDR: "172.29.53.0/24",
		AttestationVerifier: func(_ context.Context, service, _ string) error {
			return fmt.Errorf("attestation for %s is missing", service)
		},
		Run: func(_ context.Context, arguments ...string) ([]byte, error) {
			// RestorePreflight's own per-resource existence check
			// ("container inspect ...", "volume inspect ...", "network
			// inspect ...") needs to report every managed resource as
			// absent for Restore to even consider this a clean target -
			// unrelated to the attestation gate this test is actually
			// about, but a precondition Restore checks first.
			if len(arguments) >= 2 && arguments[1] == "inspect" {
				return []byte("no such resource"), errors.New("exit status 1")
			}
			return []byte("ok"), nil
		},
	})

	_, err := manager.Restore(context.Background(), Config{DNSBindAddress: "192.168.1.2", DNSPort: 53},
		func(context.Context) error { return nil })
	if err == nil || !strings.Contains(err.Error(), "attestation") {
		t.Fatalf("expected Restore to fail closed on a failed attestation, got %v", err)
	}
}

// TestRestoreDeployCleansUpEvenAfterTheRequestContextDies is the
// regression test for a round-3 correctness-review finding:
// restoreDeploy's own cleanup (network disconnect + compose down, run
// whenever a later step fails after "create" already succeeded) used to
// run on the same ctx passed in from the caller - which, in production,
// is the HTTP request context (api/backup_restore.go's r.Context()). A
// client that drops the connection mid-restore cancels that exact ctx,
// and dockercli.Run's exec.CommandContext refuses to even start a
// process against an already-canceled context - so the cleanup silently
// did nothing, leaving created containers/volumes/network attachment
// behind. Simulates that by canceling the parent context from inside
// restoreData (the step that runs right after "create", exactly where
// production's created=true already holds) and asserting the two
// cleanup commands still see a live, uncanceled context.
func TestRestoreDeployCleansUpEvenAfterTheRequestContextDies(t *testing.T) {
	parent, cancelParent := context.WithCancel(context.Background())
	defer cancelParent()

	var mu sync.Mutex
	var cleanupCommandsWithLiveContext int
	manager := NewManager(Options{
		DataDir:        t.TempDir(),
		CoreContainer:  "rootguard-core",
		UnboundImage:   "rootguard-unbound:test",
		AdGuardImage:   "adguard:test",
		DNSNetworkCIDR: "172.29.53.0/24",
		Run: func(ctx context.Context, arguments ...string) ([]byte, error) {
			mu.Lock()
			defer mu.Unlock()
			if len(arguments) >= 2 && arguments[1] == "inspect" {
				return []byte("no such resource"), errors.New("exit status 1")
			}
			isCleanupCommand := len(arguments) >= 2 &&
				((arguments[0] == "network" && arguments[1] == "disconnect") ||
					(arguments[0] == "compose" && arguments[len(arguments)-1] == "--remove-orphans"))
			if isCleanupCommand && ctx.Err() == nil {
				cleanupCommandsWithLiveContext++
			}
			return []byte("ok"), nil
		},
	})

	_, err := manager.Restore(parent, Config{DNSBindAddress: "192.168.1.2", DNSPort: 53},
		func(context.Context) error {
			// Mirrors a client disconnecting mid-restore: the request
			// context dies exactly at the point production's created is
			// already true.
			cancelParent()
			return errors.New("client disconnected")
		})
	if err == nil || !strings.Contains(err.Error(), "client disconnected") {
		t.Fatalf("expected Restore to surface the restoreData error, got %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if cleanupCommandsWithLiveContext != 2 {
		t.Fatalf("expected both cleanup commands (network disconnect, compose down) to run with a live context, got %d", cleanupCommandsWithLiveContext)
	}
}
