// Package encoding implements the WHATWG Encoding Standard and the HTML
// encoding sniffing algorithm. Text is UTF-8; JavaScript callers convert
// from UTF-16 first. The legacy tables come from golang.org/x/text/encoding,
// corrected where it differs from the standard.
package encoding

import "bytes"

type kind uint8

const (
	kindUTF8 kind = iota
	kindSingleByte
	kindGB18030 // also GBK
	kindBig5
	kindEUCJP
	kindISO2022JP
	kindShiftJIS
	kindEUCKR
	kindReplacement
	kindUTF16BE
	kindUTF16LE
	kindUserDefined
)

// Encoding is one of the standard's encodings. Compare pointers.
type Encoding struct {
	name string
	kind kind
	sb   *singleByte
}

// Name returns the name the standard gives the encoding, such as "UTF-8" or
// "windows-1252". TextDecoder exposes it lowercased.
func (e *Encoding) Name() string   { return e.name }
func (e *Encoding) String() string { return e.name }

// OutputEncoding returns the encoding to use for URLs and forms in a document
// in e: UTF-8 for replacement and UTF-16, otherwise e. A nil e is UTF-8.
func (e *Encoding) OutputEncoding() *Encoding {
	if e == nil || e.kind == kindReplacement || e.utf16() {
		return UTF8
	}
	return e
}

func (e *Encoding) utf16() bool { return e.kind == kindUTF16BE || e.kind == kindUTF16LE }

// The encodings that need their own decoder.
var (
	UTF8        = &Encoding{name: "UTF-8", kind: kindUTF8}
	GBK         = &Encoding{name: "GBK", kind: kindGB18030}
	GB18030     = &Encoding{name: "gb18030", kind: kindGB18030}
	Big5        = &Encoding{name: "Big5", kind: kindBig5}
	EUCJP       = &Encoding{name: "EUC-JP", kind: kindEUCJP}
	ISO2022JP   = &Encoding{name: "ISO-2022-JP", kind: kindISO2022JP}
	ShiftJIS    = &Encoding{name: "Shift_JIS", kind: kindShiftJIS}
	EUCKR       = &Encoding{name: "EUC-KR", kind: kindEUCKR}
	Replacement = &Encoding{name: "replacement", kind: kindReplacement}
	UTF16BE     = &Encoding{name: "UTF-16BE", kind: kindUTF16BE}
	UTF16LE     = &Encoding{name: "UTF-16LE", kind: kindUTF16LE}
	UserDefined = &Encoding{name: "x-user-defined", kind: kindUserDefined}
)

// BOMSniff returns the encoding named by a byte order mark at the start of b
// and the length of the mark, or nil and 0.
func BOMSniff(b []byte) (*Encoding, int) {
	switch {
	case bytes.HasPrefix(b, []byte{0xef, 0xbb, 0xbf}):
		return UTF8, 3
	case bytes.HasPrefix(b, []byte{0xfe, 0xff}):
		return UTF16BE, 2
	case bytes.HasPrefix(b, []byte{0xff, 0xfe}):
		return UTF16LE, 2
	}
	return nil, 0
}

// Decode is the standard's "decode": a byte order mark overrides fallback and
// is removed, and malformed input becomes U+FFFD. It also returns the encoding
// used.
func Decode(data []byte, fallback *Encoding) (string, *Encoding) {
	enc := fallback
	if bom, n := BOMSniff(data); bom != nil {
		enc, data = bom, data[n:]
	}
	d := enc.NewDecoder(DecoderOptions{IgnoreBOM: true})
	out, _ := d.Decode(nil, data, false)
	return string(out), enc
}
