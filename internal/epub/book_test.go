package epub

import (
	"archive/zip"
	"bytes"
	"strings"
	"testing"

	"github.com/AriT93/bobo/internal/docs"
)

func fixture(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for name, data := range files {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Store})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func bookFiles(extra string) map[string]string {
	return map[string]string{
		"META-INF/container.xml": `<container><rootfiles><rootfile full-path="OPS/book.opf"/></rootfiles></container>`,
		"OPS/book.opf": `<package xmlns:dc="urn:dc"><metadata><dc:title>Sea &amp; Sky</dc:title><dc:creator>Ada</dc:creator><dc:language>en</dc:language></metadata><manifest>
 <item id="two" href="text/two.xhtml"/><item id="one" href="one.xhtml"/>
 <item id="bad" href="../../escape.xhtml"/><item id="abs" href="/abs.xhtml"/>
 <item id="font" href="font.otf" media-type="font/otf"/>` + extra + `</manifest>
 <spine toc="ncx"><itemref idref="one"/><itemref idref="bad"/><itemref idref="abs"/><itemref idref="missing"/><itemref idref="two"/></spine></package>`,
		"OPS/one.xhtml":      `<html><body><h2 id="note">First</h2><a href="text/two.xhtml#note">Next</a><img src="pic.png" onload="bad()"/><svg><image xlink:href="pic.png"/></svg><img src="https://remote.invalid/test.png" alt="Remote"/><form>secret</form><iframe>secret</iframe><style>secret</style><script>secret</script></body></html>`,
		"OPS/text/two.xhtml": `<html><body><p id="note">Second</p><a href="#note">Here</a></body></html>`,
		"OPS/pic.png":        "abc",
		"escape.xhtml":       "forbidden",
	}
}

func TestContents(t *testing.T) {
	const ncx = `<item id="ncx" href="toc.ncx" media-type="application/x-dtbncx+xml"/>`
	for _, tc := range []struct{ extra, label string }{
		{ncx + `<item id="nav" properties="nav" href="nav.xhtml"/>`, "Nav"},
		{ncx, "NCX"},
		{"", "two.xhtml"},
	} {
		files := bookFiles(tc.extra)
		files["OPS/toc.ncx"] = `<ncx><navMap><navPoint><navLabel><text>NCX</text></navLabel><content src="text/two.xhtml"/></navPoint></navMap></ncx>`
		files["OPS/nav.xhtml"] = `<nav epub:type="toc"><ol><li><a href="text/two.xhtml#note">Nav</a></li></ol></nav>`
		out, m, err := docs.Convert(docs.EPUB, fixture(t, files), nil)
		if err != nil || m.Title != "Sea & Sky" || m.Byline != "Ada" || m.Language != "en" || m.Chapters != 2 {
			t.Fatal(m, err)
		}
		for _, want := range []string{`<h2 data-chapter="true">` + tc.label + "</h2>", `id="chapter-1-note"`, `id="chapter-5-note"`, `href="#chapter-5-note"`, "missing or unsafe", "Sea &amp; Sky"} {
			if !strings.Contains(out, want) {
				t.Errorf("missing %q in %s", want, out)
			}
		}
		if strings.Count(out, "data:image/png;base64,YWJj") != 2 || strings.Contains(out, "secret") || strings.Contains(out, "remote.invalid") || strings.Contains(out, "onload") || strings.Contains(out, "forbidden") || strings.Index(out, "First") > strings.Index(out, "Second") {
			t.Fatal(out)
		}
	}
}

func TestEncryption(t *testing.T) {
	files := bookFiles("")
	for _, name := range []string{"font.otf", "one.xhtml"} {
		files["META-INF/encryption.xml"] = `<encryption><EncryptedData><EncryptionMethod Algorithm="http://www.idpf.org/2008/embedding"/><CipherData><CipherReference URI="OPS/` + name + `"/></CipherData></EncryptedData></encryption>`
		_, _, err := docs.Convert(docs.EPUB, fixture(t, files), nil)
		if name == "font.otf" && err != nil || name == "one.xhtml" && (err == nil || err.Error() != "encrypted EPUB (DRM) is not supported") {
			t.Fatal(name, err)
		}
	}
}

func TestCompressionLimit(t *testing.T) {
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	w, err := z.Create("bomb")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Write(make([]byte, 1<<20)); err != nil {
		t.Fatal(err)
	}
	if err = z.Close(); err != nil {
		t.Fatal(err)
	}
	if _, _, err = docs.Convert(docs.EPUB, buf.Bytes(), nil); err == nil || !strings.Contains(err.Error(), "compression") {
		t.Fatal(err)
	}
}

func TestOversizeImage(t *testing.T) {
	files := bookFiles("")
	files["OPS/pic.png"] = strings.Repeat("a", 10<<20+1)
	files["OPS/one.xhtml"] = `<img src="pic.png" alt="Map"/>`
	out, _, err := docs.Convert(docs.EPUB, fixture(t, files), nil)
	if err != nil || !strings.Contains(out, "Map (image too large)") {
		t.Fatal(err, out)
	}
}

func TestFileLabel(t *testing.T) {
	for in, want := range map[string]string{"OEBPS/cover.xhtml": "Cover", "text/ch_02.html": "Ch 02", "x/.html": "Chapter 3"} {
		if got := fileLabel(in, 3); got != want {
			t.Errorf("fileLabel(%q) = %q, want %q", in, got, want)
		}
	}
}
