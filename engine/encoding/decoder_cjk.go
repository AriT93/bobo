package encoding

// The handlers of the multi-byte encodings.

// end handles the end of input for the two-byte encodings.
func (d *Decoder) end() (rune, rune, int) {
	if d.lead != 0 {
		d.lead = 0
		return 0, 0, bad
	}
	return 0, 0, finished
}

// miss reports an unmapped pair. An ASCII trail byte is read again, so that it
// cannot be hidden.
func (d *Decoder) miss(c rune) (rune, rune, int) {
	if c < 0x80 {
		d.restore(byte(c))
	}
	return 0, 0, bad
}

func (d *Decoder) gb18030(c rune) (rune, rune, int) {
	if c == eof {
		if d.lead != 0 || d.second != 0 || d.third != 0 {
			d.lead, d.second, d.third = 0, 0, 0
			return 0, 0, bad
		}
		return 0, 0, finished
	}
	b := byte(c)
	switch {
	case d.third != 0:
		lead, second, third := d.lead, d.second, d.third
		d.lead, d.second, d.third = 0, 0, 0
		if b < 0x30 || b > 0x39 {
			d.restore(second, third, b)
			return 0, 0, bad
		}
		p := (int(lead)-0x81)*12600 + (int(second)-0x30)*1260 + (int(third)-0x81)*10 + int(b) - 0x30
		if r := gbRangeRune(p); r != 0 {
			return r, 0, one
		}
		return 0, 0, bad
	case d.second != 0:
		if b >= 0x81 && b <= 0xfe {
			d.third = b
			return 0, 0, more
		}
		d.restore(d.second, b)
		d.lead, d.second = 0, 0
		return 0, 0, bad
	case d.lead != 0:
		if b >= 0x30 && b <= 0x39 {
			d.second = b
			return 0, 0, more
		}
		lead := int(d.lead)
		d.lead = 0
		if b >= 0x40 && b != 0x7f && b != 0xff {
			offset := 0x40
			if b > 0x7f {
				offset = 0x41
			}
			if r := gb18030().codePoint((lead-0x81)*190 + int(b) - offset); r != 0 {
				return r, 0, one
			}
		}
		return d.miss(c)
	case c < 0x80:
		return c, 0, one
	case b == 0x80:
		return 0x20ac, 0, one
	case b <= 0xfe:
		d.lead = b
		return 0, 0, more
	}
	return 0, 0, bad
}

func (d *Decoder) big5(c rune) (rune, rune, int) {
	if c == eof {
		return d.end()
	}
	if d.lead != 0 {
		lead := int(d.lead)
		d.lead = 0
		if c >= 0x40 && c <= 0x7e || c >= 0xa1 && c <= 0xfe {
			offset := 0x40
			if c >= 0x7f {
				offset = 0x62
			}
			p := (lead-0x81)*157 + int(c) - offset
			switch p {
			case 1133:
				return 0xca, 0x304, two
			case 1135:
				return 0xca, 0x30c, two
			case 1164:
				return 0xea, 0x304, two
			case 1166:
				return 0xea, 0x30c, two
			}
			if r := big5().codePoint(p); r != 0 {
				return r, 0, one
			}
		}
		return d.miss(c)
	}
	switch {
	case c < 0x80:
		return c, 0, one
	case c >= 0x81 && c <= 0xfe:
		d.lead = byte(c)
		return 0, 0, more
	}
	return 0, 0, bad
}

func (d *Decoder) eucJP(c rune) (rune, rune, int) {
	if c == eof {
		return d.end()
	}
	switch {
	case d.lead == 0x8e && c >= 0xa1 && c <= 0xdf:
		d.lead = 0
		return 0xff61 - 0xa1 + c, 0, one
	case d.lead == 0x8f && c >= 0xa1 && c <= 0xfe:
		d.jis0212, d.lead = true, byte(c)
		return 0, 0, more
	case d.lead != 0:
		lead := rune(d.lead)
		d.lead = 0
		var r rune
		if lead >= 0xa1 && lead <= 0xfe && c >= 0xa1 && c <= 0xfe {
			index := jis0208
			if d.jis0212 {
				index = jis0212
			}
			r = index().codePoint(int((lead-0xa1)*94 + c - 0xa1))
		}
		d.jis0212 = false
		if r != 0 {
			return r, 0, one
		}
		return d.miss(c)
	case c < 0x80:
		return c, 0, one
	case c == 0x8e || c == 0x8f || c >= 0xa1 && c <= 0xfe:
		d.lead = byte(c)
		return 0, 0, more
	}
	return 0, 0, bad
}

