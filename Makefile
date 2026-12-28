.PHONY: build test integration link extension web

# Embeds the dashboard when bun is installed (see `make web`).
build:
	@if command -v bun >/dev/null; then sh scripts/web-build.sh --quick; else echo "bun not found: building without the dashboard"; fi
	go build -o alm-preview .

# The dashboard at https://preview.localhost: checks and builds web/dist/app.
web:
	sh scripts/web-build.sh

test:
	go test ./...

# Brings up a tiny compose project in Docker and links it with alm's proxy.
integration: build
	ALM_PREVIEW_INTEGRATION=1 go test -count=1 -timeout 30m -v -run Integration ./...

# Install this folder as the plugin, so edits count after `make build`.
link: build
	alm plugins install ./ --link

# The browser extension: load extension/dist as an unpacked extension.
# Its popup is built from web/ with bun.
extension:
	cd web && bun install --frozen-lockfile
	cd extension && npm install --no-audit --no-fund && npm run typecheck && npm test && npm run build
