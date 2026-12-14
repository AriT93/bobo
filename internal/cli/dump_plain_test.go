package cli

import (
	"bytes"
	"errors"
	"fmt"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/reader"
)

var errSink = errors.New("sink closed")

// failingWriter rejects every write, like stdout closed by `| head -1`.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errSink }

// plainReference is the original fmt.Print sequence, kept to prove the
// refactored writer emits identical bytes.
func plainReference(res *reader.Result, withLinks bool) string {
	var b bytes.Buffer
	fmt.Fprintln(&b, res.Title)
	if res.Byline != "" {
		fmt.Fprintln(&b, res.Byline)
	}
	fmt.Fprintln(&b)
	for _, l := range res.Plain {
		fmt.Fprintln(&b, l)
	}
	if withLinks && len(res.Links) > 0 {
		fmt.Fprintln(&b, "\nLinks:")
		for _, l := range res.Links {
			fmt.Fprintf(&b, "[%d] %s\n", l.N, l.URL)
		}
	}
	return b.String()
}

func TestWritePlainFormatUnchanged(t *testing.T) {
	p, err := reader.Parse(`<p>Hello <a href="/next">next</a></p>`, "https://example.org/final", "Title")
	if err != nil {
		t.Fatal(err)
	}
	res := p.Render(reader.Reader, 80, false)
	for _, withLinks := range []bool{false, true} {
		var b bytes.Buffer
		if err := writePlain(&b, res, withLinks); err != nil {
			t.Fatal(err)
		}
		if want := plainReference(res, withLinks); b.String() != want {
			t.Fatalf("withLinks=%v: got %q, want %q", withLinks, b.String(), want)
		}
	}
}

func TestWritePlainReportsWriteFailure(t *testing.T) {
	p, err := reader.Parse(`<p>Hello <a href="/next">next</a></p>`, "https://example.org", "Title")
	if err != nil {
		t.Fatal(err)
	}
	res := p.Render(reader.Reader, 80, false)
	if err := writePlain(failingWriter{}, res, true); !errors.Is(err, errSink) {
		t.Fatalf("writePlain error = %v, want %v", err, errSink)
	}
}
