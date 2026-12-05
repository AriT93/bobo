package pdf

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestConvert(t *testing.T) {
	for _, name := range []string{"pdfinfo", "pdftotext"} {
		if _, err := exec.LookPath(name); err != nil {
			t.Skipf("%s is unavailable", name)
		}
	}
	t.Setenv("BOBO_PDFTOTEXT", "")
	for _, tc := range []struct {
		name   string
		opts   Options
		want   []string
		absent string
	}{
		{"reflow", Options{}, []string{"<h2>Page 1</h2>", "<h2>Page 3</h2>", "An example with", `<a href="https://example.com/">https://example.com/</a>.`}, "exam-"},
		{"layout", Options{Layout: true}, []string{"<pre>An exam-\nple with ", "<h2>Page 3</h2>"}, "<p>An example"},
		{"range", Options{Pages: PageRange{First: 2, Last: 3}}, []string{"<h2>Page 2</h2>", "<h2>Page 3</h2>", "The second page"}, "<h2>Page 1</h2>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, err := os.Open("testdata/sample.pdf")
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			doc, err := Convert(context.Background(), f, tc.opts)
			if err != nil {
				t.Fatal(err)
			}
			if doc.Pages != 3 || doc.Title != "Fixture <PDF>" || doc.Author != "A & B" {
				t.Fatalf("unexpected metadata: %+v", doc)
			}
			for _, want := range append(tc.want, "<h1>Fixture &lt;PDF&gt;</h1>", "A &amp; B") {
				if !strings.Contains(doc.HTML, want) {
					t.Errorf("missing %q in %s", want, doc.HTML)
				}
			}
			if strings.Contains(doc.HTML, tc.absent) {
				t.Errorf("unexpected %q in %s", tc.absent, doc.HTML)
			}
		})
	}
}

func TestMissingPoppler(t *testing.T) {
	t.Setenv("BOBO_PDFTOTEXT", filepath.Join(t.TempDir(), "not-installed"))
	_, err := Convert(context.Background(), strings.NewReader(""), Options{})
	if err == nil || !strings.Contains(err.Error(), "poppler-utils") {
		t.Fatalf("expected dependency error, got %v", err)
	}
}

func TestConversionLimits(t *testing.T) {
	dir := t.TempDir()
	info := filepath.Join(dir, "pdfinfo")
	extractor := filepath.Join(dir, "pdftotext")
	if err := os.WriteFile(info, []byte("#!/bin/sh\nprintf 'Pages: 1\\n'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(extractor, []byte("#!/bin/sh\nexec /bin/sleep 10\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("BOBO_PDFTOTEXT", extractor)
	_, err := convert(context.Background(), strings.NewReader("1234"), Options{}, time.Second, 3)
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("expected size error, got %v", err)
	}
	_, err = convert(context.Background(), strings.NewReader("123"), Options{}, 100*time.Millisecond, 3)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline error, got %v", err)
	}
}

func TestRenderJoinsHyphenatedLineBreak(t *testing.T) {
	got := (Document{}).render("An exam-\nple\ncontinues.\n \nNext paragraph.\f", 1, 1, false)
	want := "<main><h2>Page 1</h2><p>An example continues.</p><p>Next paragraph.</p></main>"
	if got != want {
		t.Fatalf("rendered %q, want %q", got, want)
	}
}
