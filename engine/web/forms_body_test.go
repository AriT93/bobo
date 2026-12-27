package web

import (
	"strings"
	"testing"
)

// A file input without a chosen file is submitted as browsers do.
func TestSubmitEmptyFile(t *testing.T) {
	p := open(t, nil, `<form method=post action=/t><input type=file name=f><input type=submit></form>`, options_{})
	p.settle()
	p.eval(`document.querySelector("form").requestSubmit()`)
	p.eval(`const f = document.querySelector("form"); f.enctype = "multipart/form-data"; f.requestSubmit()`)
	p.eval(`const g = document.querySelector("form"); g.method = "get"; g.requestSubmit()`)
	p.settle()
	p.h.mu.Lock()
	defer p.h.mu.Unlock()
	if len(p.h.nav) != 3 {
		t.Fatal(p.h.nav)
	}
	if got := p.h.nav[0].Body; got != "f=" {
		t.Errorf("urlencoded %q", got)
	}
	if got := p.h.nav[1].Body; !strings.Contains(got, `name="f"; filename=""`+"\r\nContent-Type: application/octet-stream\r\n\r\n\r\n") {
		t.Errorf("multipart %q", got)
	}
	if got := p.h.nav[2].URL; got != "https://a.test/t?f=" {
		t.Errorf("get %q", got)
	}
}
