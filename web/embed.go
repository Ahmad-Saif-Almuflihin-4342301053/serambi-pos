package web

import "embed"

// StaticFS embeds the static frontend assets and prototype UI into the Go binary.
//
//go:embed index.html prototype.html static
var StaticFS embed.FS
