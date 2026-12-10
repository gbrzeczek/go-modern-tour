#!/usr/bin/env bash
# Deploys (or rolls back to) one release on the server. Run from the deploy
# directory (/srv/go-modern-tour) next to docker-compose.yml:
#
#   ./up.sh 1.2.3     # pull and start that release, then smoke-test it
#   ./up.sh           # restart the release recorded in .env
#
# The release workflow runs it after `docker login ghcr.io`; by hand, log in
# first if the images are private. Set SKIP_PULL=1 to use images already on
# the host (e.g. rolling back without registry access). Runbook: docs/DEPLOY.md.
set -euo pipefail
cd "$(dirname "$0")"

owner=gbrzeczek
version=${1:-}
if [ -z "$version" ] && [ -f .env ]; then
  version=$(sed -n 's/^IMAGE_TAG=//p' .env | tail -n 1)
fi
if ! [[ $version =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "usage: $0 <version, e.g. 1.2.3>" >&2
  exit 2
fi

# gVisor must be registered with this Docker daemon (one-time setup).
if ! docker info --format '{{json .Runtimes}}' | grep -q '"runsc"'; then
  echo "error: Docker has no runsc runtime; install gVisor first (docs/DEPLOY.md)" >&2
  exit 1
fi

# Record the release (compose reads .env); keep any other settings there.
touch .env
chmod 600 .env
grep -v '^IMAGE_TAG=' .env > .env.tmp || true
echo "IMAGE_TAG=$version" >> .env.tmp
mv .env.tmp .env

gvisor_image="ghcr.io/$owner/go-modern-tour-gvisor:$version"
if [ "${SKIP_PULL:-}" != 1 ]; then
  docker compose pull --quiet
  # Started by the sandbox through the host's Docker, so compose does not
  # know about it; the sandbox only checks that it is present.
  docker pull --quiet "$gvisor_image" >/dev/null
fi
docker image inspect "$gvisor_image" >/dev/null

docker compose up -d --remove-orphans --wait --wait-timeout 120

# Smoke test: the app is served, and a program compiles and runs in gVisor.
docker compose exec -T web wget -q -O /dev/null http://127.0.0.1:8080/
ok=
for _ in $(seq 1 30); do
  out=$(docker compose exec -T web wget -q -O - \
    --post-data='version=2&body=package+main%0Aimport+%22fmt%22%0Afunc+main()+%7Bfmt.Println(%22smoke-ok%22)%7D' \
    http://127.0.0.1:8080/api/compile 2>/dev/null || true)
  if [[ $out == *smoke-ok* ]]; then ok=1; break; fi
  sleep 2
done
if [ -z "$ok" ]; then
  echo "error: /api/compile smoke test failed: ${out:-no response}" >&2
  docker compose logs --tail 50 play sandbox >&2
  exit 1
fi

docker image prune -f >/dev/null
echo "go-modern-tour $version is up"
