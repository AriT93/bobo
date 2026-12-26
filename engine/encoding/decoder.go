package encoding

import (
	"errors"
	"unicode/utf8"
)

// ErrMalformed is what a fatal decoder returns for input that is not valid in
// its encoding.
var ErrMalformed = errors.New("encoding: malformed input")

// ErrLabel is what NewTextDecoder returns for a label that names no encoding
// it can decode.
var ErrLabel = errors.New("encoding: unsupported label")

// DecoderOptions are TextDecoder's options. The zero value replaces malformed
// input with U+FFFD and removes the encoding's own byte order mark.
type DecoderOptions struct {
	Fatal     bool // return ErrMalformed instead of writing U+FFFD
	IgnoreBOM bool // keep a byte order mark in the output
}

// Decoder decodes a stream of bytes to UTF-8. It does not look for a byte
// order mark of another encoding; see BOMSniff. It is not safe for concurrent
// use.
type Decoder struct {
	enc  *Encoding
	opts DecoderOptions
	state
}

// state is what a stream in progress carries between chunks.
type state struct {
	back    []byte // bytes to read again, the next one last
	started bool   // some output has been written
	done    bool   // the rest of the stream is ignored

	// UTF-8
	cp           rune
	need, seen   int
	lower, upper byte

	lead, second, third byte // multi-byte encodings

	// ISO-2022-JP and EUC-JP
	mode, outMode isoMode
	output        bool
	jis0212       bool

	// UTF-16
	surrogate rune
	half      bool
}

// NewDecoder returns a decoder for e.
func (e *Encoding) NewDecoder(opts DecoderOptions) *Decoder {
	return &Decoder{enc: e, opts: opts}
}

// NewTextDecoder is the TextDecoder constructor: it takes a label and refuses
// the replacement encoding.
func NewTextDecoder(label string, opts DecoderOptions) (*Decoder, error) {
	e, ok := Lookup(label)
	if !ok || e == Replacement {
		return nil, ErrLabel
	}
	return e.NewDecoder(opts), nil
}

// Encoding returns the decoder's encoding.
func (d *Decoder) Encoding() *Encoding { return d.enc }

// Options returns the decoder's options.
func (d *Decoder) Options() DecoderOptions { return d.opts }

// Reset discards the stream in progress.
func (d *Decoder) Reset() { d.state = state{back: d.back[:0]} }

const (
	eof rune = -1

	more     = iota // the byte was taken and there is no output yet
	one             // one code point
	two             // two code points
	bad             // malformed input
	finished        // nothing further is read
)

// Decode appends the UTF-8 form of src to dst. With stream set, a sequence cut
// short at the end of src is kept for the next call; otherwise src ends the
// stream and the decoder is ready for a new one. A fatal decoder stops at the
// first error, returns what it decoded before it, and resets.
func (d *Decoder) Decode(dst, src []byte, stream bool) ([]byte, error) {
	start, started := len(dst), d.started
	var err error
	for !d.done {
		c := eof
		switch n := len(d.back); {
		case n > 0:
			c, d.back = rune(d.back[n-1]), d.back[:n-1]
		case len(src) > 0:
			if k := d.run(src); k > 0 {
				dst, src = append(dst, src[:k]...), src[k:]
				continue
			}
			c, src = rune(src[0]), src[1:]
		case stream:
			goto out
		}
		switch r, r2, res := d.step(c); res {
		case one:
			dst = utf8.AppendRune(dst, r)
		case two:
			dst = utf8.AppendRune(utf8.AppendRune(dst, r), r2)
		case bad:
			if d.opts.Fatal {
				err = ErrMalformed
				goto out
			}
			dst = utf8.AppendRune(dst, utf8.RuneError)
		case finished:
			d.done = true
		}
	}
out:
	if !started && len(dst) > start {
		d.started = true
		bom := d.enc == UTF8 || d.enc.utf16()
		if bom && !d.opts.IgnoreBOM {
			if r, n := utf8.DecodeRune(dst[start:]); r == 0xfeff {
				dst = append(dst[:start], dst[start+n:]...)
			}
		}
	}
	if err != nil || !stream {
		d.Reset()
	}
	return dst, err
}

