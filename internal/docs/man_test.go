package docs

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestManKeysCoverKeyReference(t *testing.T) {
	root := filepath.Join("..", "..")
	doc, err := os.ReadFile(filepath.Join(root, "docs", "keys.md"))
	if err != nil {
		t.Fatal(err)
	}
	man, err := os.ReadFile(filepath.Join(root, "packaging", "deb", "bobo.1"))
	if err != nil {
		t.Fatal(err)
	}
	section := string(man)
	a := strings.Index(section, ".SH KEYS\n")
	if a < 0 {
		t.Fatal("missing .SH KEYS")
	}
	section = section[a+len(".SH KEYS\n"):]
	if b := strings.Index(section, ".SH "); b >= 0 {
		section = section[:b]
	}
	code := regexp.MustCompile("`([^`]+)`")
	cells := func(line string) []string {
		var fields []string
		var cell strings.Builder
		escaped := false
		for _, r := range line[1:] {
			if r == '|' && !escaped {
				fields = append(fields, strings.TrimSpace(cell.String()))
				cell.Reset()
			} else {
				cell.WriteRune(r)
			}
			if r == '\\' && !escaped {
				escaped = true
			} else {
				escaped = false
			}
		}
		return fields
	}
	var want []string
	for _, line := range strings.Split(string(doc), "\n") {
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cols := cells(line)
		if len(cols) < 2 {
			continue
		}
		matches := code.FindAllStringSubmatch(cols[0], -1)
		if len(matches) == 0 {
			continue
		}
		var keys []string
		for _, m := range matches {
			keys = append(keys, m[1])
		}
		var tag []string
		for _, key := range keys {
			if key == "." {
				tag = append(tag, ".\\&")
				continue
			}
			key = strings.ReplaceAll(key, "\\", "\\e")
			tag = append(tag, strings.ReplaceAll(key, "-", "\\-"))
		}
		want = append(want, ".B "+strings.Join(tag, ", "))
	}
	var got []string
	pending := false
	for _, line := range strings.Split(section, "\n") {
		if line == ".TP" {
			pending = true
			continue
		}
		if pending {
			if strings.HasPrefix(line, ".B ") {
				got = append(got, line)
				pending = false
				continue
			}
			t.Errorf(".TP is not followed by a .B key line: %q", line)
			pending = false
		}
	}
	if strings.Contains(section, "`") {
		t.Error("KEYS section contains literal backticks")
	}
	if len(got) != len(want) {
		t.Fatalf("found %d KEYS entries, want %d rows", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("KEYS entry %d = %q, want %q", i+1, got[i], want[i])
		}
	}
}

const lsRoff = `.Dd March 1, 2024
.Dt LS 1
.Os
.Sh NAME
.Nm ls
.Nd list directory contents
.Sh SYNOPSIS
.Nm
.Op Fl l
.Sh DESCRIPTION
Uses
.Xr ctype 3 .
`

func TestManDetect(t *testing.T) {
	for in, want := range map[string]Kind{
		"/usr/share/man/man1/ls.1":    Man,
		"/usr/share/man/man1/ls.1.gz": Man,
		"file:///man/man3/printf.3p":  Man,
		"/usr/share/man/mann/after.n": Man,
		"https://e.com/docs/tool.man": Man,
		"/tmp/main.go":                Source,
		"/tmp/archive.gz":             HTML,
		"/tmp/1":                      HTML,
		"/tmp/v1.10":                  HTML,
	} {
		if got := ByExtension(in); got != want {
			t.Errorf("ByExtension(%q) = %s, want %s", in, got, want)
		}
	}
	if got := Detect("https://e.com/x", "application/x-troff-man"); got != Man {
		t.Errorf("Detect troff MIME = %s", got)
	}
	if Man.String() != "man" || !HasSource(Man) {
		t.Errorf("Man.String() = %q, HasSource = %v", Man, HasSource(Man))
	}
}

func TestParseManURL(t *testing.T) {
	for in, want := range map[string][2]string{
		"man:ls":            {"ls", ""},
		"man:printf(3)":     {"printf", "3"},
		"man:printf%283%29": {"printf", "3"},
		"MAN:git-add(1)":    {"git-add", "1"},
		"man:ld.so(8)":      {"ld.so", "8"},
	} {
		name, sec, ok := ParseManURL(in)
		if !ok || name != want[0] || sec != want[1] {
			t.Errorf("ParseManURL(%q) = %q %q %v, want %q %q", in, name, sec, ok, want[0], want[1])
		}
	}
	for _, in := range []string{"man:", "man:-k", "man:a b", "man:1/ls", "man:ls(1", "file:///ls.1", "man://host/ls"} {
		if _, _, ok := ParseManURL(in); ok {
			t.Errorf("ParseManURL(%q) accepted", in)
		}
	}
}

