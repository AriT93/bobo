package encoding

import (
	"slices"
	"sync"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// The standard's indexes map pointers to code points. They are read out of
// x/text on first use, so that no table is copied, and then corrected. The
// decoders and encoders in this package are the standard's; only the data is
// x/text's.

// singleByte is the index of a single-byte encoding.
type singleByte struct {
	charmap *charmap.Charmap
	once    sync.Once
	dec     [128]rune // 0 where unmapped
	enc     map[rune]byte
}

func legacy(name string, c *charmap.Charmap) *Encoding {
	return &Encoding{name: name, kind: kindSingleByte, sb: &singleByte{charmap: c}}
}

func (s *singleByte) load() *singleByte {
	s.once.Do(func() {
		s.enc = make(map[rune]byte, 128)
		for i := range 128 {
			r := s.charmap.DecodeByte(byte(i + 0x80))
			if r == '\ufffd' {
				// x/text leaves out the C1 controls that the standard's
				// indexes keep.
				if i >= 0x20 {
					continue
				}
				r = rune(i + 0x80)
			}
			s.dec[i] = r
			s.enc[r] = byte(i + 0x80)
		}
	})
	return s
}

// index is the index of a multi-byte encoding.
type index struct {
	dec []rune          // 0 where unmapped
	enc map[rune]uint16 // the pointer the encoder uses
}

func (x *index) codePoint(pointer int) rune {
	if pointer < 0 || pointer >= len(x.dec) {
		return 0
	}
	return x.dec[pointer]
}

// first maps each code point to its first pointer in dec[from:to].
func (x *index) first(from, to int) {
	for p := from; p < to; p++ {
		if r := x.dec[p]; r != 0 {
			if _, ok := x.enc[r]; !ok {
				x.enc[r] = uint16(p)
			}
		}
	}
}

// read builds a table by decoding the bytes of every pointer.
func read(t transform.Transformer, size int, bytes func(pointer int, b []byte) []byte) []rune {
	dec := make([]rune, size)
	var src [8]byte
	var dst [16]byte
	for p := range dec {
		t.Reset()
		n, _, err := t.Transform(dst[:], bytes(p, src[:0]), true)
		if err != nil {
			continue
		}
		if r := []rune(string(dst[:n])); len(r) == 1 && r[0] != '\ufffd' {
			dec[p] = r[0]
		}
	}
	return dec
}

var jis0208 = sync.OnceValue(func() *index {
	// EUC-JP reaches the first 94 rows and Shift_JIS the rest.
	euc := read(japanese.EUCJP.NewDecoder(), 94*94, func(p int, b []byte) []byte {
		return append(b, byte(p/94+0xa1), byte(p%94+0xa1))
	})
	sjis := read(japanese.ShiftJIS.NewDecoder(), 60*188, func(p int, b []byte) []byte {
		lead, trail := p/188, p%188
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
		return append(b, byte(lead), byte(trail))
	})
	// The end-user-defined area is not part of the index.
	clear(sjis[8836:10716])
	x := &index{dec: append(euc, sjis[94*94:]...), enc: map[rune]uint16{}}
	x.first(0, len(x.dec))
	return x
})

// The Shift_JIS encoder leaves out the NEC duplicates at 8272 to 8835.
var shiftJISPointers = sync.OnceValue(func() map[rune]uint16 {
	d := jis0208().dec
	x := &index{dec: d, enc: map[rune]uint16{}}
	x.first(0, 8272)
	x.first(8836, len(d))
	return x.enc
})

var jis0212 = sync.OnceValue(func() *index {
	return &index{dec: read(japanese.EUCJP.NewDecoder(), 94*94, func(p int, b []byte) []byte {
		return append(b, 0x8f, byte(p/94+0xa1), byte(p%94+0xa1))
	})}
})

var eucKR = sync.OnceValue(func() *index {
	x := &index{dec: read(korean.EUCKR.NewDecoder(), 126*190, func(p int, b []byte) []byte {
		return append(b, byte(p/190+0x81), byte(p%190+0x41))
	}), enc: map[rune]uint16{}}
	x.first(0, len(x.dec))
	return x
})

var big5 = sync.OnceValue(func() *index {
	x := &index{dec: read(traditionalchinese.Big5.NewDecoder(), 126*157, func(p int, b []byte) []byte {
		trail := p%157 + 0x40
		if p%157 >= 0x3f {
			trail = p%157 + 0x62
		}
		return append(b, byte(p/157+0x81), byte(trail))
	}), enc: map[rune]uint16{}}
	// The encoder avoids the Hong Kong extensions below row 0xA1.
	const from = (0xa1 - 0x81) * 157
	x.first(from, len(x.dec))
	// These six use their last pointer.
	for p := from; p < len(x.dec); p++ {
		switch x.dec[p] {
		case 0x2550, 0x255e, 0x2561, 0x256a, 0x5341, 0x5345:
			x.enc[x.dec[p]] = uint16(p)
		}
	}
	return x
})

var gb18030 = sync.OnceValue(func() *index {
	x := &index{dec: read(simplifiedchinese.GB18030.NewDecoder(), 126*190, func(p int, b []byte) []byte {
		trail := p%190 + 0x40
		if p%190 >= 0x3f {
			trail++
		}
		return append(b, byte(p/190+0x81), byte(trail))
	}), enc: map[rune]uint16{}}
	correctGB18030(x.dec)
	x.first(0, len(x.dec))
	return x
})

// correctGB18030 adds what x/text lacks: the private use mappings and the
// characters of GB18030-2005 and -2022.
func correctGB18030(dec []rune) {
	fill := func(pointer, n int, r rune) {
		for i := range n {
			if dec[pointer+i] == 0 {
				dec[pointer+i] = r + rune(i)
			}
		}
	}
	row := func(lead int) int { return (lead - 0x81) * 190 }
	// The three user-defined areas. Trail byte 0xA1 is at offset 96.
	for i := range 6 {
		fill(row(0xaa+i)+96, 94, rune(0xe000+i*94))
	}
	for i := range 7 {
		fill(row(0xf8+i)+96, 94, rune(0xe234+i*94))
		fill(row(0xa1+i), 96, rune(0xe4c6+i*96))
	}
	// Other private use runs: pointer, length, first code point.
	for _, run := range [][3]int{
		{6376, 6, 0xe766}, {6433, 1, 0xe76d}, {6444, 2, 0xe76e}, {6458, 2, 0xe770},
		{6829, 11, 0xe772}, {7022, 8, 0xe77d}, {7150, 8, 0xe785}, {7211, 9, 0xe797},
		{7349, 15, 0xe7a0}, {7397, 13, 0xe7af}, {7495, 11, 0xe7bc}, {7538, 4, 0xe7c9},
		{7579, 21, 0xe7cd}, {7624, 1, 0xe7e2}, {7627, 1, 0xe7e3}, {7629, 3, 0xe7e4},
		{7686, 13, 0xe7f4}, {7775, 15, 0xe801}, {16525, 5, 0xe810}, {23767, 3, 0xe816},
		{23794, 1, 0xe831}, {23804, 1, 0xe83b}, {23830, 1, 0xe855},
	} {
		// These replace nothing that x/text maps.
		fill(run[0], run[1], rune(run[2]))
	}
	for p, r := range map[int]rune{
		7182: 0xfe10, 7183: 0xfe12, 7184: 0xfe11, 7185: 0xfe13, 7186: 0xfe14,
		7187: 0xfe15, 7188: 0xfe16, 7201: 0xfe17, 7202: 0xfe18, 7208: 0xfe19,
		7533: 0x1e3f, 23775: 0x9fb4, 23783: 0x9fb5, 23788: 0x9fb6, 23789: 0x9fb7,
		23795: 0x9fb8, 23812: 0x9fb9, 23829: 0x9fba, 23845: 0x9fbb,
	} {
		dec[p] = r
	}
}

// The private use code points that GB18030-2005 encoded as two bytes. The
// encoder still does.
var gb2005 = map[rune][2]byte{
	0xe78d: {0xa6, 0xd9}, 0xe78e: {0xa6, 0xda}, 0xe78f: {0xa6, 0xdb}, 0xe790: {0xa6, 0xdc},
	0xe791: {0xa6, 0xdd}, 0xe792: {0xa6, 0xde}, 0xe793: {0xa6, 0xdf}, 0xe794: {0xa6, 0xec},
	0xe795: {0xa6, 0xed}, 0xe796: {0xa6, 0xf3}, 0xe81e: {0xfe, 0x59}, 0xe826: {0xfe, 0x61},
	0xe82b: {0xfe, 0x66}, 0xe82c: {0xfe, 0x67}, 0xe832: {0xfe, 0x6d}, 0xe843: {0xfe, 0x7e},
	0xe854: {0xfe, 0x90}, 0xe864: {0xfe, 0xa0},
}

// gbRange starts a run of four-byte pointers with consecutive code points.
type gbRange struct {
	pointer int
	r       rune
}

// Pointer 7457 is U+E7C7, out of line with its neighbors.
const gbSpecial, gbSpecialRune = 7457, 0xe7c7

// gbRanges is the "index gb18030 ranges" for the basic plane.
var gbRanges = sync.OnceValue(func() []gbRange {
	dec := read(simplifiedchinese.GB18030.NewDecoder(), 39420, func(p int, b []byte) []byte {
		return append(b, byte(p/12600+0x81), byte(p/1260%10+0x30), byte(p/10%126+0x81), byte(p%10+0x30))
	})
	var out []gbRange
	for p, r := range dec {
		if r == 0 {
			// Every pointer here is mapped. The one that read rejects is
			// U+FFFD itself.
			r = utf8.RuneError
		}
		if n := len(out); n == 0 || r-out[n-1].r != rune(p-out[n-1].pointer) {
			out = append(out, gbRange{p, r})
		}
	}
	return out
})

// gbRangeRune returns the code point of a four-byte pointer, or 0.
func gbRangeRune(p int) rune {
	switch {
	case p == gbSpecial:
		return gbSpecialRune
	case p >= 189000 && p <= 1237575:
		return rune(0x10000 + p - 189000)
	case p > 39419:
		return 0
	}
	ranges := gbRanges()
	i, found := slices.BinarySearchFunc(ranges, p, func(g gbRange, p int) int { return g.pointer - p })
	if !found {
		i--
	}
	return ranges[i].r + rune(p-ranges[i].pointer)
}

// gbRangePointer returns the four-byte pointer of a code point that has no
// two-byte form.
func gbRangePointer(r rune) int {
	switch {
	case r == gbSpecialRune:
		return gbSpecial
	case r >= 0x10000:
		return 189000 + int(r) - 0x10000
	}
	ranges := gbRanges()
	i, found := slices.BinarySearchFunc(ranges, r, func(g gbRange, r rune) int { return int(g.r - r) })
	if !found {
		i--
	}
	return ranges[i].pointer + int(r-ranges[i].r)
}

// katakana is the "index ISO-2022-JP katakana": the NFKC forms of U+FF61 to
// U+FF9F, except for the two sound marks.
func katakana(r rune) rune {
	switch r {
	case 0xff9e:
		return 0x309b
	case 0xff9f:
		return 0x309c
	}
	return []rune(norm.NFKC.String(string(r)))[0]
}
