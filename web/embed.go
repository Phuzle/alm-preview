// Package web holds the dashboard's build (web/dist/app), embedded in the
// program. Without a build the embed holds only dist/README.md, and App
// returns an empty folder: the server then explains how to build it.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// App is the built app: index.html, assets/ and the rest of
// Vite's output. It is empty when the app wasn't built.
func App() fs.FS {
	sub, err := fs.Sub(dist, "dist/app")
	if err != nil {
		panic(err) // fs.Sub fails only on a bad pattern
	}
	return sub
}

// Built says whether the app is in the embed.
func Built() bool {
	_, err := fs.Stat(App(), "index.html")
	return err == nil
}
