#!/bin/sh
# Builds the dashboard into web/dist/app, which the program embeds
# (web/embed.go). Checks it first: types, lint, formatting, tests.
# Usage: scripts/web-build.sh [--quick]   (--quick only builds)
set -eu
cd "$(dirname "$0")/../web"
bun install --frozen-lockfile
if [ "${1:-}" != "--quick" ]; then
  bun run typecheck
  bun run lint
  bun run format:check
  bun test src
fi
bun run build
echo "web/dist/app"