// run returns how many bytes at the start of src decode to themselves in the
// current state.
func (d *Decoder) run(src []byte) int {
	switch d.enc.kind {
	case kindUTF8:
		if d.need != 0 {
			return 0
		}
		n := 0
		for n < len(src) {
			if src[n] < utf8.RuneSelf {
				n++
				continue
			}
			r, size := utf8.DecodeRune(src[n:])
			if r == utf8.RuneError && size == 1 {
				break
			}
			n += size
		}
		return n
	case kindSingleByte, kindUserDefined:
	case kindGB18030, kindBig5, kindEUCJP, kindShiftJIS, kindEUCKR:
		if d.lead != 0 {
			return 0
		}
	default:
		return 0
	}
	n := 0
	for n < len(src) && src[n] < utf8.RuneSelf {
		n++
	}
	return n
}

// step is the standard's decoder handler for one byte or eof.
func (d *Decoder) step(c rune) (rune, rune, int) {
	switch d.enc.kind {
	case kindUTF8:
		return d.utf8(c)
	case kindGB18030:
		return d.gb18030(c)
	case kindBig5:
		return d.big5(c)
	case kindEUCJP:
		return d.eucJP(c)
	case kindISO2022JP:
		return d.iso2022JP(c)
	case kindShiftJIS:
		return d.shiftJIS(c)
	case kindEUCKR:
		return d.eucKR(c)
	case kindUTF16BE, kindUTF16LE:
		return d.utf16(c)
	}
	switch {
	case c == eof:
		return 0, 0, finished
	case d.enc.kind == kindReplacement:
		if d.output {
			return 0, 0, finished
		}
		d.output = true
		return 0, 0, bad
	case c < 0x80:
		return c, 0, one
	case d.enc.kind == kindUserDefined:
		return 0xf780 + c - 0x80, 0, one
	}
	if r := d.enc.sb.load().dec[c-0x80]; r != 0 {
		return r, 0, one
	}
	return 0, 0, bad
}

// restore makes the decoder read b again, in order, before any other byte.
func (d *Decoder) restore(b ...byte) {
	for i := len(b) - 1; i >= 0; i-- {
		d.back = append(d.back, b[i])
	}
}

func (d *Decoder) utf8(c rune) (rune, rune, int) {
	if c == eof {
		if d.need != 0 {
			d.need = 0
			return 0, 0, bad
		}
		return 0, 0, finished
	}
	b := byte(c)
	if d.need == 0 {
		d.lower, d.upper = 0x80, 0xbf
		switch {
		case b < 0x80:
			return c, 0, one
		case b >= 0xc2 && b <= 0xdf:
			d.need, d.cp = 1, c&0x1f
		case b >= 0xe0 && b <= 0xef:
			if b == 0xe0 {
				d.lower = 0xa0
			} else if b == 0xed {
				d.upper = 0x9f
			}
			d.need, d.cp = 2, c&0xf
		case b >= 0xf0 && b <= 0xf4:
			if b == 0xf0 {
				d.lower = 0x90
			} else if b == 0xf4 {
				d.upper = 0x8f
			}
			d.need, d.cp = 3, c&7
		default:
			return 0, 0, bad
		}
		d.seen = 0
		return 0, 0, more
	}
	if b < d.lower || b > d.upper {
		d.need = 0
		d.restore(b)
		return 0, 0, bad
	}
	d.lower, d.upper = 0x80, 0xbf
	d.cp = d.cp<<6 | c&0x3f
	if d.seen++; d.seen != d.need {
		return 0, 0, more
	}
	d.need = 0
	return d.cp, 0, one
}

func (d *Decoder) utf16(c rune) (rune, rune, int) {
	if c == eof {
		if d.half || d.surrogate != 0 {
			d.half, d.surrogate = false, 0
			return 0, 0, bad
		}
		return 0, 0, finished
	}
	if !d.half {
		d.half, d.lead = true, byte(c)
		return 0, 0, more
	}
	d.half = false
	unit := rune(d.lead) | c<<8
	if d.enc.kind == kindUTF16BE {
		unit = rune(d.lead)<<8 | c
	}
	if s := d.surrogate; s != 0 {
		d.surrogate = 0
		if unit >= 0xdc00 && unit <= 0xdfff {
			return 0x10000 + (s-0xd800)<<10 + unit - 0xdc00, 0, one
		}
		d.restore(d.lead, byte(c))
		return 0, 0, bad
	}
	switch {
	case unit >= 0xd800 && unit <= 0xdbff:
		d.surrogate = unit
		return 0, 0, more
	case unit >= 0xdc00 && unit <= 0xdfff:
		return 0, 0, bad
	}
	return unit, 0, one
}
