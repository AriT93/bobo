// Package pdf converts PDF text and metadata to HTML using Poppler.
package pdf

import (
	"context"
	"errors"
	"fmt"
	"github.com/AriT93/bobo/internal/procenv"
	"html"
	"io"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const MaxBytes = 100 << 20
const maxTextOutput = 64 << 20
const maxInfoOutput = 1 << 20

var (
	ErrTooLarge       = errors.New("PDF exceeds the 100 MiB size limit")
	ErrOutputTooLarge = errors.New("PDF tool output exceeds its size limit")
	ErrPageRange      = errors.New("invalid PDF page range")
)

type PageRange struct {
	First int
	Last  int
}

// ParsePageRange accepts an inclusive range, or a single positive page number.
func ParsePageRange(value string) (PageRange, error) {
	start, end, ranged := strings.Cut(value, "-")
	if !ranged {
		end = start
	}
	first, firstErr := strconv.Atoi(start)
	last, lastErr := strconv.Atoi(end)
	if firstErr != nil || lastErr != nil || first < 1 || last < first {
		return PageRange{}, fmt.Errorf("%w %q (use N or N-M)", ErrPageRange, value)
	}
	return PageRange{First: first, Last: last}, nil
}

type Options struct {
	Layout bool
	Pages  PageRange
	ToText *string // nil uses BOBO_PDFTOTEXT from the environment
}

type Document struct {
	Title  string
	Author string
	Pages  int
	HTML   string
}

func Convert(ctx context.Context, input io.Reader, opts Options) (Document, error) {
	return convert(ctx, input, opts, 30*time.Second, MaxBytes)
}

func convert(ctx context.Context, input io.Reader, opts Options, timeout time.Duration, limit int64) (Document, error) {
	extractor := os.Getenv("BOBO_PDFTOTEXT")
	if opts.ToText != nil {
		extractor = *opts.ToText
	}
	if extractor == "" {
		extractor = "pdftotext"
	}
	extractor, err := findTool(extractor)
	if err != nil {
		return Document{}, err
	}
	info, err := findTool("pdfinfo")
	if err != nil {
		return Document{}, err
	}

	file, err := os.CreateTemp("", "bobo-*.pdf")
	if err != nil {
		return Document{}, err
	}
	defer os.Remove(file.Name())
	n, copyErr := io.Copy(file, io.LimitReader(input, limit+1))
	closeErr := file.Close()
	if n > limit {
		return Document{}, ErrTooLarge
	}
	if err := errors.Join(copyErr, closeErr); err != nil {
		return Document{}, fmt.Errorf("copy PDF: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	metadata, err := run(ctx, info, maxInfoOutput, "-enc", "UTF-8", file.Name())
	if err != nil {
		return Document{}, err
	}
	doc := parseInfo(metadata)
	if doc.Pages < 1 {
		return Document{}, errors.New("pdfinfo did not report a valid page count")
	}
	pages := opts.Pages
	if pages == (PageRange{}) {
		pages = PageRange{First: 1, Last: doc.Pages}
	}
	if pages.First < 1 || pages.Last < pages.First || pages.Last > doc.Pages {
		return Document{}, pageRangeError(pages, doc.Pages)
	}
	args := []string{"-enc", "UTF-8", "-f", strconv.Itoa(pages.First), "-l", strconv.Itoa(pages.Last)}
	if opts.Layout {
		args = append(args, "-layout")
	}
	extracted, err := run(ctx, extractor, maxTextOutput, append(args, file.Name(), "-")...)
	if err != nil {
		return Document{}, err
	}
	count := pages.Last - pages.First + 1
	if got := strings.Count(extracted, "\f"); got != count {
		return Document{}, fmt.Errorf("pdftotext returned %d page breaks for %d pages", got, count)
	}
	doc.HTML = doc.render(extracted, pages.First, count, opts.Layout)
	return doc, nil
}

func findTool(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err != nil {
		hint := "PDF conversion requires Poppler"
		switch runtime.GOOS {
		case "linux":
			hint += " (apt install poppler-utils)"
		case "darwin":
			hint += " (brew install poppler)"
		}
		return "", fmt.Errorf("%s: %w", hint, err)
	}
	return path, nil
}

func run(ctx context.Context, path string, limit int64, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	cmd.Env = procenv.WithoutCredentials(cmd.Env)
	cmd.WaitDelay = time.Second
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", fmt.Errorf("PDF conversion with %s: %w", path, err)
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("PDF conversion with %s: %w", path, err)
	}
	output, readErr := io.ReadAll(io.LimitReader(stdout, limit+1))
	tooLarge := int64(len(output)) > limit
	if tooLarge && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return "", fmt.Errorf("PDF conversion: %w", ctx.Err())
	}
	if tooLarge {
		return "", ErrOutputTooLarge
	}
	if err := errors.Join(readErr, waitErr); err != nil {
		return "", fmt.Errorf("PDF conversion with %s: %w", path, err)
	}
	return string(output), nil
}

func parseInfo(info string) Document {
	var doc Document
	for line := range strings.SplitSeq(info, "\n") {
		key, value, _ := strings.Cut(line, ":")
		value = strings.TrimSpace(value)
		switch key {
		case "Title":
			doc.Title = value
		case "Author":
			doc.Author = value
		case "Pages":
			doc.Pages, _ = strconv.Atoi(value)
		}
	}
	return doc
}

var (
	blankLine  = regexp.MustCompile(`\n[ \t]*\n+`)
	brokenWord = regexp.MustCompile(`(\pL)-[ \t]*\n[ \t]*(\pL)`)
	webURL     = regexp.MustCompile(`https?://[^\s<>"\x00-\x1f\x7f]+`)
)

func (doc Document) render(extracted string, first, count int, layout bool) string {
	var out strings.Builder
	// Title and author travel in docs.Meta; the page header shows them, so
	// repeating them here would print them twice.
	out.WriteString("<main>")
	pages := strings.Split(strings.ReplaceAll(extracted, "\r\n", "\n"), "\f")
	for i := 0; i < count; i++ {
		fmt.Fprintf(&out, "<h2>Page %d</h2>", first+i)
		if layout {
			out.WriteString("<pre>")
			writeLinks(&out, strings.TrimRight(pages[i], "\n"))
			out.WriteString("</pre>")
			continue
		}
		for _, paragraph := range blankLine.Split(pages[i], -1) {
			paragraph = brokenWord.ReplaceAllString(paragraph, "${1}${2}")
			paragraph = strings.Join(strings.Fields(paragraph), " ")
			if paragraph != "" {
				out.WriteString("<p>")
				writeLinks(&out, paragraph)
				out.WriteString("</p>")
			}
		}
	}
	out.WriteString("</main>")
	return out.String()
}

func writeLinks(out *strings.Builder, input string) {
	start := 0
	for _, index := range webURL.FindAllStringIndex(input, -1) {
		out.WriteString(html.EscapeString(input[start:index[0]]))
		raw := strings.TrimRight(input[index[0]:index[1]], ".,;:!?")
		for strings.HasSuffix(raw, ")") && strings.Count(raw, ")") > strings.Count(raw, "(") {
			raw = strings.TrimSuffix(raw, ")")
		}
		escaped := html.EscapeString(raw)
		fmt.Fprintf(out, `<a href="%s">%s</a>`, escaped, escaped)
		start = index[0] + len(raw)
	}
	out.WriteString(html.EscapeString(input[start:]))
}

// pageRangeError reports a range outside a PDF of n pages.
func pageRangeError(r PageRange, n int) error {
	pages := strconv.Itoa(r.First)
	if r.Last != r.First {
		pages += "-" + strconv.Itoa(r.Last)
	}
	unit := "pages"
	if n == 1 {
		unit = "page"
	}
	return fmt.Errorf("%w %s: the PDF has %d %s", ErrPageRange, pages, n, unit)
}
