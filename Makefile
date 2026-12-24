.PHONY: build test integration link extension

build:
	go build -o alm-preview .

test:
	go test ./...

# Brings up a tiny compose project in Docker and links it with alm's proxy.
integration: build
	ALM_PREVIEW_INTEGRATION=1 go test -count=1 -v -run Integration ./...

# Install this folder as the plugin, so edits count after `make build`.
link: build
	alm plugins install ./ --link

# The browser extension: load extension/dist as an unpacked extension.
extension:
	cd extension && npm install --no-audit --no-fund && npm run typecheck && npm test && npm run build
