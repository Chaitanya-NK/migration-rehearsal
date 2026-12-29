#!/usr/bin/env bash
# Starts a version on the server: up.sh v0.1.0. "make deploy" runs it there.
set -euo pipefail
cd "$(dirname "$0")"
if [ "${2:-}" != with-secrets ]; then
  set -a
  # shellcheck source=deploy/server/prod.env
  source prod.env
  set +a
  exec bin/secrets run -- ./up.sh "${1:?name a version, such as v0.1.0}" with-secrets
fi

export VERSION="$1"
DOCKER_GID="$(getent group docker | cut -d: -f3)"
export DOCKER_GID
compose=(docker compose -f compose.prod.yaml)

if [ -n "${GHCR_TOKEN:-}" ]; then # the images are private
  DOCKER_CONFIG="$(mktemp -d)" # the token goes away with this folder
  export DOCKER_CONFIG
  trap 'rm -rf "$DOCKER_CONFIG"' EXIT
  docker login ghcr.io --username token --password-stdin <<<"$GHCR_TOKEN" >/dev/null 2>&1 || {
    echo "GitHub does not accept GHCR_TOKEN. It may have expired." >&2
    exit 1
  }
fi
"${compose[@]}" pull --quiet

if [ -n "$(docker ps --quiet --filter name=^rehearsal-postgres-1$)" ]; then
  ./backup.sh
fi
if ! "${compose[@]}" up --detach --remove-orphans; then
  "${compose[@]}" logs --tail 15 migrate >&2
  exit 1
fi

echo "Waiting for https://$SITE_ADDRESS. The first time, it needs a minute for its certificate."
for _ in $(seq 60); do
  answer="$(curl --silent --max-time 5 --resolve "$SITE_ADDRESS:443:127.0.0.1" "https://$SITE_ADDRESS/api/v1/system" || true)"
  if grep -q "\"$VERSION\"" <<<"$answer"; then
    if [ -e version ] && [ "$(cat version)" != "$VERSION" ]; then
      mv version previous # for "server.sh back"
    fi
    echo "$VERSION" > version
    echo "$VERSION is live."
    exit 0
  fi
  sleep 3
done
echo "$VERSION does not answer. The version before was $(cat version 2>/dev/null || echo none). The last lines of the log:" >&2
"${compose[@]}" logs --tail 15 migrate api worker console >&2
exit 1
