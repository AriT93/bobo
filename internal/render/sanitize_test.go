package render

import (
	"strings"
	"testing"
	"unicode"

	"golang.org/x/net/html"
)

const (
	osc52  = "\x1b]52;c;ZXZpbA==\x07"
	oscST  = "\x1b]0;title\x1b\\"
	csi    = "\x1b[2J\x1b[31m"
	c1csi  = "\u009b2J"
	bel    = "\a"
	c1osc  = "\u009d52;c;ZXZpbA==\u009c"
	evilIn = "a" + osc52 + "b" + oscST + "c" + csi + "d" + c1csi + "e" + bel + "f" + c1osc + "g\x00\x7f"
)

func TestSanitize(t *testing.T) {
	if got := Sanitize(evilIn); got != "abcdefg" {
		t.Errorf("got %q", got)
	}
	if got := Sanitize("a\tb\nc"); got != "a\tb\nc" {
		t.Errorf("tab/newline lost: %q", got)
	}
	if got := Sanitize("héllo ✓"); got != "héllo ✓" {
		t.Errorf("unicode changed: %q", got)
	}
}

func noControls(t *testing.T, name string, lines []string) {
	t.Helper()
	for _, l := range lines {
		for _, r := range l {
			if unicode.IsControl(r) && r != '\x1b' {
				t.Errorf("%s: control %U in %q", name, r, l)
			}
		}
		if strings.Contains(l, "52;c") || strings.Contains(l, "\x1b]") {
			t.Errorf("%s: OSC payload survived in %q", name, l)
		}
	}
}

func TestRenderSanitizesPageText(t *testing.T) {
	src := `<p>text` + osc52 + `more` + c1csi + `</p>` +
		`<pre>pre` + osc52 + "\n" + csi + `x` + bel + `</pre>` +
		`<h1>head` + oscST + `</h1>` +
		`<a href="/x">link` + osc52 + `</a>` +
		`<img alt="alt` + osc52 + `" src="">` +
		`<input placeholder="ph` + osc52 + `"><input type=submit value="val` + c1osc + `">`
	n, _ := html.Parse(strings.NewReader(src))
	for _, color := range []bool{false, true} {
		for _, org := range []bool{false, true} {
			d := Render(n, Options{Width: 80, Color: color, Org: org})
			if color {
				// Application styling may add ESC; none of the page's own may remain.
				for _, l := range d.Plain {
					if strings.ContainsRune(l, '\x1b') {
						t.Errorf("plain has ESC: %q", l)
					}
				}
				for _, l := range d.Lines {
					plain := stripSGR(l)
					if strings.ContainsAny(plain, "\x1b\x07\u009b\u009d") {
						t.Errorf("styled line has page control: %q", l)
					}
				}
			} else {
				noControls(t, "lines", d.Lines)
				for _, l := range d.Lines {
					if strings.ContainsRune(l, '\x1b') {
						t.Errorf("ESC in %q", l)
					}
				}
			}
			noControls(t, "plain", d.Plain)
			joined := strings.Join(d.Plain, "\n")
			for _, w := range []string{"textmore", "pre", "xhead", "alt", "ph", "val"} {
				if w != "xhead" && !strings.Contains(joined, w) {
					t.Errorf("missing %q in %q", w, joined)
				}
			}
			for _, l := range d.Links {
				if strings.ContainsAny(l.Text+l.URL, "\x1b\a") {
					t.Errorf("link: %#v", l)
				}
			}
		}
	}
}

func TestRenderSanitizesLinkURL(t *testing.T) {
	n, _ := html.Parse(strings.NewReader(`<a href="/p` + osc52 + `q">go</a>`))
	d := Render(n, Options{Width: 80})
	if len(d.Links) != 1 || strings.ContainsAny(d.Links[0].URL, "\x1b\a") || strings.Contains(d.Links[0].URL, "52;c") {
		t.Fatalf("%#v", d.Links)
	}
}

func TestImagePlaceholderLinesUntouched(t *testing.T) {
	n, _ := html.Parse(strings.NewReader(`<img src="http://x/a.png" alt="cat">`))
	kitty := "\x1b[38;2;0;0;1m\U0010eeee̅\x1b[39m"
	d := Render(n, Options{Width: 80, Image: func(string, int) ([]string, bool) { return []string{kitty}, true }})
	if len(d.Lines) != 1 || d.Lines[0] != kitty {
		t.Fatalf("kitty line altered: %q", d.Lines)
	}
}

// stripSGR removes bobo's own SGR styling so page-originated controls stand out.
func stripSGR(s string) string {
	var sb strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b && i+1 < len(s) && s[i+1] == '[' {
			j := i + 2
			for j < len(s) && (s[j] < '@' || s[j] > '~') {
				j++
			}
			if j < len(s) && s[j] == 'm' {
				i = j
				continue
			}
		}
		sb.WriteByte(s[i])
	}
	return sb.String()
}

func TestSanitizeRemovesBidiOverrides(t *testing.T) {
	for _, r := range []rune{0x202a, 0x202b, 0x202c, 0x202d, 0x202e, 0x2066, 0x2067, 0x2068, 0x2069} {
		if got := Sanitize("evil" + string(r) + "gpj.exe"); got != "evilgpj.exe" {
			t.Errorf("%U: %q", r, got)
		}
	}
	// Marks and joiners belong to ordinary text.
	for _, s := range []string{"a\u200eb", "\u05d0\u200f", "\U0001f469\u200d\U0001f4bb"} {
		if got := Sanitize(s); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
}
