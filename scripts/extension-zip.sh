#!/bin/sh
# Builds the browser extension and zips extension/dist for a release.
# Usage: scripts/extension-zip.sh [vX.Y.Z]   (the version goes into manifest.json)
set -eu
cd "$(dirname "$0")/../extension"
npm ci --no-audit --no-fund
npm run typecheck
npm test
npm run build
if [ -n "${1:-}" ]; then
  v=${1#v}
  sed -i.bak -E "s/\"version\": \"[^\"]*\"/\"version\": \"$v\"/" dist/manifest.json && rm dist/manifest.json.bak
fi
mkdir -p ../build
rm -f ../build/alm-preview-extension.zip
(cd dist && zip -qr ../../build/alm-preview-extension.zip .)
echo "build/alm-preview-extension.zip"
