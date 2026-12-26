package encoding

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

var all = func() []*Encoding {
	var out []*Encoding
	for _, e := range labels {
		if !slices.Contains(out, e) {
			out = append(out, e)
		}
	}
	slices.SortFunc(out, func(a, b *Encoding) int { return strings.Compare(a.name, b.name) })
	return out
}()

func TestLookup(t *testing.T) {
	if len(all) != 40 {
		t.Fatalf("%d encodings, want 40", len(all))
	}
	for _, e := range all {
		if got, ok := Lookup(" \t" + strings.ToUpper(e.name) + "\r\n"); !ok || got != e {
			t.Errorf("Lookup(%q) = %v", e.name, got)
		}
	}
	for label, want := range map[string]*Encoding{"latin1": Windows1252, "x-sjis": ShiftJIS, "UNICODE": UTF16LE, "iso-2022-kr": Replacement} {
		if got, _ := Lookup(label); got != want {
			t.Errorf("Lookup(%q) = %v, want %v", label, got, want)
		}
	}
	// Vertical tab and non-ASCII case folding are not part of the algorithm.
	for _, label := range []string{"", "utf-7", "utf-32", "\vutf-8", "\u212aoi8", strings.Repeat("a", 100)} {
		if e, ok := Lookup(label); ok {
			t.Errorf("Lookup(%q) = %v", label, e)
		}
	}
	for _, label := range []string{"nope", "replacement", "hz-gb-2312"} {
		if _, err := NewTextDecoder(label, DecoderOptions{}); !errors.Is(err, ErrLabel) {
			t.Errorf("NewTextDecoder(%q): %v", label, err)
		}
	}
}

// inputs holds bytes that exercise each decoder's states and errors.
var inputs = map[*Encoding][]string{
	UTF8:        {"a\xc3\xa9\xe2\x82\xac\xf0\x9f\x92\xa9", "\xef\xbb\xbfx\xef\xbb\xbf", "\xe0\x80\xf0\x90A\xed\xa0\x80\xf4\x90\xc2"},
	UTF16LE:     {"\xff\xfeA\x00\x3d\xd8\xa9\xdc", "\x3d\xd8A\x00\x00\xdc\x3d\xd8\x3d\xd8\x41"},
	UTF16BE:     {"\xfe\xff\x00A\xd8\x3d\xdc\xa9", "\xd8\x3d\x00A\xdc\x00\xd8"},
	GB18030:     {"a\x81\x40\x80\x90\x30\x81\x30\x81\x35\xf4\x37", "\x81\x30\xfe\x29\x81\x30\x81\x81\xff\x81\x7f\x81\x30", "\x84\x31\xa4\x37"},
	GBK:         {"\xa1\x40\x81\x30\x81\x30\x81\x30\x81"},
	Big5:        {"a\xa4\x40\x88\x62\x88\xa3\x81\x39\xff\x87", "\x88\x40\xfe"},
	EUCJP:       {"a\xa4\xa2\x8e\xb1\x8f\xa2\xaf\x8f\xa1\x41\xff\x8f\xa2", "\x8e\x41\xa4"},
	ShiftJIS:    {"a\x82\xa0\xb1\x80\xf0\x40\x81\x20\xff\x82", "\xfd\x82\x7f"},
	EUCKR:       {"a\xb0\xa1\x81\x41\x81\x20\xff\xc7", "\xfe\xfe\x80"},
	ISO2022JP:   {"a\x1b$B$\"\x1b(J\\~\x1b(I1\x1b(Bz", "\x1b\x1b$\x1b(\x1b(B\x1b(B\x1b$@\x1b$B$\x1b", "\x1b$B!\n!\x0e\x1b(", "P\x1b$"},
	Replacement: {"anything at all"},
	UserDefined: {"a\x80\xff"},
	Windows1252: {"a\x80\x81\xff"},
	Windows1253: {"a\xaa\xd2\xff"},
}

// decodeChunks feeds data to a decoder in the given pieces, stopping at the
// first error.
func decodeChunks(d *Decoder, chunks ...[]byte) (string, error) {
	var out []byte
	var err error
	for i, c := range chunks {
		out, err = d.Decode(out, c, i < len(chunks)-1)
		if err != nil {
			break
		}
	}
	d.Reset()
	return string(out), err
}

