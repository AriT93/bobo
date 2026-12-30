package pdf

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
			for _, want := range tc.want {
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
	want := "PDF conversion requires Poppler"
	switch runtime.GOOS {
	case "linux":
		want += " (apt install poppler-utils)"
	case "darwin":
		want += " (brew install poppler)"
	}
	if !errors.Is(err, os.ErrNotExist) || !strings.Contains(err.Error(), want) {
		t.Fatalf("expected missing dependency error with %q, got %v", want, err)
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

func TestRunOutputLimitStopsProcess(t *testing.T) {
	tool := filepath.Join(t.TempDir(), "large-output")
	if err := os.WriteFile(tool, []byte("#!/bin/sh\nprintf '1234567890'\nsleep 10\n"), 0700); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err := run(context.Background(), tool, 3)
	if !errors.Is(err, ErrOutputTooLarge) {
		t.Fatalf("run error = %v, want ErrOutputTooLarge", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("process was not stopped at output limit: %v", elapsed)
	}
}

func TestRenderJoinsHyphenatedLineBreak(t *testing.T) {
	got := (Document{}).render("An exam-\nple\ncontinues.\n \nNext paragraph.\f", 1, 1, false)
	want := "<main><h2>Page 1</h2><p>An example continues.</p><p>Next paragraph.</p></main>"
	if got != want {
		t.Fatalf("rendered %q, want %q", got, want)
	}
}

func TestPageRangeError(t *testing.T) {
	for _, tc := range []struct {
		r    PageRange
		want string
	}{
		{PageRange{5, 5}, "invalid PDF page range 5: the PDF has 4 pages"},
		{PageRange{3, 6}, "invalid PDF page range 3-6: the PDF has 4 pages"},
	} {
		err := pageRangeError(tc.r, 4)
		if !errors.Is(err, ErrPageRange) || err.Error() != tc.want {
			t.Errorf("%v: got %v, want %q", tc.r, err, tc.want)
		}
	}
	if got := pageRangeError(PageRange{2, 2}, 1).Error(); got != "invalid PDF page range 2: the PDF has 1 page" {
		t.Errorf("one page: %q", got)
	}
}
