#!/bin/sh
# Writes a release's version into plugin.json (GoReleaser's before hook).
set -eu
cd "$(dirname "$0")/.."
sed -i.bak -E "s/\"version\": \"[^\"]*\"/\"version\": \"$1\"/" plugin.json
rm plugin.json.bak
