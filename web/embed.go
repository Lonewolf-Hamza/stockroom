// Package web holds the browser app, built into the program.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var files embed.FS

// Static is the web app's files, served from the site root.
var Static, _ = fs.Sub(files, "static")
