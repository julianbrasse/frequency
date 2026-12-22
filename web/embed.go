package web

import (
	"embed"
	"io/fs"
)

//go:embed index.html styles.css app.js manifest.json
var assets embed.FS

// FS returns the embedded static web application files.
func FS() fs.FS {
	return assets
}
