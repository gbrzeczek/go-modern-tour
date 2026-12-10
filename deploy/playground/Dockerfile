# syntax=docker/dockerfile:1
#
# Self-hosted Go Playground behind /api/compile. Three images from one file,
# built from a pinned golang/playground commit (BSD-3, see its LICENSE):
#
#   --target frontend  ghcr.io/<owner>/go-modern-tour-play
#       POST /compile: `go build`s the user's program with the faketime
#       standard library, then sends the binary to the sandbox. No network:
#       golang.org/x/tour comes from a local file:// module proxy.
#   --target sandbox   ghcr.io/<owner>/go-modern-tour-sandbox
#       POST /run: runs each binary in a fresh gVisor (runsc) container with
#       no network, 100 MB of memory, 1 CPU and a 5 s limit. Talks to the
#       host's Docker daemon (socket mounted in; see deploy/docker-compose.yml).
#   --target gvisor    ghcr.io/<owner>/go-modern-tour-gvisor
#       The environment user programs run in, under gVisor.
#
# Upstream builds Go from source because its deploys run before release
# binaries are published; the faketime runtime is a stock build tag, so the
# official golang image is enough here. Runbook: docs/DEPLOY.md.

# The Go that compiles user programs. Keep it equal to the toolchain in
# analysis/go.mod: the editor's type data comes from it, so Run reports the
# same errors as the editor (CI checks this).
ARG GO_VERSION=1.24.7
# The Go that builds the playground servers (its go.mod needs Go 1.26+).
ARG BUILD_GO_VERSION=1.27
ARG DEBIAN_RELEASE=trixie
ARG PLAYGROUND_COMMIT=8815237c56376c316e8e2a670674b5b2321e4c5c
# Modules user programs may import: the Tour's helper packages only, the
# same set the editor knows about (analysis/internal/gendata).
ARG TOUR_VERSION=v0.1.0
ARG DOCKER_CLI_VERSION=29

FROM docker:${DOCKER_CLI_VERSION}-cli AS docker-cli

# --- Playground servers (frontend + sandbox), patched (sandbox-hardening.patch) ---
FROM golang:${BUILD_GO_VERSION}-${DEBIAN_RELEASE} AS servers
ARG PLAYGROUND_COMMIT
WORKDIR /src
RUN git init -q . \
 && git fetch -q --depth 1 https://github.com/golang/playground "${PLAYGROUND_COMMIT}" \
 && git checkout -q FETCH_HEAD
COPY sandbox-hardening.patch /tmp/
RUN git apply /tmp/sandbox-hardening.patch \
 && go mod download \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/playground . \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/play-sandbox ./sandbox

# --- Offline module proxy with golang.org/x/tour and its checksum-db proof ---
FROM golang:${GO_VERSION}-${DEBIAN_RELEASE} AS modproxy
ARG TOUR_VERSION
RUN GOPATH=/tmp/gopath GOMODCACHE=/tmp/modcache GOFLAGS=-modcacherw \
      go mod download "golang.org/x/tour@${TOUR_VERSION}" \
 && mkdir -p /goproxy \
 && cp -r /tmp/modcache/cache/download/. /goproxy/ \
 && find /goproxy -name '*.lock' -delete \
 # Serve sum.golang.org through the proxy too, so `go build -mod=mod`
 # verifies go.sum without network: the signed tree head plus the tiles and
 # lookups that go mod download fetched and checked above.
 && cp /tmp/gopath/pkg/sumdb/sum.golang.org/latest /goproxy/sumdb/sum.golang.org/latest \
 && touch /goproxy/sumdb/sum.golang.org/supported

FROM golang:${GO_VERSION}-${DEBIAN_RELEASE} AS gotoolchain

# --- frontend: /compile ---
FROM debian:${DEBIAN_RELEASE}-slim AS frontend
ARG GO_VERSION
# The paths are fixed in the playground's source.
COPY --from=gotoolchain /usr/local/go /usr/local/go-faketime
ENV CGO_ENABLED=0 \
    GOROOT=/usr/local/go-faketime \
    PATH=/usr/local/go-faketime/bin:/usr/sbin:/usr/bin:/sbin:/bin \
    GO_VERSION=go${GO_VERSION} \
    PLAY_GOPROXY=file:///goproxy \
    PORT=8080
RUN groupadd --system --gid 10002 play \
 && useradd --system --uid 10002 --gid play --no-create-home --home-dir /nonexistent --shell /usr/sbin/nologin play \
 # Warm the cache with the faketime std. Each build hard-links it into a temp
 # dir (cp -al), which fs.protected_hardlinks allows only to the owner.
 && cd /usr/local/go-faketime \
 && GOCACHE=/gocache ./bin/go install -tags=faketime std \
 && chown -R play:play /gocache
COPY --from=modproxy /goproxy /goproxy
COPY --from=servers /out/playground /app/playground
COPY --from=servers /src/edit.html /app/edit.html
COPY --from=servers /src/static /app/static
COPY --from=servers /src/examples /app/examples
COPY --from=servers /src/LICENSE /app/LICENSE
WORKDIR /app
USER play
EXPOSE 8080
ENTRYPOINT ["/app/playground"]

# --- sandbox: /run, starts gVisor containers through the host's Docker ---
FROM debian:${DEBIAN_RELEASE}-slim AS sandbox
COPY --from=docker-cli /usr/local/bin/docker /usr/local/bin/docker
COPY --from=servers /out/play-sandbox /usr/local/bin/play-sandbox
COPY --from=servers /src/LICENSE /usr/share/doc/play-sandbox/LICENSE
# The Docker CLI writes its config under $HOME; the root filesystem is read-only.
ENV HOME=/tmp
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/play-sandbox", "--listen=:8080"]

# --- gvisor: where user programs run (as UID 1000, under runsc) ---
FROM busybox:glibc AS gvisor
RUN adduser -D -u 1000 sandbox
COPY --from=servers /out/play-sandbox /usr/local/bin/play-sandbox
COPY --from=servers /usr/share/zoneinfo /usr/share/zoneinfo
ENTRYPOINT ["/usr/local/bin/play-sandbox"]
