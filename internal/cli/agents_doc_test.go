package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

// documentedExitCodes returns the codes in the table under "## Exit codes"
// in docs/agents.md.
func documentedExitCodes(t *testing.T) []int {
	t.Helper()
	raw, err := os.ReadFile(repoRoot + "/docs/agents.md")
	if err != nil {
		t.Fatal(err)
	}
	const heading = "## Exit codes\n"
	doc := string(raw)
	i := strings.Index(doc, heading)
	if i < 0 {
		t.Fatal("docs/agents.md has no Exit codes section")
	}
	section := doc[i+len(heading):]
	if j := strings.Index(section, "\n## "); j >= 0 {
		section = section[:j]
	}
	var codes []int
	for _, m := range regexp.MustCompile(`(?m)^\| (\d+) \|`).FindAllStringSubmatch(section, -1) {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatal(err)
		}
		codes = append(codes, n)
	}
	return codes
}

// TestAgentsDocExitCodes fails when the exit codes in docs/agents.md drift
// from the codes bobo returns. Each case runs the real code path for one code.
func TestAgentsDocExitCodes(t *testing.T) {
	cases := []struct {
		code int
		run  func(t *testing.T) error
	}{
		{0, func(t *testing.T) error { return runTest([]string{"-version"}) }},
		{2, func(t *testing.T) error { return runTest([]string{"-json", "example.org"}) }},
		{3, func(t *testing.T) error {
			path := filepath.Join(t.TempDir(), "page.html")
			if err := os.WriteFile(path, []byte("<html><title>T</title><body><p>Some page text.</p></body></html>"), 0o600); err != nil {
				t.Fatal(err)
			}
			args := []string{"-dump", "-no-serve", "-chrome", dumpChrome(t), "-timeout", "1s", "-wait-for", "#never", path}
			if os.Getuid() == 0 {
				args = append(args, "-no-sandbox")
			}
			return runTest(args)
		}},
		{4, func(t *testing.T) error {
			p, err := reader.Parse(`<html><head><title>x</title></head><body></body></html>`, "https://example.org/", "")
			if err != nil {
				t.Fatal(err)
			}
			_, err = renderDump(p, reader.Page, 80, dumpOpts{})
			return err
		}},
		{5, func(t *testing.T) error {
			p, err := reader.Parse(redditChallenge, "https://www.reddit.com/", "")
			if err != nil {
				t.Fatal(err)
			}
			_, err = renderDump(p, reader.Page, 80, dumpOpts{})
			return err
		}},
	}

	var covered []int
	for _, c := range cases {
		covered = append(covered, c.code)
	}
	documented := documentedExitCodes(t)
	slices.Sort(documented)
	slices.Sort(covered)
	if !slices.Equal(documented, covered) {
		t.Fatalf("docs/agents.md documents exit codes %v, but the test covers %v", documented, covered)
	}

	for _, c := range cases {
		t.Run(strconv.Itoa(c.code), func(t *testing.T) {
			if got := exitCode(c.run(t)); got != c.code {
				t.Errorf("exit code %d: program returned %d", c.code, got)
			}
		})
	}
}
