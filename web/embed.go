// Package web holds the TV and controller pages, embedded in the binary.
package web

import "embed"

// Files is the static site: pages, scripts and styles under static/.
//
//go:embed static
var Files embed.FS
