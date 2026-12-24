#!/usr/bin/env bash
# Start the shared Keycloak and two consumer previews (a, b), and link them.
set -euo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
docker network inspect pvexp-shared >/dev/null 2>&1 || docker network create pvexp-shared
docker compose -f "$here/sso/compose.yml" up -d --wait
alm proxy -q --source=docker pvexp-sso-keycloak-1:8080 sso.localhost
for s in a b; do
  peer=$([ $s = a ] && echo b || echo a)
  SLUG=$s CORS_ORIGINS="https://$peer.demo.localhost" PEER_API="https://$peer.demo.localhost/api/whoami" \
    docker compose -p pvexp-app-$s -f "$here/app/compose.yml" up -d --wait
  alm proxy -q --source=docker pvexp-app-$s-web-1:8080 $s.demo.localhost
done
alm proxy ls | grep -E 'sso.localhost|demo.localhost'
