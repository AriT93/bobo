// Package brand holds bobo's icon: a Bobo doll, the inflatable clown from
// Albert Bandura's 1961 experiments on how children learn aggression. It
// leans and swings back up when knocked over.
package brand

import _ "embed"

// SVG is the icon's source.
//
//go:embed bobo.svg
var SVG []byte

// PNG is the icon rendered at 256x256.
//
//go:embed bobo-256.png
var PNG []byte
