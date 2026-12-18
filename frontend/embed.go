// Package frontend embeds the built React app (dist/app, written by `npm run build`).
package frontend

import (
	"embed"
	"io/fs"
)

// dist/.gitkeep is committed so the embed pattern matches before the first build.
//
//go:embed all:dist
var dist embed.FS

func Files() fs.FS {
	files, err := fs.Sub(dist, "dist/app")
	if err != nil {
		panic(err)
	}
	return files
}
