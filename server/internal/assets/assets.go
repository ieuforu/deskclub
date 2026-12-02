package assets

import "embed"

// Dist holds the compiled frontend assets embedded into the binary.
//
//go:embed all:dist
var Dist embed.FS
