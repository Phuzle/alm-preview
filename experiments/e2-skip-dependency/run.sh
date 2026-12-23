#!/usr/bin/env bash
# Runs every way of skipping the consumer's own keycloak and prints, for each:
# the exit code, which services run, and what the api reached.
set -uo pipefail
cd "$(dirname "$0")"
docker network inspect pvexp-shared >/dev/null 2>&1 || docker network create pvexp-shared >/dev/null
docker compose -f shared-fake.yml up -d --wait >/dev/null 2>&1

c() { docker compose -p pvexp-consumer -f compose.yml "$@"; }
case_() {
  local name=$1; shift
  c down -v --remove-orphans >/dev/null 2>&1
  echo "=== $name"
  echo "\$ docker compose $*"
  out=$(timeout 90 docker compose -p pvexp-consumer -f compose.yml "$@" 2>&1); rc=$?
  echo "exit: $rc"
  grep -iE 'error|warn|depend|profile|undefined|required|not found' <<<"$out" | sed 's/^/  | /' | head -5
  sleep 6   # let the api try its fetches
  echo "running: $(c ps --format '{{.Service}}({{.Status}})' 2>/dev/null | tr '\n' ' ')"
  echo "api log: $(c logs --no-log-prefix api 2>/dev/null | tr '\n' ' ' | cut -c1-160)"
  echo "keycloak log: $(c logs --no-log-prefix keycloak 2>/dev/null | head -1)"
  echo "kc volume created: $(docker volume ls -q | grep -c '^pvexp-consumer_kcdata$')"
}

case_ "0 baseline"                 up -d --wait
case_ "A1 stub override"           -f override-stub.yml up -d --wait
case_ "A2 forwarder override"      -f override-forwarder.yml up -d --wait
case_ "B1 profile override"        -f override-profile.yml up -d --wait
case_ "B2 profile + drop dep"      -f override-profile.yml -f override-nodep.yml up -d --wait
case_ "C1 service list"            up -d --wait db api worker
case_ "C2 service list --no-deps"  up -d --wait --no-deps db api worker
case_ "D  --scale keycloak=0"      up -d --wait --scale keycloak=0
case_ "E1 drop dep + scale 0"      -f override-nodep.yml up -d --wait --scale keycloak=0
case_ "E2 drop dep + service list" -f override-nodep.yml up -d --wait db api worker

c down -v --remove-orphans >/dev/null 2>&1
docker compose -f shared-fake.yml down >/dev/null 2>&1
