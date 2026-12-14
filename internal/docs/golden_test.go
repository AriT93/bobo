package docs_test

import (
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

var update = flag.Bool("update", false, "rewrite golden files")

func parseFixture(t *testing.T, rel string) *reader.Parsed {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("testdata", rel))
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(abs)
	if err != nil {
		t.Fatal(err)
	}
	base := &url.URL{Scheme: "file", Path: filepath.ToSlash(abs)}
	kind := docs.Detect(abs, "")
	htmlDoc, info, err := docs.Load(kind, body, base)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := reader.ParseDocument(htmlDoc, base.String(), info.Meta.Title, info)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

// Absolute testdata paths in links become TESTDATA.
func renderFixture(t *testing.T, parsed *reader.Parsed, mode reader.Mode, width int) string {
	t.Helper()
	res := parsed.Render(mode, width, false)
	for _, line := range res.Plain {
		if strings.ContainsRune(line, '\x1b') || (mode == reader.Reader && res.DocType != docs.Diff && ansi.StringWidth(line) > width) {
			t.Errorf("invalid line at width %d: %q", width, line)
		}
	}
	for _, link := range res.Links {
		if link.Line < 0 || !strings.Contains(res.Plain[link.Line], link.Text) && !strings.Contains(strings.Join(res.Plain, "\n"), fmt.Sprintf("[%d]", link.N)) {
			t.Errorf("link %d has no visible text or marker: %+v", link.N, link)
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "title: %s\nbyline: %s\nmode: %s\ndoc_type: %s\n\n", res.Title, res.Byline, res.Mode, res.DocType)
	for _, l := range res.Plain {
		if res.DocType == docs.Diff {
			l = strings.TrimRight(l, " ")
		}
		sb.WriteString(l + "\n")
	}
	sb.WriteString("\nLinks:\n")
	root, _ := filepath.Abs("testdata")
	for _, l := range res.Links {
		fmt.Fprintf(&sb, "[%d] %s\n", l.N, strings.ReplaceAll(l.URL, filepath.ToSlash(root), "TESTDATA"))
	}
	return sb.String()
}

func checkGolden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name)
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run go test -update)", err)
	}
	if got != string(want) {
		t.Errorf("%s differs; got:\n%s", name, got)
	}
}

func TestGoldenDocuments(t *testing.T) {
	for _, fixture := range []string{"sample.md", "vault/sample.org", "toml.md"} {
		t.Run(fixture, func(t *testing.T) {
			parsed := parseFixture(t, fixture)
			var snapshot strings.Builder
			for _, width := range []int{40, 80, 120} {
				fmt.Fprintf(&snapshot, "=== %d columns ===\n", width)
				snapshot.WriteString(renderFixture(t, parsed, reader.Reader, width))
			}
			checkGolden(t, filepath.Base(fixture)+".golden", snapshot.String())
		})
	}
}

func TestProseSampleDiffGolden(t *testing.T) {
	docs.SetDiffProse(true)
	t.Cleanup(func() { docs.SetDiffProse(true) })
	parsed := parseFixture(t, "prose-sample.diff")
	checkGolden(t, "prose-sample.golden", renderFixture(t, parsed, reader.Reader, 80))
}

func TestDocumentColorProfiles(t *testing.T) {
	for _, fixture := range []string{"sample.md", "vault/sample.org", "toml.md"} {
		t.Run(fixture, func(t *testing.T) {
			parsed := parseFixture(t, fixture)
			for _, profile := range []colorprofile.Profile{colorprofile.ASCII, colorprofile.ANSI, colorprofile.ANSI256, colorprofile.TrueColor} {
				t.Run(profile.String(), func(t *testing.T) {
					res := parsed.RenderView(reader.Reader, 40, 80, nil, profile)
					for i, line := range res.Lines {
						if got := ansi.Strip(line); got != res.Plain[i] {
							t.Errorf("styled line differs: %q, want %q", got, res.Plain[i])
						}
					}
					for i, line := range res.Plain {
						if !strings.Contains(line, "fmt.Println") && !strings.Contains(line, "print(\"hello") && !strings.Contains(line, "raw content") {
							continue
						}
						got := res.Lines[i]
						switch {
						case profile == colorprofile.ASCII || fixture == "toml.md":
							// The frame may have styling. The code itself is plain.
							if !strings.Contains(got, strings.TrimSpace(strings.Trim(line, "│"))) {
								t.Errorf("plain code missing in %q", got)
							}
						case profile == colorprofile.ANSI256:
							if !strings.Contains(got, "\x1b[38;5;") {
								t.Errorf("missing 256-color syntax in %q", got)
							}
						case profile == colorprofile.TrueColor:
							if !strings.Contains(got, "\x1b[38;2;") {
								t.Errorf("missing truecolor syntax in %q", got)
							}
						}
					}
				})
			}
		})
	}
}

func TestSourceView(t *testing.T) {
	got := renderFixture(t, parseFixture(t, "sample.md"), reader.Page, 80)
	if !strings.Contains(got, "mode: page") || !strings.Contains(got, "title: \"Sample Notes\"") || !strings.Contains(got, "| alpha | 1 | A long") {
		t.Errorf("source view:\n%s", got)
	}
}
