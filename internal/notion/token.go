package notion

import "encoding/json"

// Token keeps credentials out of formatting and JSON diagnostics.
type Token struct{ value string }

func NewToken(value string) Token          { return Token{value: value} }
func (Token) String() string               { return "[redacted]" }
func (Token) GoString() string             { return "[redacted]" }
func (Token) MarshalJSON() ([]byte, error) { return json.Marshal("[redacted]") }
func (t Token) Reveal() string             { return t.value }
