# Deploying go-modern-tour

Runbook for the production site at **https://gotour.gbrzeczek.dev**, on the
same self-hosted server and Cloudflare Tunnel as splittr, deployed the same
way: a version tag runs GitHub Actions, which pushes images to ghcr.io and
restarts the compose project over Tailscale SSH.

## Architecture

```text
visitor ─HTTPS─▶ Cloudflare ─tunnel─▶ cloudflared (existing container)
                                          │ external `web` network
                                          ▼
                        web  (Caddy: web/dist, precompressed br/gzip, :8080)
                                          │ POST /api/compile → /compile
                                          │ internal network `play` (no internet)
                                          ▼
                        play (golang/playground frontend: go build, go vet)
                                          │ POST binary → /run
                                          │ internal network `sandbox` (no internet)
                                          ▼
                        sandbox (golang/playground sandbox) ──/var/run/docker.sock──▶ host Docker
                                                                                        │
                                          one gVisor (runsc) container per program ◀──┘
                                          (no network, 100 MB, 1 CPU, 5 s, UID 1000)

GitHub Actions (v* tag) ── CI ── build + push 4 images ── Tailscale SSH ──▶ homelab-deploy
```

| Image (ghcr.io/gbrzeczek/…) | Built from | What |
|---|---|---|
| `go-modern-tour` | `deploy/web/Dockerfile` | `make build` output served by Caddy (`deploy/web/Caddyfile`) |
| `go-modern-tour-play` | `deploy/playground/Dockerfile`, target `frontend` | Compiles user programs with go1.24.7 (faketime std) |
| `go-modern-tour-sandbox` | same, target `sandbox` | Runs binaries in gVisor through the host's Docker |
| `go-modern-tour-gvisor` | same, target `gvisor` | The environment programs run in (started by `sandbox`, not compose) |

