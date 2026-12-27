#!/bin/sh
# Builds the browser extension and zips extension/dist for a release.
# Usage: scripts/extension-zip.sh [vX.Y.Z]   (the version goes into manifest.json)
set -eu
cd "$(dirname "$0")/../web"
# The popup is a page of the web/ workspace, built into extension/dist.
bun install --frozen-lockfile
cd ../extension
npm ci --no-audit --no-fund
npm run typecheck
npm test
npm run build
if [ -n "${1:-}" ]; then
  v=${1#v}
  sed -i.bak -E "s/\"version\": \"[^\"]*\"/\"version\": \"$v\"/" dist/manifest.json && rm dist/manifest.json.bak
fi
mkdir -p ../build
rm -f ../build/alm-preview-extension.zip ../build/alm-preview-webstore.zip
# For Load unpacked: keeps "key", so the ID is always the same.
(cd dist && zip -qr ../../build/alm-preview-extension.zip .)
# For the Chrome Web Store, which refuses "key" and assigns its own ID.
store=$(mktemp -d)
cp -R dist/. "$store"
node -e 'const f=process.argv[1],fs=require("fs");const m=JSON.parse(fs.readFileSync(f));delete m.key;fs.writeFileSync(f,JSON.stringify(m,null,2)+"\n")' "$store/manifest.json"
(cd "$store" && zip -qr "$OLDPWD/../build/alm-preview-webstore.zip" .)
rm -rf "$store"
echo "build/alm-preview-extension.zip build/alm-preview-webstore.zip"
