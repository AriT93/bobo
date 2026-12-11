// Package man contains bobo's embedded manual page.
package man

import _ "embed"

// Page is the roff source for bobo(1).
//
//go:embed bobo.1
var Page []byte