func checkChunks(t *testing.T, e *Encoding, data []byte, splits bool) {
	t.Helper()
	for _, opts := range []DecoderOptions{{}, {Fatal: true}, {IgnoreBOM: true}} {
		d := e.NewDecoder(opts)
		want, wantErr := decodeChunks(d, data)
		check := func(chunks ...[]byte) {
			t.Helper()
			if got, err := decodeChunks(d, chunks...); got != want || err != wantErr {
				t.Fatalf("%s %+v %q in %q: got %q, %v; want %q, %v", e, opts, data, chunks, got, err, want, wantErr)
			}
		}
		if splits {
			for i := range len(data) + 1 {
				for j := i; j <= len(data); j++ {
					check(data[:i], data[i:j], data[j:])
				}
			}
		}
		var single [][]byte
		for i := range data {
			single = append(single, data[i:i+1])
		}
		check(append(single, nil)...)
	}
}

func TestDecodeChunks(t *testing.T) {
	for _, e := range all {
		for _, s := range inputs[e] {
			checkChunks(t, e, []byte(s), true)
		}
		checkChunks(t, e, []byte("\x00ab\x80\xa1\xfe\xff\x1b$B"), true)
	}
}

func TestDecode(t *testing.T) {
	for _, c := range []struct {
		enc      *Encoding
		in, want string
	}{
		{UTF8, "\xef\xbb\xbf\xef\xbb\xbfa", "\ufeffa"},
		{UTF8, "\xe0\x80A", "\ufffd\ufffdA"},
		{UTF16LE, "\x3d\xd8A\x00", "\ufffdA"},
		{Replacement, "abc", "\ufffd"},
		{Replacement, "", ""},
		{GB18030, "\x81\x35\xf4\x37", "\ue7c7"},
		{GB18030, "\x81\x30\xfe\x29", "\ufffd0\ufffd)"},
		{Big5, "\x88\x62", "\u00ca\u0304"},
		{ISO2022JP, "\x1b(B\x1b(BP", "\ufffdP"},
		{UserDefined, "a\x80\xff", "a\uf780\uf7ff"},
		{Windows1252, "\x80\x81", "\u20ac\u0081"},
		{ShiftJIS, "\xf0\x40", "\ue000"},
	} {
		d := c.enc.NewDecoder(DecoderOptions{})
		for range 2 { // the decoder is reusable
			if got, _ := d.Decode(nil, []byte(c.in), false); string(got) != c.want {
				t.Errorf("%s %q: got %q, want %q", c.enc, c.in, got, c.want)
			}
		}
	}
	d := UTF8.NewDecoder(DecoderOptions{Fatal: true})
	if got, err := d.Decode([]byte("x"), []byte("a\xff"), true); string(got) != "xa" || err != ErrMalformed {
		t.Errorf("fatal: %q, %v", got, err)
	}
	if got, err := d.Decode(nil, []byte("\xef\xbb\xbfb"), false); string(got) != "b" || err != nil {
		t.Errorf("after fatal: %q, %v", got, err)
	}
	if got, enc := Decode([]byte("\xfe\xff\x00A"), Windows1252); got != "A" || enc != UTF16BE {
		t.Errorf("Decode: %q, %v", got, enc)
	}
	if got, enc := Decode([]byte("\xef\xbb\xbf\xef\xbb\xbf"), Windows1252); got != "\ufeff" || enc != UTF8 {
		t.Errorf("Decode: %q, %v", got, enc)
	}
}

