package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// userDocs are the files that document flags for readers.
var userDocs = []string{"docs/guide.md", "docs/agents.md", "docs/config.md", "docs/keys.md"}

func readDoc(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot, path))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// manText is the man page with roff's escaped hyphens unescaped.
func manText(t *testing.T) string {
	return strings.ReplaceAll(readDoc(t, "packaging/deb/bobo.1"), `\-`, "-")
}

// mentions reports whether text names flag as a whole word, so -page does
// not count as -pages.
func mentions(text, flag string) bool {
	return regexp.MustCompile(`(^|[^\w-])-` + regexp.QuoteMeta(flag) + `($|[^\w-])`).MatchString(text)
}

// TestFlagsDocumented fails when a flag printed by -help is missing from
// the man page or from every doc under docs/.
func TestFlagsDocumented(t *testing.T) {
	_, usage, err := runCapture(t, "-help")
	if err != nil {
		t.Fatal(err)
	}
	var flags []string
	for _, m := range regexp.MustCompile(`(?m)^  -([\w-]+)`).FindAllStringSubmatch(usage, -1) {
		flags = append(flags, m[1])
	}
	if len(flags) < 30 {
		t.Fatalf("parsed only %d flags from -help: %q", len(flags), usage)
	}
	man := manText(t)
	var docs []string
	for _, p := range userDocs {
		docs = append(docs, readDoc(t, p))
	}
	for _, f := range flags {
		if !mentions(man, f) {
			t.Errorf("-%s is missing from packaging/deb/bobo.1", f)
		}
		if !slices.ContainsFunc(docs, func(d string) bool { return mentions(d, f) }) {
			t.Errorf("-%s is missing from %v", f, userDocs)
		}
	}
}

// TestEnvDocumented fails when a BOBO_ variable that the program reads is
// missing from the man page or docs/config.md.
func TestEnvDocumented(t *testing.T) {
	var files []string
	for _, pattern := range []string{"cmd/*/*.go", "internal/*/*.go"} {
		matches, err := filepath.Glob(filepath.Join(repoRoot, pattern))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, matches...)
	}
	envName := regexp.MustCompile(`"(BOBO_[A-Z_]+)[="]`)
	vars := map[string]bool{}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || filepath.Base(filepath.Dir(f)) == "chrometest" {
			continue
		}
		source, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range envName.FindAllStringSubmatch(string(source), -1) {
			vars[m[1]] = true
		}
	}
	if len(vars) < 15 {
		t.Fatalf("found only %d BOBO_ variables in the code", len(vars))
	}
	man, cfg := manText(t), readDoc(t, "docs/config.md")
	for v := range vars {
		if !strings.Contains(man, v) {
			t.Errorf("%s is missing from packaging/deb/bobo.1", v)
		}
		if !strings.Contains(cfg, v) {
			t.Errorf("%s is missing from docs/config.md", v)
		}
	}
}

// TestDoEscapeDocumented checks that -help and the man page say how to
// put a ";" in a -do value.
func TestDoEscapeDocumented(t *testing.T) {
	_, usage, err := runCapture(t, "-help")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(usage, `\;`) {
		t.Error(`-help does not say that \; is a literal ";" in -do`)
	}
	// roff writes a backslash as \e.
	if !strings.Contains(manText(t), `\e;`) {
		t.Error(`packaging/deb/bobo.1 does not say that \; is a literal ";" in -do`)
	}
}
