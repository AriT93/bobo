package encoding

import (
	"strconv"
	"unicode/utf8"
)

// ErrorMode is what an encoder does with a code point its encoding lacks.
type ErrorMode uint8

const (
	// EncodeFatal stops with an *UnmappableError.
	EncodeFatal ErrorMode = iota
	// EncodeHTML writes a decimal character reference, as form submission
	// does.
	EncodeHTML
)

// UnmappableError is a code point that an encoding cannot represent.
type UnmappableError struct{ Rune rune }

func (e *UnmappableError) Error() string {
	return "encoding: cannot encode U+" + strconv.FormatInt(int64(e.Rune), 16)
}

// Encoder encodes UTF-8 text. Invalid UTF-8 in the input is read as U+FFFD.
// It is not safe for concurrent use.
type Encoder struct {
	enc     *Encoding
	mode    ErrorMode
	iso     isoMode // ISO-2022-JP
	partial []byte  // a UTF-8 sequence cut off by the end of a chunk
}

// NewEncoder returns an encoder for the output encoding of e, so that
// replacement and UTF-16 encode as UTF-8.
func (e *Encoding) NewEncoder(mode ErrorMode) *Encoder {
	return &Encoder{enc: e.OutputEncoding(), mode: mode}
}

// Encoding returns the encoding being written.
func (e *Encoder) Encoding() *Encoding { return e.enc }

// Reset discards the stream in progress.
func (e *Encoder) Reset() { e.iso, e.partial = isoASCII, e.partial[:0] }

// Encode appends s in the encoder's encoding to dst. With stream set, more
// input follows; otherwise s ends the stream and the encoder is ready for a
// new one. A fatal encoder stops at the first code point it cannot encode,
// returns what it wrote before it, and resets.
func (e *Encoder) Encode(dst []byte, s string, stream bool) ([]byte, error) {
	if len(e.partial) > 0 {
		s = string(e.partial) + s
		e.partial = e.partial[:0]
	}
	for len(s) > 0 {
		if stream && !utf8.FullRuneInString(s) {
			e.partial = append(e.partial, s...)
			break
		}
		r, n := utf8.DecodeRuneInString(s)
		s = s[n:]
		var err error
		if dst, err = e.EncodeRune(dst, r); err != nil {
			if e.mode == EncodeFatal {
				e.Reset()
				return dst, err
			}
			dst = append(dst, "&#"...)
			dst = strconv.AppendInt(dst, int64(err.(*UnmappableError).Rune), 10)
			dst = append(dst, ';')
		}
	}
	if !stream {
		dst = e.Finish(dst)
	}
	return dst, nil
}

// Finish appends what ends the stream and resets the encoder. Only ISO-2022-JP
// writes anything.
func (e *Encoder) Finish(dst []byte) []byte {
	if e.iso != isoASCII {
		dst = append(dst, "\x1b(B"...)
	}
	e.Reset()
	return dst
}

// EncodeRune appends one code point, whatever the error mode. For a code point
// that cannot be encoded it returns an *UnmappableError, and the encoder stays
// usable: this is the standard's "encode or fail". The error names U+FFFD for
// the controls that ISO-2022-JP refuses, and dst may have grown by an escape
// sequence.
func (e *Encoder) EncodeRune(dst []byte, r rune) ([]byte, error) {
	if !utf8.ValidRune(r) {
		r = utf8.RuneError
	}
	switch {
	case e.enc.kind == kindISO2022JP:
		return e.iso2022JP(dst, r)
	case e.enc.kind == kindUTF8:
		return utf8.AppendRune(dst, r), nil
	case r < 0x80:
		return append(dst, byte(r)), nil
	}
	switch e.enc.kind {
	case kindSingleByte:
		if b, ok := e.enc.sb.load().enc[r]; ok {
			return append(dst, b), nil
		}
	case kindUserDefined:
		if r >= 0xf780 && r <= 0xf7ff {
			return append(dst, byte(r-0xf780+0x80)), nil
		}
	case kindGB18030:
		return e.gb18030(dst, r)
	case kindBig5:
		if x, ok := big5().enc[r]; ok {
			p := int(x)
			trail := p%157 + 0x40
			if p%157 >= 0x3f {
				trail = p%157 + 0x62
			}
			return append(dst, byte(p/157+0x81), byte(trail)), nil
		}
	case kindEUCKR:
		if x, ok := eucKR().enc[r]; ok {
			return append(dst, byte(int(x)/190+0x81), byte(int(x)%190+0x41)), nil
		}
	case kindEUCJP:
		switch {
		case r == 0xa5:
			return append(dst, 0x5c), nil
		case r == 0x203e:
			return append(dst, 0x7e), nil
		case r >= 0xff61 && r <= 0xff9f:
			return append(dst, 0x8e, byte(r-0xff61+0xa1)), nil
		case r == 0x2212:
			r = 0xff0d
		}
		if x, ok := jis0208().enc[r]; ok {
			return append(dst, byte(int(x)/94+0xa1), byte(int(x)%94+0xa1)), nil
		}
	case kindShiftJIS:
		switch {
		case r == 0x80:
			return append(dst, 0x80), nil
		case r == 0xa5:
			return append(dst, 0x5c), nil
		case r == 0x203e:
			return append(dst, 0x7e), nil
		case r >= 0xff61 && r <= 0xff9f:
			return append(dst, byte(r-0xff61+0xa1)), nil
		case r == 0x2212:
			r = 0xff0d
		}
		if x, ok := shiftJISPointers()[r]; ok {
			lead, trail := int(x)/188, int(x)%188
			if lead < 0x1f {
				lead += 0x81
			} else {
				lead += 0xc1
			}
			if trail < 0x3f {
				trail += 0x40
			} else {
				trail += 0x41
			}
			return append(dst, byte(lead), byte(trail)), nil
		}
	}
	return dst, &UnmappableError{r}
}

