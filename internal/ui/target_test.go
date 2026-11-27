package ui

import (
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestNormalize(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "a file.html")
	if err := os.WriteFile(file, []byte("hello"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", dir)
	for _, tt := range []struct{ in, want string }{
		{"  ", ""}, {" https://example.org/a?q=x ", "https://example.org/a?q=x"},
		{"http://localhost:8080/x", "http://localhost:8080/x"},
		{"example.org/path", "https://example.org/path"}, {"localhost:8080", "https://localhost:8080"},
		{"127.0.0.1:8080/x", "https://127.0.0.1:8080/x"},
		{"about:blank", "about:blank"}, {"data:text/html,hi", "data:text/html,hi"}, {"file:///tmp/a", "file:///tmp/a"},
		{"two search words", SearchURL + "two+search+words"}, {"missing", SearchURL + "missing"},
		{file, (&url.URL{Scheme: "file", Path: file}).String()}, {"~/a file.html", (&url.URL{Scheme: "file", Path: file}).String()},
	} {
		t.Run(tt.in, func(t *testing.T) {
			if got := Normalize(tt.in); got != tt.want {
				t.Errorf("got %q want %q", got, tt.want)
			}
		})
	}
	t.Chdir(dir)
	if got := Normalize("a file.html"); got != (&url.URL{Scheme: "file", Path: file}).String() {
		t.Fatal(got)
	}
	if got := Normalize("."); got != SearchURL+"." {
		t.Fatal(got)
	}
}
