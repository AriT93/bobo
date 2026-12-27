package url

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	base, err := Parse("https://example.org/a/b?c", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ input, want string }{
		{"../%2e/d#f", "https://example.org/d#f"},
		{"http://0x7f.1", "http://127.0.0.1/"},
		{"http://[0:0:0:0:0:ffff:192.0.2.1]", "http://[::ffff:c000:201]/"},
		{"file:///C|/a/../../b", "file:///C:/b"},
		{"https://faß.de:443/?#", "https://xn--fa-hia.de/?#"},
		{"a:/.//p", "a:/.//p"},
		{"data:a  ?", "data:a %20?"},
		{"blob:https://example.org/id", "blob:https://example.org/id"},
	} {
		u, err := Parse(c.input, base)
		if err != nil || u.Href() != c.want {
			t.Errorf("%q got %v %v", c.input, u, err)
		}
	}
	for _, s := range []string{"http://[::1::]", "https://foo%23", "http://256.0.0.1", "http://a:65536", "relative"} {
		if CanParse(s, nil) {
			t.Error(s)
		}
	}
}

func TestValidation(t *testing.T) {
	u, issues, err := ParseWithValidation(" http://x/%zz ", nil)
	if err != nil || len(issues) != 2 || u.Href() != "http://x/%zz" {
		t.Fatal(u, issues, err)
	}
	if _, err = u.NetURL(); err == nil {
		t.Fatal("expected invalid escape")
	}
	if err = u.SetHref("https://x:443/a%2Fb?#f"); err != nil {
		t.Fatal(err)
	}
	n, err := u.NetURL()
	if err != nil || n.RequestURI() != "/a%2Fb?" {
		t.Fatal(n, err)
	}
	if u.Serialize(true) != "https://x/a%2Fb?" {
		t.Fatal(u)
	}
}

func TestParams(t *testing.T) {
	u, err := Parse("blob:https://example.org/id?x=1&x=2", nil)
	if err != nil || u.Origin() != "https://example.org" {
		t.Fatal(u, err)
	}
	p := u.SearchParams()
	p.Append("𐀀", "~ ")
	p.Append("\ue000", "*")
	p.Sort()
	if u.Search() != "?x=1&x=2&%F0%90%80%80=%7E+&%EE%80%80=*" {
		t.Fatal(u)
	}
	p.Delete("x", "1")
	if !p.Has("x", "2") || p.Has("x", "1") {
		t.Fatal(p)
	}
	u.SetSearch("?a=b")
	if p.String() != "a=b" {
		t.Fatal(p)
	}
	p.Set("a", "c")
	if u.Search() != "?a=c" {
		t.Fatal(u)
	}
}

func TestIDNAWorkLimit(t *testing.T) {
	if CanParse("https://"+strings.Repeat("é", 2049)+".test", nil) {
		t.Fatal("oversized IDNA label")
	}
	if !CanParse("https://"+strings.Repeat("a", 4097)+".test", nil) {
		t.Fatal("ASCII domain should bypass IDNA")
	}
}

func TestLongPath(t *testing.T) {
	u, err := Parse("https://x/"+strings.Repeat("a/", 100000)+strings.Repeat("../", 100000), nil)
	if err != nil || u.Href() != "https://x/" {
		t.Fatal(err)
	}
}

func FuzzParse(f *testing.F) {
	for _, s := range []string{"http://a:80/", "file://C:/x", "../a", "data:abc ?", "http://[::1]", "a:/.//b", "https://例子.测试/?#", "http://0x7f.1"} {
		f.Add(s)
	}
	base, err := Parse("https://example.org/a/b", nil)
	if err != nil {
		f.Fatal(err)
	}
	f.Fuzz(func(t *testing.T, s string) {
		u, err := Parse(s, base)
		if err != nil {
			return
		}
		again, err := Parse(u.Href(), nil)
		if err != nil || !u.Equal(again, false) || u.Pathname() != again.Pathname() || u.opaque != again.opaque {
			t.Fatalf("%q -> %q -> %v %v", s, u.Href(), again, err)
		}
		_ = u.Origin()
		p := u.SearchParams()
		p.Sort()
	})
}