func (d *Decoder) shiftJIS(c rune) (rune, rune, int) {
	if c == eof {
		return d.end()
	}
	if d.lead != 0 {
		lead := int(d.lead)
		d.lead = 0
		if c >= 0x40 && c <= 0x7e || c >= 0x80 && c <= 0xfc {
			offset, leadOffset := 0x40, 0x81
			if c >= 0x7f {
				offset = 0x41
			}
			if lead >= 0xa0 {
				leadOffset = 0xc1
			}
			p := (lead-leadOffset)*188 + int(c) - offset
			if p >= 8836 && p <= 10715 {
				return rune(0xe000 - 8836 + p), 0, one
			}
			if r := jis0208().codePoint(p); r != 0 {
				return r, 0, one
			}
		}
		return d.miss(c)
	}
	switch {
	case c <= 0x80:
		return c, 0, one
	case c >= 0xa1 && c <= 0xdf:
		return 0xff61 - 0xa1 + c, 0, one
	case c >= 0x81 && c <= 0x9f || c >= 0xe0 && c <= 0xfc:
		d.lead = byte(c)
		return 0, 0, more
	}
	return 0, 0, bad
}

func (d *Decoder) eucKR(c rune) (rune, rune, int) {
	if c == eof {
		return d.end()
	}
	if d.lead != 0 {
		lead := int(d.lead)
		d.lead = 0
		if c >= 0x41 && c <= 0xfe {
			if r := eucKR().codePoint((lead-0x81)*190 + int(c) - 0x41); r != 0 {
				return r, 0, one
			}
		}
		return d.miss(c)
	}
	switch {
	case c < 0x80:
		return c, 0, one
	case c >= 0x81 && c <= 0xfe:
		d.lead = byte(c)
		return 0, 0, more
	}
	return 0, 0, bad
}

// isoMode is an ISO-2022-JP decoder or encoder state.
type isoMode uint8

const (
	isoASCII isoMode = iota
	isoRoman
	isoKatakana
	isoLead // jis0208 in the encoder
	isoTrail
	isoEscapeStart
	isoEscape
)

func (d *Decoder) iso2022JP(c rune) (rune, rune, int) {
	switch d.mode {
	case isoEscapeStart:
		if c == 0x24 || c == 0x28 {
			d.lead, d.mode = byte(c), isoEscape
			return 0, 0, more
		}
		if c != eof {
			d.restore(byte(c))
		}
		d.output, d.mode = false, d.outMode
		return 0, 0, bad
	case isoEscape:
		lead := d.lead
		d.lead = 0
		next := isoEscape
		switch {
		case lead == 0x28 && c == 0x42:
			next = isoASCII
		case lead == 0x28 && c == 0x4a:
			next = isoRoman
		case lead == 0x28 && c == 0x49:
			next = isoKatakana
		case lead == 0x24 && (c == 0x40 || c == 0x42):
			next = isoLead
		}
		if next != isoEscape {
			d.mode, d.outMode = next, next
			output := d.output
			d.output = true
			if output {
				return 0, 0, bad
			}
			return 0, 0, more
		}
		if c == eof {
			d.restore(lead)
		} else {
			d.restore(lead, byte(c))
		}
		d.output, d.mode = false, d.outMode
		return 0, 0, bad
	case isoTrail:
		switch {
		case c == 0x1b:
			d.mode = isoEscapeStart
			return 0, 0, bad
		case c >= 0x21 && c <= 0x7e:
			d.mode = isoLead
			if r := jis0208().codePoint((int(d.lead)-0x21)*94 + int(c) - 0x21); r != 0 {
				return r, 0, one
			}
			return 0, 0, bad
		}
		d.mode = isoLead
		return 0, 0, bad
	}
	switch {
	case c == 0x1b:
		d.mode = isoEscapeStart
		return 0, 0, more
	case c == eof:
		return 0, 0, finished
	}
	d.output = false
	switch d.mode {
	case isoASCII, isoRoman:
		if d.mode == isoRoman && c == 0x5c {
			return 0xa5, 0, one
		}
		if d.mode == isoRoman && c == 0x7e {
			return 0x203e, 0, one
		}
		if c <= 0x7f && c != 0x0e && c != 0x0f {
			return c, 0, one
		}
	case isoKatakana:
		if c >= 0x21 && c <= 0x5f {
			return 0xff61 - 0x21 + c, 0, one
		}
	case isoLead:
		if c >= 0x21 && c <= 0x7e {
			d.lead, d.mode = byte(c), isoTrail
			return 0, 0, more
		}
	}
	return 0, 0, bad
}