func TestEncode(t *testing.T) {
	for _, c := range []struct {
		enc      *Encoding
		in, want string
	}{
		{Windows1252, "a\u20ac\u2603", "a\x80&#9731;"},
		{Replacement, "\u2603", "\u2603"},
		{UTF16BE, "a", "a"},
		{UTF8, "a\xff", "a\ufffd"},
		{GBK, "\u20ac\U0001f4a9", "\x80&#128169;"},
		{GB18030, "\u20ac\U0001f4a9\ue7c7\ue5e5\ue78d", "\xa2\xe3\x949\xda3\x815\xf47&#58853;\xa6\xd9"},
		{Big5, "\u2550\u5341", "\xf9\xf9\xa4Q"},
		{ShiftJIS, "\u00a5\u203e\u2212\uff61\u2116", "\\~\x81\x7c\xa1\x87\x82"},
		{EUCJP, "\u00a5\uff61\u4e02", "\\\x8e\xa1&#19970;"},
		{ISO2022JP, "\u00a5\u203es\\\uff90\u4f69", "\x1b(J\\~s\x1b(B\\\x1b$B%_PP\x1b(B"},
		{ISO2022JP, "\u203e\x0e\x1bx", "\x1b(J~&#65533;&#65533;x\x1b(B"},
		{ISO2022JP, "\u0393\u2603", "\x1b$B&#\x1b(B&#9731;"},
		{UserDefined, "\uf780\uf7ff\u0080", "\x80\xff&#128;"},
	} {
		e := c.enc.NewEncoder(EncodeHTML)
		for range 2 {
			if got, err := e.Encode(nil, c.in, false); string(got) != c.want || err != nil {
				t.Errorf("%s %q: got %q, %v; want %q", c.enc, c.in, got, err, c.want)
			}
		}
		for i := range len(c.in) + 1 {
			for j := i; j <= len(c.in); j++ {
				got, _ := e.Encode(nil, c.in[:i], true)
				got, _ = e.Encode(got, c.in[i:j], true)
				got, _ = e.Encode(got, c.in[j:], false)
				if string(got) != c.want {
					t.Fatalf("%s %q split %d %d: got %q, want %q", c.enc, c.in, i, j, got, c.want)
				}
			}
		}
	}
	e := Windows1252.NewEncoder(EncodeFatal)
	got, err := e.Encode(nil, "a\u2603b", false)
	var u *UnmappableError
	if string(got) != "a" || !errors.As(err, &u) || u.Rune != 0x2603 {
		t.Errorf("fatal: %q, %v", got, err)
	}
}

// Every code point an encoding can write reads back as itself, or as the code
// point the standard folds it into.
func TestRoundTrip(t *testing.T) {
	folded := map[rune]bool{0xa5: true, 0x203e: true, 0x2212: true, 0xe5e5: true}
	for r := rune(0xe78d); r <= 0xe864; r++ {
		_, folded[r] = gb2005[r]
	}
	for _, e := range all {
		enc := e.NewEncoder(EncodeFatal)
		dec := enc.Encoding().NewDecoder(DecoderOptions{Fatal: true, IgnoreBOM: true})
		var buf, out []byte
		for r := rune(0); r <= 0x10ffff; r++ {
			if r >= 0xd800 && r <= 0xdfff || folded[r] || r >= 0xff61 && r <= 0xff9f && e == ISO2022JP {
				continue
			}
			var err error
			if buf, err = enc.EncodeRune(buf[:0], r); err != nil {
				enc.Reset()
				continue
			}
			buf = enc.Finish(buf)
			out, err = dec.Decode(out[:0], buf, false)
			if err != nil || string(out) != string(r) {
				t.Fatalf("%s U+%04X: % x decodes to %q, %v", e, r, buf, out, err)
			}
		}
	}
}

func TestTextEncoder(t *testing.T) {
	if got := EncodeUTF8("a\xffb"); string(got) != "a\ufffdb" {
		t.Errorf("EncodeUTF8: %q", got)
	}
	for _, c := range []struct {
		in            string
		size          int
		read, written int
	}{
		{"Hi", 0, 0, 0},
		{"\U0001d306", 4, 2, 4},
		{"\U0001d306A", 3, 0, 0},
		{"\u00a5\u00a5", 3, 1, 2},
		{"A\xff", 8, 2, 4},
	} {
		dst := bytes.Repeat([]byte{0x80}, c.size)
		read, written := EncodeInto(dst, c.in)
		if read != c.read || written != c.written || bytes.Count(dst[written:], []byte{0x80}) != len(dst)-written {
			t.Errorf("%q into %d: %d, %d, % x", c.in, c.size, read, written, dst)
		}
	}
}

