//go:build webdist

package web

import (
	"embed"
	"io/fs"
)

// dist/ is the built web app (phase 6). Build with -tags webdist only
// when dist/index.html exists.
//
//go:embed all:dist
var dist embed.FS

var files, _ = fs.Sub(dist, "dist")

const kind = "embedded"
