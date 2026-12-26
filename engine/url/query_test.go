package url

import (
	"testing"

	"github.com/AriT93/bobo/engine/encoding"
)

func TestParseWithEncoding(t *testing.T) {
	base, err := Parse("https://example.org/dir/page?old=\u00e9", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		enc       *encoding.Encoding
		in, query string
	}{
		{encoding.Windows1252, "?q=\u00e9\u2603 '#\u00e9", "?q=%E9%26%239731%3B%20%27"},
		{encoding.Windows1252, "http://h/\u00e9?\u00e9", "?%E9"},
		{encoding.Windows1252, "file:///x?\u00e9", "?%E9"},
		// The second byte of U+8868 and the backslash are both 0x5C.
		{encoding.ShiftJIS, "?\u8868\\", "?%95\\\\"},
		{encoding.ISO2022JP, "?\u0393\x0ex", "?%1B$B&%23%1B(B%26%2365533%3Bx"},
		{encoding.GB18030, "?\U0001f4a9", "?%949%DA3"},
		{encoding.Windows1252, "ws://h/?\u00e9", "?%C3%A9"},
		{encoding.Windows1252, "wss://h/?\u00e9", "?%C3%A9"},
		{encoding.Windows1252, "foo://h/?\u00e9'", "?%C3%A9'"},
		{encoding.Windows1252, "mailto:x?\u00e9", "?%C3%A9"},
		{encoding.UTF16LE, "?\u00e9", "?%C3%A9"},
		{encoding.UTF16BE, "?\u00e9", "?%C3%A9"},
		{encoding.Replacement, "?\u00e9", "?%C3%A9"},
		{encoding.UTF8, "?\u00e9", "?%C3%A9"},
		{nil, "?\u00e9", "?%C3%A9"},
		// A query kept from the base is not encoded again.
		{encoding.Windows1252, "#f", "?old=%C3%A9"},
	} {
		u, err := ParseWithEncoding(c.in, base, c.enc)
		if err != nil || u.Search() != c.query {
			t.Errorf("%v %q: got %v, %v; want %q", c.enc, c.in, u, err, c.query)
		}
	}
	u, err := ParseWithEncoding("/p\u00e9?\u00e9#\u00e9", base, encoding.Windows1252)
	if err != nil || u.Href() != "https://example.org/p%C3%A9?%E9#%C3%A9" {
		t.Errorf("only the query takes the encoding: %v, %v", u, err)
	}
	if _, err := ParseWithEncoding("http://[", nil, encoding.Big5); err == nil {
		t.Error("no error")
	}
}

func FuzzParseWithEncoding(f *testing.F) {
	f.Add("?q=\u00e9\x0e\u0393 #x", "iso-2022-jp")
	f.Add("http://h/?\u8868'\"<>%", "shift_jis")
	f.Fuzz(func(t *testing.T, s, label string) {
		enc, _ := encoding.Lookup(label)
		u, err := ParseWithEncoding(s, nil, enc)
		plain, plainErr := Parse(s, nil)
		if (err == nil) != (plainErr == nil) {
			t.Fatalf("%q in %v: %v, but Parse: %v", s, enc, err, plainErr)
		}
		if err != nil {
			return
		}
		if u.Protocol()+u.Host()+u.Pathname()+u.Hash() != plain.Protocol()+plain.Host()+plain.Pathname()+plain.Hash() {
			t.Fatalf("%q in %v: %v differs beyond the query from %v", s, enc, u, plain)
		}
		again, err := Parse(u.Href(), nil)
		if err != nil || again.Search() != u.Search() {
			t.Fatalf("%q in %v: %v parses again as %v, %v", s, enc, u, again, err)
		}
	})
}
