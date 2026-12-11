// Package webui embeds the static web build. The build step copies web/build into
// internal/webui/dist (see docs/build.md); an empty dist (only .keep) still compiles.
package webui

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the web build root.
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err)
	}
	return sub
}

// Present reports whether a web build is embedded.
func Present() bool {
	_, err := fs.Stat(FS(), "index.html")
	return err == nil
}
