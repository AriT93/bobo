package engine

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestOriginPatterns(t *testing.T) {
	for _, c := range []struct {
		pattern, origin string
		want            bool
	}{
		{"https://*.okta.com", "https://acme.okta.com", true},
		{"https://*.okta.com", "https://a.b.okta.com", true},
		{"https://*.okta.com", "https://okta.com", false},
		{"https://*.okta.com", "https://evilokta.com", false},
		{"https://*.okta.com", "http://acme.okta.com", false},
		{"https://*.okta.com", "https://acme.okta.com:8443", false},
		{"https://login.example.com", "https://login.example.com:443", true},
		{"https://login.example.com", "https://x.login.example.com", false},
		{"http://127.0.0.1:9000", "http://127.0.0.1:9000", true},
	} {
		if got := MatchOrigin(c.pattern, c.origin); got != c.want {
			t.Errorf("MatchOrigin(%q, %q) = %v", c.pattern, c.origin, got)
		}
	}
	for p, ok := range map[string]bool{
		"https://*.okta.com": true, "https://sso.example.com": true, "http://localhost:8080": true,
		"okta.com": false, "https://okta.com/path": false, "ftp://x.com": false, "https://*": false, "https://a.*.com": false,
	} {
		if err := ValidOriginPattern(p); (err == nil) != ok {
			t.Errorf("ValidOriginPattern(%q) = %v", p, err)
		}
	}
}

func TestAppLinkLabel(t *testing.T) {
	for raw, want := range map[string]string{
		"com-okta-authenticator:/deviceChallenge?x=1":         "com-okta-authenticator:/deviceChallenge",
		"okta-verify://login.example.com/path?token=abc#frag": "okta-verify://login.example.com",
		"msauth:" + strings.Repeat("a", 60) + "?code=1":       "msauth:" + strings.Repeat("a", 40),
		"x-app:bad\x1b[31mtext":                               "x-app:bad[31mtext",
	} {
		if got := AppLinkLabel(raw); got != want {
			t.Errorf("AppLinkLabel(%q) = %q, want %q", raw, got, want)
		}
	}
}

func TestRegistryLookup(t *testing.T) {
	r := Registry{{Name: "chrome"}, {Name: "alpha"}}
	if b, err := r.Lookup("chrome"); err != nil || b.Name != "chrome" {
		t.Fatalf("Lookup(chrome) = %q, %v", b.Name, err)
	}
	_, err := r.Lookup("netscape")
	if err == nil || err.Error() != `unknown engine "netscape"; valid engines: alpha, chrome` {
		t.Fatalf("error %v", err)
	}
}

// Only the chrome backend and test helpers may import the DevTools packages,
// and only the CLI's registry may import the backend.
func TestChromeStaysBehindTheInterface(t *testing.T) {
	const root = "../.."
	files := 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if rel != "." && strings.HasPrefix(d.Name(), ".") || d.Name() == "testdata" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(rel, ".go") {
			return nil
		}
		files++
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		dir := strings.TrimSuffix(rel, "/"+d.Name())
		for _, spec := range f.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				return err
			}
			devtools := strings.HasPrefix(name, "github.com/chromedp/")
			if devtools && dir != "internal/browser" && dir != "internal/chrometest" && dir != "internal/idptest" {
				t.Errorf("%s imports %s", rel, name)
			}
			if name == "github.com/AriT93/bobo/internal/browser" && rel != "internal/cli/engines.go" && !strings.HasSuffix(rel, "_test.go") {
				t.Errorf("%s imports the chrome backend", rel)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 100 {
		t.Fatalf("checked only %d files", files)
	}
}