func TestManTitle(t *testing.T) {
	for in, want := range map[string]string{
		lsRoff:                          "ls(1)",
		".TH GIT-ADD 1 2024\n":          "git-add(1)",
		".TH \"curl\" \"1\" \"2024\"\n": "curl(1)",
		".TH MixedCase 3pm\n":           "MixedCase(3pm)",
		"no title\n":                    "",
	} {
		if got := manTitle([]byte(in)); got != want {
			t.Errorf("manTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCleanMandoc(t *testing.T) {
	in := `<div class="head" role="doc-pageheader"><span>LS(1)</span></div>
<h2 class="Sh" id="NAME"><a class="permalink" href="#NAME">NAME</a></h2>
<table class="Nm">
  <tr>
    <td><code class="Nm">ls</code></td>
    <td>[<code class="Fl">-l</code>]</td>
  </tr>
</table>
<p>See <b>git-add</b>(1) and <a class="Xr" href="man:ctype(3)"><b>x</b>(3)</a>.</p>
<pre>a
<br/>
b</pre>
<div class="foot"><span>March 1, 2024</span></div>`
	got := cleanMandoc(in)
	for _, want := range []string{
		`<h2 class="Sh" id="NAME">NAME</h2>`,
		`<p class="Nm"><code class="Nm">ls</code> [<code class="Fl">-l</code>]</p>`,
		`<a class="Xr" href="man:git-add(1)"><b>git-add</b>(1)</a>`,
		`<a class="Xr" href="man:ctype(3)"><b>x</b>(3)</a>`,
		"<pre>a\nb</pre>",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("cleanMandoc lacks %q:\n%s", want, got)
		}
	}
	for _, gone := range []string{"permalink", `class="head"`, `class="foot"`, "<table", `href="man:x(3)"`} {
		if strings.Contains(got, gone) {
			t.Errorf("cleanMandoc kept %q:\n%s", gone, got)
		}
	}
}

func TestManBodyGzip(t *testing.T) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte(lsRoff))
	zw.Close()
	got, err := ManBody(buf.Bytes())
	if err != nil || string(got) != lsRoff {
		t.Fatalf("ManBody = %q, %v", got, err)
	}
	if got, _ := ManBody([]byte(lsRoff)); string(got) != lsRoff {
		t.Errorf("plain body changed: %q", got)
	}
}

func TestConvertManWithMandoc(t *testing.T) {
	if _, err := exec.LookPath("mandoc"); err != nil {
		t.Skip("mandoc not installed")
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	zw.Write([]byte(lsRoff))
	zw.Close()
	u, _ := url.Parse("file:///usr/share/man/man1/ls.1.gz")
	html, info, err := Load(Man, buf.Bytes(), u)
	if err != nil {
		t.Fatal(err)
	}
	if info.Kind != Man || info.Meta.Title != "ls(1)" || info.Source != lsRoff {
		t.Errorf("info = %+v", info)
	}
	for _, want := range []string{`id="NAME"`, `href="man:ctype(3)"`, "list directory contents"} {
		if !strings.Contains(html, want) {
			t.Errorf("html lacks %q:\n%s", want, html)
		}
	}
}

func TestConvertManNoFormatter(t *testing.T) {
	old := manLookPath
	manLookPath = func(string) (string, error) { return "", exec.ErrNotFound }
	defer func() { manLookPath = old }()
	if _, _, err := Load(Man, []byte(lsRoff), nil); !errors.Is(err, ErrNoManFormatter) {
		t.Errorf("err = %v, want ErrNoManFormatter", err)
	}
	if _, _, err := Load(Man, []byte(".TH A 1\n\x00"), nil); !errors.Is(err, ErrBinary) {
		t.Errorf("binary err = %v, want ErrBinary", err)
	}
}

func TestFindManPage(t *testing.T) {
	old := manPathCommand
	defer func() { manPathCommand = old }()
	var got []string
	manPathCommand = func(_ context.Context, args ...string) ([]byte, error) {
		got = args
		return []byte("/usr/share/man/man3/printf.3\n/other\n"), nil
	}
	p, err := FindManPage(context.Background(), "printf", "3")
	if err != nil || p != "/usr/share/man/man3/printf.3" || strings.Join(got, " ") != "-w 3 printf" {
		t.Errorf("FindManPage = %q, %v; args %q", p, err, got)
	}
	manPathCommand = func(context.Context, ...string) ([]byte, error) { return nil, errors.New("exit status 1") }
	if _, err := FindManPage(context.Background(), "nosuch", ""); err == nil || err.Error() != "no manual entry for nosuch" {
		t.Errorf("missing page err = %v", err)
	}
}

func TestFindManPageOrBuiltin(t *testing.T) {
	old := manPathCommand
	defer func() { manPathCommand = old }()
	manPathCommand = func(context.Context, ...string) ([]byte, error) { return nil, errors.New("missing") }
	_, body, builtIn, err := FindManPageOrBuiltin(context.Background(), "bobo", "1")
	if err != nil || !builtIn || len(body) == 0 {
		t.Fatalf("fallback = %d bytes, %v, %v", len(body), builtIn, err)
	}
	if _, _, _, err := FindManPageOrBuiltin(context.Background(), "other", ""); err == nil {
		t.Fatal("other page unexpectedly fell back")
	}
}
