package docs

import (
	"errors"
	"net/url"
	"testing"
)

func TestDetect(t *testing.T) {
	cases := []struct {
		url, mime string
		want      Kind
	}{
		{"/home/a/notes/x.org", "", Org},
		{"/home/a/README.md", "", Markdown},
		{"a.MARKDOWN", "", Markdown},
		{"a.mdown", "", Markdown},
		{"file:///tmp/a.md", "", Markdown},
		{"file:///tmp/a.html", "", HTML},
		{"https://e.com/a.md", "text/plain; charset=utf-8", Markdown},
		{"https://e.com/a.org", "text/plain", Org},
		{"https://e.com/a.md?x=1#y", "text/plain", Markdown},
		{"https://e.com/a.txt", "text/plain", HTML},
		{"https://e.com/x", "text/markdown", Markdown},
		{"https://e.com/x", "text/x-markdown", Markdown},
		{"https://e.com/x", "text/x-org", Org},
		{"https://e.com/x", "text/org", Org},
		{"https://e.com/x", "application/pdf", PDF},
		{"https://e.com/x.pdf", "application/octet-stream", PDF},
		{"https://github.com/a/b/blob/main/README.md", "text/html; charset=utf-8", HTML},
		{"https://e.com/", "", HTML},
		{`C:\notes\a.org`, "", Org},
	}
	for _, c := range cases {
		if got := Detect(c.url, c.mime); got != c.want {
			t.Errorf("Detect(%q, %q) = %v, want %v", c.url, c.mime, got, c.want)
		}
	}
}

func TestKindString(t *testing.T) {
	for k, want := range map[Kind]string{HTML: "html", Markdown: "markdown", Org: "org", PDF: "pdf"} {
		if k.String() != want {
			t.Errorf("%d: %q", k, k.String())
		}
	}
}

func TestRegistry(t *testing.T) {
	const k = Kind(99)
	if Registered(k) {
		t.Fatal("registered before Register")
	}
	if _, _, err := Convert(k, nil, nil); !errors.Is(err, ErrNoConverter) {
		t.Fatalf("err = %v", err)
	}
	Register(k, func(b []byte, base *url.URL) (string, Meta, error) {
		return "<p>" + string(b) + "</p>", Meta{Title: "t"}, nil
	})
	html, meta, err := Convert(k, []byte("hi"), nil)
	if err != nil || html != "<p>hi</p>" || meta.Title != "t" {
		t.Fatalf("%q %+v %v", html, meta, err)
	}
}
