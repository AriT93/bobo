// Package man contains bobo's embedded manual page.
package man

import _ "embed"

// Page is the roff source for bobo(1).
//
//go:embed bobo.1
var Page []byte

// Info is the generated GNU Info manual.
//
//go:embed bobo.info
var Info []byte

// PlainInfo is the generated plain text Info manual.
//
//go:embed bobo.txt
var PlainInfo []byte
