// Package web holds the UI server's web app files.
//
// A normal build embeds placeholder/, a small page that says the web app
// is not built yet and lists the API. Building with the tag webdist
// embeds dist/ instead (the built app, phase 6); build.sh and build.ps1
// add the tag when dist/index.html exists, so a missing dist never breaks
// the Go build.
package web

import "io/fs"

// FS is the web app's files, rooted at its index.html.
func FS() fs.FS { return files }

// Kind is "embedded" when the built app is embedded, else "placeholder".
func Kind() string { return kind }
