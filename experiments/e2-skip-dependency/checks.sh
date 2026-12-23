#!/usr/bin/env bash
# Follow-up checks for run.sh: volumes of a skipped service, start order under
# --no-deps, and Compose's own messages for --scale 0.
set -uo pipefail
cd "$(dirname "$0")"
c() { docker compose -p pvexp-consumer -f compose.yml "$@"; }
vol() { docker volume ls -q | grep -c '^pvexp-consumer_kcdata$'; }
order() { # seconds from db start to api start
  local db api; db=$(docker inspect -f '{{.State.StartedAt}}' pvexp-consumer-db-1); api=$(docker inspect -f '{{.State.StartedAt}}' pvexp-consumer-api-1)
  python3 -c "from datetime import datetime as d;f=lambda s:d.fromisoformat(s[:26]);print(f'api started {(f(\"$api\")-f(\"$db\")).total_seconds():.1f}s after db (db healthy after ~3s)')"
}
docker network inspect pvexp-shared >/dev/null 2>&1 || docker network create pvexp-shared >/dev/null
for case in "--scale keycloak=0" "--no-deps db api worker"; do
  c down -v --remove-orphans >/dev/null 2>&1
  echo "=== up -d --wait $case   (volume before: $(vol))"
  c up -d --wait $case 2>&1 | grep -vE 'Creat|Start|Wait|Healthy|Running' | sed 's/^/  | /'
  echo "  kcdata volume after: $(vol)"; echo "  $(order)"
done
c down -v --remove-orphans >/dev/null 2>&1
docker network rm pvexp-shared >/dev/null 2>&1
