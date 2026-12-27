# web/dist

The web app's build goes in `web/dist/app` (git-ignored) and is embedded in
the program with `go:embed`. This file keeps `go build` working before the
first build; the server then shows a page saying how to build it:

    cd web && bun install && bun run build

or `make web` from the repository's root.
