// Package web bundles the dashboard's front-end files into the Go binary.
//
// The //go:embed line below makes the compiler copy everything inside the
// "static" folder into the executable, so the finished program is a single
// file with nothing to install next to it.
package web

import (
	"embed"
	"io/fs"
)

//go:embed static
var files embed.FS

// Static returns the embedded files with the "static/" prefix removed, so
// "static/index.html" is served as "/index.html".
func Static() (fs.FS, error) {
	return fs.Sub(files, "static")
}
