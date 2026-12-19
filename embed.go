// Package gnotus holds the files that are built into the gnotus binary.
package gnotus

import "embed"

// Static has the stylesheets and scripts, in the static directory.
//
//go:embed static
var Static embed.FS

// Icon is the default site icon.
//
//go:embed icon.svg
var Icon []byte
