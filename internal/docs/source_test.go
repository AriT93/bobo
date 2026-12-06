package docs

import (
	"errors"
	"net/url"
	"strings"
	"testing"
)

func TestConvertSource(t *testing.T) {
	u, _ := url.Parse("file:///src/main.go")
	html, info, err := Load(Source, []byte("package main\n\nfunc main() { _ = 1 < 2 }\n"), u)
	if err != nil {
		t.Fatal(err)
	}
	if info.Meta.Title != "main.go" || info.Source == "" {
		t.Errorf("meta = %+v, source %q", info.Meta, info.Source)
	}
	for _, want := range []string{`<pre class="bobo-source" data-lang="Go">`, `class="language-go"`, "1 &lt; 2"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
}

func TestConvertSourceFallsBackToContent(t *testing.T) {
	u, _ := url.Parse("https://e.com/run")
	html, _, err := Load(Source, []byte("#!/bin/bash\necho hi\n"), u)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(html, `data-lang="Bash"`) {
		t.Errorf("want Bash from the shebang:\n%s", html)
	}
}

func TestConvertSourceBinary(t *testing.T) {
	u, _ := url.Parse("file:///src/a.go")
	if _, _, err := Load(Source, []byte("pack\x00age"), u); !errors.Is(err, ErrBinary) {
		t.Errorf("err = %v, want ErrBinary", err)
	}
}