func (e *Encoder) gb18030(dst []byte, r rune) ([]byte, error) {
	gbk := e.enc == GBK
	switch {
	case r == 0xe5e5:
		return dst, &UnmappableError{r}
	case gbk && r == 0x20ac:
		return append(dst, 0x80), nil
	}
	if b, ok := gb2005[r]; ok {
		return append(dst, b[0], b[1]), nil
	}
	if x, ok := gb18030().enc[r]; ok {
		trail := int(x)%190 + 0x40
		if int(x)%190 >= 0x3f {
			trail++
		}
		return append(dst, byte(int(x)/190+0x81), byte(trail)), nil
	}
	if gbk {
		return dst, &UnmappableError{r}
	}
	p := gbRangePointer(r)
	return append(dst, byte(p/12600+0x81), byte(p/1260%10+0x30), byte(p/10%126+0x81), byte(p%10+0x30)), nil
}

func (e *Encoder) iso2022JP(dst []byte, r rune) ([]byte, error) {
	change := func(m isoMode, escape string) {
		e.iso, dst = m, append(dst, escape...)
	}
	for {
		switch {
		case (e.iso == isoASCII || e.iso == isoRoman) && (r == 0x0e || r == 0x0f || r == 0x1b):
			// Naming the control would let it through.
			return dst, &UnmappableError{utf8.RuneError}
		case e.iso == isoASCII && r < 0x80:
			return append(dst, byte(r)), nil
		case e.iso == isoRoman && r < 0x80 && r != '\\' && r != '~':
			return append(dst, byte(r)), nil
		case e.iso == isoRoman && r == 0xa5:
			return append(dst, 0x5c), nil
		case e.iso == isoRoman && r == 0x203e:
			return append(dst, 0x7e), nil
		case r < 0x80:
			change(isoASCII, "\x1b(B")
			continue
		case r == 0xa5 || r == 0x203e:
			change(isoRoman, "\x1b(J")
			continue
		case r == 0x2212:
			r = 0xff0d
		case r >= 0xff61 && r <= 0xff9f:
			r = katakana(r)
		}
		x, ok := jis0208().enc[r]
		switch {
		case !ok && e.iso == isoLead:
			change(isoASCII, "\x1b(B")
		case !ok:
			return dst, &UnmappableError{r}
		case e.iso != isoLead:
			change(isoLead, "\x1b$B")
		default:
			return append(dst, byte(int(x)/94+0x21), byte(int(x)%94+0x21)), nil
		}
	}
}

// EncodeUTF8 is TextEncoder's encode: s as UTF-8, with invalid sequences
// replaced by U+FFFD.
func EncodeUTF8(s string) []byte {
	dst := make([]byte, 0, len(s))
	for _, r := range s {
		dst = utf8.AppendRune(dst, r)
	}
	return dst
}

// EncodeInto is TextEncoder's encodeInto. It writes whole code points of s to
// dst while they fit. read counts UTF-16 code units, as JavaScript does, and
// written counts bytes.
func EncodeInto(dst []byte, s string) (read, written int) {
	for _, r := range s {
		n := utf8.RuneLen(r)
		if n > len(dst)-written {
			break
		}
		written += utf8.EncodeRune(dst[written:], r)
		read++
		if r > 0xffff {
			read++
		}
	}
	return read, written
}
