// Package gnotus holds the files that are built into the gnotus binary.
package gnotus

import "embed"

// Static has the stylesheets and scripts, in app/static.
//
//go:embed app/static
var Static embed.FS

// Icon is the default site icon.
//
//go:embed icon.svg
var Icon []byte
