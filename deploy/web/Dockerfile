# syntax=docker/dockerfile:1
#
# ghcr.io/<owner>/go-modern-tour: the static app (web/dist) served by Caddy,
# precompressed (brotli + gzip), which also forwards POST /api/compile to the
# self-hosted playground (deploy/playground). Build from the repository root:
#   docker build -f deploy/web/Dockerfile .
# Runbook: docs/DEPLOY.md.

# Keep GO_VERSION equal to the toolchain in analysis/go.mod (CI checks this).
ARG GO_VERSION=1.24.7
ARG NODE_VERSION=22
ARG DEBIAN_RELEASE=trixie
ARG CADDY_VERSION=2.11.9

FROM golang:${GO_VERSION}-${DEBIAN_RELEASE} AS gotoolchain

# --- make setup && make build (fails over the size budgets) ---
FROM node:${NODE_VERSION}-${DEBIAN_RELEASE} AS build
COPY --from=gotoolchain /usr/local/go /usr/local/go
ENV PATH=/usr/local/go/bin:$PATH GOTOOLCHAIN=local
WORKDIR /src
COPY web/package.json web/package-lock.json web/
RUN cd web && npm ci --no-audit --no-fund
COPY analysis/go.mod analysis/go.sum analysis/
RUN cd analysis && go mod download
COPY . .
RUN make build \
 && rm -rf web/dist/.vite \
 # Precompress once here so Caddy serves .br/.gz as is (brotli quality 11
 # is too slow to do per request; the core WASM is 8.6 MB raw).
 && node deploy/web/precompress.mjs web/dist

# --- runtime ---
FROM caddy:${CADDY_VERSION}-alpine
# The official binary carries cap_net_bind_service (for port 80). We listen
# on 8080 and run with all capabilities dropped and no-new-privileges, under
# which exec of a binary with file capabilities fails.
RUN setcap -r /usr/bin/caddy
COPY deploy/web/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /src/web/dist /srv
RUN caddy validate --config /etc/caddy/Caddyfile --adapter caddyfile
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
  CMD ["wget", "-q", "-O", "/dev/null", "http://127.0.0.1:8080/"]
