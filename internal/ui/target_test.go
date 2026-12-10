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
	subdir := filepath.Join(dir, "docs")
	if err := os.Mkdir(subdir, 0700); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ in, want string }{
		{"view-source:example.org/x", "view-source:https://example.org/x"},
		{"  ", ""}, {" https://example.org/a?q=x ", "https://example.org/a?q=x"},
		{"http://localhost:8080/x", "http://localhost:8080/x"},
		{"example.org/path", "https://example.org/path"}, {"localhost:8080", "https://localhost:8080"},
		{"127.0.0.1:8080/x", "https://127.0.0.1:8080/x"},
		{"about:blank", "about:blank"}, {"data:text/html,hi", "data:text/html,hi"}, {"file:///tmp/a", "file:///tmp/a"},
		{"man:ls", "man:ls"}, {"man:printf(3)", "man:printf(3)"},
		{"git:HEAD", "git:HEAD"}, {"git:HEAD~3..HEAD", "git:HEAD~3..HEAD"}, {"git:log/internal/docs/man.go", "git:log/internal/docs/man.go"}, {"git:diff", "git:diff"},
		{"two search words", "https://html.duckduckgo.com/html/?q=two+search+words"}, {"missing", "https://html.duckduckgo.com/html/?q=missing"},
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
	for in, want := range map[string]string{
		".":           (&url.URL{Scheme: "file", Path: dir}).String(),
		"..":          (&url.URL{Scheme: "file", Path: filepath.Dir(dir)}).String(),
		"./docs":      (&url.URL{Scheme: "file", Path: subdir}).String(),
		"docs":        (&url.URL{Scheme: "file", Path: subdir}).String(),
		"a file.html": (&url.URL{Scheme: "file", Path: file}).String(),
		"absent":      "https://html.duckduckgo.com/html/?q=absent",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNormalizeCustomEngine(t *testing.T) {
	if err := SetSearchEngine("https://search.example.org/search?q=%s&safe=1"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { searchEngine = SearchURL })
	for _, tt := range []struct{ in, want string }{
		{"two words", "https://search.example.org/search?q=two+words&safe=1"},
		{"a&b=c/d", "https://search.example.org/search?q=a%26b%3Dc%2Fd&safe=1"},
		{"example.org", "https://example.org"},
	} {
		if got := Normalize(tt.in); got != tt.want {
			t.Errorf("Normalize(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestValidateSearchEngine(t *testing.T) {
	for _, good := range []string{
		SearchURL,
		"https://search.example.org/?q=%s",
		"http://localhost:8888/search?q=%s",
		"https://search.brave.com/search?q=%s&source=web",
	} {
		if err := ValidateSearchEngine(good); err != nil {
			t.Errorf("ValidateSearchEngine(%q) = %v, want nil", good, err)
		}
	}
	for _, bad := range []string{
		"", "https://example.org/", "https://example.org/?q=%s&r=%s",
		"ftp://example.org/?q=%s", "javascript:alert(%s)", "file:///%s",
		"https:///?q=%s", "/search?q=%s", "example.org/?q=%s",
	} {
		if err := ValidateSearchEngine(bad); err == nil {
			t.Errorf("ValidateSearchEngine(%q) = nil, want error", bad)
		}
	}
}

func TestSetSearchEngineRejectsInvalid(t *testing.T) {
	before := searchEngine
	if err := SetSearchEngine("https://example.org/?q="); err == nil {
		t.Fatal("want error for template without a placeholder")
	}
	if searchEngine != before {
		t.Fatalf("invalid template changed engine to %q", searchEngine)
	}
}