// Input built to make a decoder, encoder or the prescan go back over itself.
// Eight times the input must not take much more than eight times as long.
func TestLinear(t *testing.T) {
	repeat := func(s string) func(int) string {
		return func(n int) string { return strings.Repeat(s, n/len(s)) }
	}
	cases := map[string]func(n int){}
	for _, e := range all {
		for name, unit := range map[string]string{"states": strings.Join(inputs[e], ""), "gb restore": "\x81\x30\x81\x20", "escapes": "\x1b$\x1b(", "leads": "\x81"} {
			if unit == "" {
				continue
			}
			in := repeat(unit)
			cases[e.name+" "+name] = func(n int) {
				d := e.NewDecoder(DecoderOptions{})
				data := []byte(in(n))
				_, _ = d.Decode(nil, data, false)
			}
		}
	}
	cases["ISO-2022-JP encoder"] = func(n int) {
		_, _ = ISO2022JP.NewEncoder(EncodeHTML).Encode(nil, repeat("\u0393a\u00a5\u2603\x0e")(n), false)
	}
	cases["meta charset"] = func(n int) { MetaCharset(repeat("charset ")(n)) }
	cases["detect"] = func(n int) { Sniff([]byte(repeat("\u00e9")(n)), SniffOptions{DetectUTF8: true}) }
	// The prescan stops at its limit whatever follows.
	for name, unit := range map[string]string{"comments": "<!--", "attributes": "<a b c d ", "metas": "<meta charset=nope ", "quotes": "<a b='", "declarations": "<?"} {
		cases["prescan "+name] = func(n int) { Prescan([]byte(repeat(unit)(n))) }
	}
	for name, run := range cases {
		measure := func(n int) time.Duration {
			best := time.Hour
			for i := 0; i < 3 && (i == 0 || best < time.Second); i++ {
				start := time.Now()
				run(n)
				best = min(best, time.Since(start))
			}
			return best
		}
		// A busy machine can slow one measurement, but not every attempt.
		for try := 1; ; try++ {
			small, large := measure(1<<15), measure(1<<18)
			if large <= 24*small+100*time.Millisecond {
				break
			}
			if try == 4 || large > 2*time.Second {
				t.Errorf("%s: %v for 32 KiB, %v for 256 KiB", name, small, large)
				break
			}
		}
	}
}

func FuzzDecode(f *testing.F) {
	for i, e := range all {
		for _, s := range inputs[e] {
			f.Add(uint8(i), []byte(s), uint16(1))
		}
	}
	f.Fuzz(func(t *testing.T, which uint8, data []byte, split uint16) {
		if len(data) > 4096 {
			return
		}
		e := all[int(which)%len(all)]
		d := e.NewDecoder(DecoderOptions{})
		want, _ := decodeChunks(d, data)
		if !utf8.ValidString(want) {
			t.Fatalf("%s %q: invalid output %q", e, data, want)
		}
		i := int(split) % (len(data) + 1)
		if got, _ := decodeChunks(d, data[:i], data[i:]); got != want {
			t.Fatalf("%s %q split at %d: %q, want %q", e, data, i, got, want)
		}
		checkChunks(t, e, data[:min(len(data), 32)], false)
		// What was decoded can be written back and reads the same, apart from
		// the code points the standard does not write as they are read.
		out, _ := e.NewEncoder(EncodeHTML).Encode(nil, want, false)
		if e == UTF8 && string(out) != want {
			t.Fatalf("encode %q: %q", want, out)
		}
	})
}

func FuzzEncode(f *testing.F) {
	for i := range all {
		f.Add(uint8(i), "a\u00a5\u2603\u4e00\uff61\x1b\U0001f4a9\xff", uint16(3))
	}
	f.Fuzz(func(t *testing.T, which uint8, s string, split uint16) {
		if len(s) > 4096 {
			return
		}
		e := all[int(which)%len(all)].NewEncoder(EncodeHTML)
		want, err := e.Encode(nil, s, false)
		if err != nil {
			t.Fatal(err)
		}
		i := int(split) % (len(s) + 1)
		got, _ := e.Encode(nil, s[:i], true)
		got, _ = e.Encode(got, s[i:], false)
		if !bytes.Equal(got, want) {
			t.Fatalf("%s %q split at %d: %q, want %q", e.Encoding(), s, i, got, want)
		}
	})
}
