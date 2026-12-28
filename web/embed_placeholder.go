//go:build !webdist

package web

import (
	"embed"
	"io/fs"
)

//go:embed placeholder
var placeholder embed.FS

var files, _ = fs.Sub(placeholder, "placeholder")

const kind = "placeholder"