The playground images are built from a pinned
[golang/playground](https://github.com/golang/playground) commit (BSD-3),
with a small patch (`deploy/playground/sandbox-hardening.patch`). Upstream
builds Go from source because its deploys run before Go release binaries are
published; the faketime runtime is a stock build tag, so the official
`golang:1.24.7` image is used instead.

### Why it is safe enough to share a host with splittr

User code is untrusted. The layers, from the outside in:

1. **Edge:** only `web` is reachable (from cloudflared); no host ports. Caddy
   passes only `POST /api/compile` with a body ≤ 256 KB, strips cookies,
   auth and forwarding headers. A Cloudflare rate-limiting rule caps
   requests per client (setup below).
2. **Compile (`play`):** `go build` never runs user code (cgo off, no
   `go:generate`). No internet: `golang.org/x/tour` comes from a `file://`
   module proxy baked into the image, together with the sum.golang.org
   proof for it, so go.sum verification works offline; any other module
   fails with "cannot find module". Non-root, all capabilities dropped,
   `no-new-privileges`, 1 GB / 2 CPUs / 512 PIDs, 10 s build timeout
   (upstream).
3. **Run (gVisor):** each program runs in a fresh `runsc` container:
   gVisor's user-space kernel, `--network=none`, 100 MB memory, 5 s
   timeout, 100 MB output cap (upstream), plus 1 CPU, UID 1000, read-only
   root, all capabilities dropped and `no-new-privileges` (our patch).
4. **The orchestrator (`sandbox`)** is the sensitive part: it holds the host's
   Docker socket, which is root-equivalent. It never runs what it receives
   itself, accepts requests only from `play` (on an internal network
   `web` is not on), and runs with all capabilities dropped, a read-only
   root and no internet. Our patch also stops it pulling images (the deploy
   does that with credentials the container never sees). Reaching the
   socket from user code needs a gVisor escape, or a compromise of `play`
   and then of the orchestrator's small HTTP API.

Upstream runs the orchestrator alone on throwaway VMs; moving `sandbox` to a
separate machine or VM over Tailscale is the next step if that blast radius
ever matters more (splittr's data lives on this host).

Tested end to end with gVisor in Docker: Tour programs, `x/tour/pic`
images, fake time, vet output, exercise checks (extra files), and hostile
programs (network access → "network is unreachable", writes outside
`/tmpfs` → permission denied, infinite loop → "timeout running program"
after 5 s, memory and thread bombs → killed, service healthy afterwards).

### Caching and compression

`web/dist` is compressed at build time (`deploy/web/precompress.mjs`: brotli
quality 11 and gzip -9; the site is 10.2 MB raw, 2.8 MB gzip, 2.1 MB brotli)
and Caddy serves the `.br`/`.gz` files directly:

| Path | Cache-Control |
|---|---|
| `/assets/*` (content-hashed, incl. the 8.6 MB WASM, served as `application/wasm`) | `public, max-age=31536000, immutable` |
| `/`, `/index.html`, `/sw.js`, `/tour/*` | `no-cache` (revalidated by ETag on every visit, so a deploy reaches users) |
| `/api/compile` | `no-store` |

Caddy 2.10.2 answers `206 Partial Content` for precompressed files, which
breaks some clients; 2.11 fixed it, so the image pins 2.11.9.

---

## One-time setup

### 1. Server (`/opt/apps/go-modern-tour`)

The server already has what every app needs (Docker with Compose v2,
Tailscale, the `deploy` user in the `docker` group, the `web` network shared
with cloudflared); the deploy creates `/opt/apps/go-modern-tour` itself. In
addition:

1. **gVisor.** Install `runsc` from gVisor's apt repository and register it
   with Docker (current steps: https://gvisor.dev/docs/user_guide/install/):

   ```bash
   curl -fsSL https://gvisor.dev/archive.key | sudo gpg --dearmor -o /usr/share/keyrings/gvisor-archive-keyring.gpg
   echo "deb [arch=$(dpkg --print-architecture) signed-by=/usr/share/keyrings/gvisor-archive-keyring.gpg] https://storage.googleapis.com/gvisor/releases release main" \
     | sudo tee /etc/apt/sources.list.d/gvisor.list
   sudo apt-get update && sudo apt-get install -y runsc
   sudo runsc install            # adds "runsc" to /etc/docker/daemon.json
   sudo systemctl reload docker  # reload, not restart: running containers stay up
   # Check as `deploy`: that is the daemon the deploy uses.
   sudo -u deploy docker info --format '{{json .Runtimes}}'   # must list "runsc"
   sudo -u deploy docker ps --format '{{.Names}}'             # splittr and cloudflared are here
   sudo -u deploy docker run --rm --runtime=runsc --network=none busybox uname -a   # a 4.x "gvisor" kernel
   ```

   `runsc` then updates with the system's packages. `deploy/hooks/pre-up`
   refuses to deploy if Docker doesn't list the runtime.

   **Which daemon:** everything here uses the system (rootful) daemon at
   `/var/run/docker.sock`: `runsc install` configures it, `deploy` reaches
   it through the `docker` group, and the `sandbox` service mounts its
   socket. On this server a plain `docker` in an admin's own shell talks to
   a different daemon (rootless or another context), so "unknown or invalid
   runtime name: runsc" there says nothing about the system daemon; check
   with `sudo docker` or as `deploy`, as above.

### 2. Cloudflare

- **Tunnel:** in Zero Trust → Networks → Tunnels → (splittr's tunnel) →
  Public hostnames, add `gotour.gbrzeczek.dev` → `HTTP` →
  `go-modern-tour:8080`. (The compose project gives the `web` service that
  alias on the `web` network.)
- **Rate limiting:** Security → WAF → Rate limiting rules: when the URI path
  equals `/api/compile`, block an IP that sends more than 10 requests in
  10 seconds (the Free plan fixes the period and the block at 10 s; on a
  paid plan, 30 per minute is a good limit). Normal use is a few runs per
  minute; each takes about 1.5 s to compile and run.
- **Caching:** leave the defaults. Cloudflare follows the headers above; it
  must not cache `/api/compile` (it won't: POST, `no-store`).

### 3. GitHub

No deploy secrets: the shared workflows in
[gbrzeczek/homelab-actions](https://github.com/gbrzeczek/homelab-actions)
join the tailnet through Tailscale workload identity federation and log in
through Tailscale SSH.

**Settings → Environments → `production`:** deployment tags restricted to
`v*`. Its variables become the app's `.env` on the server; set
`SANDBOX_WORKERS` there to change the default of 2.

**Packages:** the first release creates the four `ghcr.io/gbrzeczek/go-modern-tour*`
packages, linked to this repository, so its `GITHUB_TOKEN` can push and pull
them. They may be private; that is fine, since the deploy logs in.

---

## Releasing

```bash
git checkout main && git pull
git tag v1.0.0 && git push origin v1.0.0
```

`.github/workflows/release.yml` then:

1. **verify:** the tag must be `vMAJOR.MINOR.PATCH` (no prefixes, suffixes
   or leading zeros) and point at a commit on `main`;
2. **ci:** runs the whole CI workflow on that commit (`make test`, content
   check, completion oracle, `make build` with its size budgets,
   `make deploy-check`, and the image builds);
3. **image:** builds and pushes the four images tagged with the commit
   (shared `build.yml`);
4. **deploy:** the shared `deploy.yml` ships `deploy/` to
   `/opt/apps/go-modern-tour/current/` (the release before stays in
   `previous/`), then on the server:
   - `deploy/hooks/pre-up` checks that Docker has gVisor and pulls the
     gVisor image (which compose doesn't know);
   - `docker compose up -d --wait`;
   - `deploy/hooks/check` smoke-tests that the page is served and that a
     program compiles and runs in gVisor.

   If either step after the pull fails, the deploy rolls back to `previous/`
   and the job fails with the logs.

To redeploy an existing release: Actions → Release → Run workflow, with the
tag selected under "Use workflow from".

### Rollback

Redeploy the older tag as above. By hand on the server, swapping to the
release before:

```bash
cd /opt/apps/go-modern-tour && mv current x && mv previous current && mv x previous
docker compose -p go-modern-tour --project-directory current -f current/docker-compose.yml up -d --wait
```

### Checks after the first deploy

1. `docker compose -p go-modern-tour ps`: `web` is `(healthy)`, `play` and `sandbox` are up.
2. https://gotour.gbrzeczek.dev loads; DevTools shows `content-encoding: br`
   on the WASM.
3. Run a lesson; run an exercise's Check (the stub must fail it).
4. Reload with the network off: lessons and the editor still work; Run says
   it needs the network.

---

## Maintenance

- **Go version:** the images compile with the toolchain in `analysis/go.mod`
  (go1.24.7), so Run reports exactly what the editor's type data expects.
  When the toolchain moves, change `GO_VERSION` in both Dockerfiles;
  `make deploy-check` (in CI) fails until they match. The same goes for
  `TOUR_VERSION` and `golang.org/x/tour`.
- **golang/playground:** bump `PLAYGROUND_COMMIT` in
  `deploy/playground/Dockerfile` deliberately (read the diff); the build fails
  if `sandbox-hardening.patch` no longer applies.
- **Concurrency:** `SANDBOX_WORKERS`, a variable in the `production`
  environment (default 2), sets how many programs run at once; each is capped at 1 CPU and 100 MB.
- **Traffic:** `web` sends a trace per request (not for `/assets/`) to `otel-collector`, seen at
  `monitor.gbrzeczek.dev`. It holds the path, the visitor's address and the browser, never a program.
- **Logs:** `docker compose -p go-modern-tour logs -f play sandbox`. Running programs show up
  as `play_run_*` containers in `docker ps`.
