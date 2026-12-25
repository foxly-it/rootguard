# Operations

## Useful commands

```shell
# Control plane status
docker compose -f compose.release.yaml ps

# Logs
docker compose -f compose.release.yaml logs --tail=200 core webapp updater

# Restart the control plane
docker compose -f compose.release.yaml restart core webapp updater

# Start a stopped stack again
docker compose -f compose.release.yaml start

# Test DNS
dig @192.168.178.10 example.com A  # replace with your own host IP
```

Configuration and installation state is stored in named Docker volumes. Do not remove volumes with `docker compose down --volumes` unless you intentionally want a clean installation.

!!! warning "Clean reinstall"
    Setup creates additional named DNS volumes outside the control-plane Compose project. A normal stop deletes no data. Remove containers and volumes only intentionally, after a backup, and by following the matching release notes.

## Docker proxy

Core and Updater don't reach Docker directly but through `rootguard-docker-proxy`, the only container with access to the Docker socket. It lets through only the Docker API calls RootGuard actually needs and rejects everything else.

The Docker proxy has **no update channel of its own**: the WebGUI doesn't update it. **Stack & Updates** lists it with its version and signature status, and **Logs & Diagnostics** shows the calls it rejected. On the host, this works too:

```shell
docker logs --tail=50 rootguard-docker-proxy
```

### Updating the Docker proxy by hand

Installations from 1.0.2 to 1.0.4 need this before their first WebGUI update, because their proxy rejects calls the update makes. Otherwise it's optional and brings the proxy to the current release. Run it in the directory with `compose.release.yaml` and `.env`:

```shell
version="$(curl -fsSL https://api.github.com/repos/foxly-it/rootguard/releases/latest \
  | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p')"
pin="$(curl -fsSL "https://raw.githubusercontent.com/foxly-it/rootguard/${version}/.env.release.example" \
  | grep '^ROOTGUARD_DOCKER_PROXY_IMAGE=')"

cp .env .env.backup
{ grep -v '^ROOTGUARD_DOCKER_PROXY_IMAGE=' .env.backup; echo "${pin}"; } > .env
docker compose -f compose.release.yaml pull docker-proxy
docker compose -f compose.release.yaml up -d --no-deps docker-proxy
```

This takes the proxy pin from the current release's `.env.release.example`, keeps your previous `.env` as `.env.backup`, and replaces only the `rootguard-docker-proxy` container; the rest of the stack keeps running. A plain `docker compose pull` isn't enough: `.env` and `compose.release.yaml` still pin the version you installed.

**Installations from 1.0.0 or 1.0.1** don't have the Docker proxy yet: Core and the Updater reach the Docker socket directly there, and the WebGUI update doesn't change that, because it never replaces the Compose file. Stack & Updates points this out. The tested way to the current layout: export a full backup on the [Backups page](webgui.md#backups) and restore it on a fresh installation.

## Common problems

??? question "Port 53 is already in use"
    Preflight detects this automatically - including local resolvers such as systemd-resolved or dnsmasq that aren't visible as Docker containers - and names the cause in the error message. Stop the conflicting service, or choose another DNS port during setup for testing; router operation normally requires port 53.

??? question "The UI loads, but APIs fail"
    Check `docker compose ps` and the Core and Updater logs. Sign in again after a session expires. A 401 means no valid session; a 502 usually points to an internal service.

??? question "I forgot the administrator password"
    Choose "Forgot password?" and use the independent `ROOTGUARD_RECOVERY_TOKEN` from your local `.env` file. The new password must contain at least twelve characters; all existing sessions are then signed out. If no recovery key is configured, reset `ROOTGUARD_ADMIN_PASSWORD` locally and recreate only the WebApp container in a controlled manner.

??? question "DNS only works on the host"
    Use the host's LAN IP on clients, not `localhost`. Check the firewall, TCP/UDP 53, and whether the router enforces its own DNS or DoH.

??? question "The update check finds no new version"
    Core asks GitHub for the newest release without a token. GitHub allows 60 such requests an hour per IP address, shared by every device behind that address. If the lookup fails, Core stays with the last release it found, and the message under Stack & Updates says why, for example `GitHub API rate limit reached until 16:54 UTC`. Check again after that time. The answer holds for ten minutes, so checking more often before then changes nothing.

??? question "An update stops with \"release attestation … refusing to activate\""
    Before it starts a new image, RootGuard checks the image's signed GitHub build provenance through the Attestation Proxy and only starts it if the result is `verified`. `unavailable` means the check didn't get through, usually because of a network hiccup or a slow Sigstore. RootGuard has already retried it once, so try the update again after a minute. `missing` or `failed` mean the image has no valid provenance. Nothing was changed. Don't work around it, report it as an issue.

??? question "An update was rolled back"
    Read the message under Stack & Updates and inspect Helper/Core logs. A rollback is a safety mechanism: previous images remain active until the target image or configuration is corrected.

??? question "A message contains \"is not on the allowlist\" or \"forbidden\""
    The [Docker proxy](#docker-proxy) rejected a Docker call. That happens before anything changes, the running stack stays as it was. Check `docker logs rootguard-docker-proxy` and the release notes: usually the new release needs an [updated proxy](#updating-the-docker-proxy-by-hand), or it's a bug you can report as an issue.
