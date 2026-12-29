// Package web holds the built frontend. It lives here because Go embed
// patterns can't contain "..", so cmd/server can't reach web/dist itself.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var files embed.FS

// Dist returns the built frontend, with index.html at its root. Before the
// frontend is built it contains only .gitkeep.
func Dist() fs.FS {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err) // Only possible if "dist" isn't a valid path.
	}
	return dist
}
