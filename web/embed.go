// Package web holds the built web page (dist/, from `make web`) for `factory web`.
// dist/.gitkeep is committed so `go build` works without Node; the server then shows a hint.
package web

import "embed"

//go:embed all:dist
var Dist embed.FS
