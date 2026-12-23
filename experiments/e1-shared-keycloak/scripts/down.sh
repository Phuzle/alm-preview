#!/usr/bin/env bash
# Remove everything up.sh created: containers, the shared network, proxy links.
set -uo pipefail
here=$(cd "$(dirname "$0")/.." && pwd)
for s in a b; do SLUG=$s docker compose -p pvexp-app-$s -f "$here/app/compose.yml" down -v; done
docker compose -f "$here/sso/compose.yml" down -v
docker network rm pvexp-shared 2>/dev/null
alm proxy rm sso.localhost a.demo.localhost b.demo.localhost
