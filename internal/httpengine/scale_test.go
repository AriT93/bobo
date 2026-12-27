package httpengine

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

// Pages an attacker writes to make per-control work add up. Everything here
// runs under the session lock, so it has to stay linear in the page size.
var hostile = []struct {
	name   string
	markup func(n int) string
}{
	{"form attribute without a form", func(n int) string {
		return strings.Repeat("<input form=zz>", n)
	}},
	{"large select", func(n int) string {
		var b strings.Builder
		b.WriteString("<form id=f><select name=s>")
		for i := range n / 2 {
			fmt.Fprintf(&b, "<option>%d</option>", i)
		}
		return b.String() + "</select></form>"
	}},
	{"nested disabled fieldsets", func(n int) string {
		return "<form id=f>" + strings.Repeat("<fieldset disabled>", n/50) + strings.Repeat("<input name=a>", n)
	}},
	{"one radio group", func(n int) string {
		return strings.Repeat("<input type=radio name=r form=f required>", n) + "<form id=f><button type=reset>r</button></form>"
	}},
	{"one wrapping label", func(n int) string {
		return "<label>" + strings.Repeat("word <input>", n)
	}},
	{"one labelledby target", func(n int) string {
		return "<div id=t>" + strings.Repeat("<b>word</b>", n) + "</div>" + strings.Repeat(`<input aria-labelledby="t t">`, n)
	}},
	{"nested app roots", func(n int) string {
		return "<script></script>" + strings.Repeat("<div id=app>", 400) + strings.Repeat("<b> </b>", 4*n) + "x"
	}},
	{"nested noscript", func(n int) string {
		return strings.Repeat("<div><noscript>", 200) + strings.Repeat("<b>x</b>", n)
	}},
}

// exercise loads a page and does everything that walks its controls.
func exercise(t *testing.T, url string) time.Duration {
	t.Helper()
	ctx := context.Background()
	s := open(t, engine.Options{})
	defer s.Close()
	start := time.Now()
	if _, err := s.LoadWaitFor(ctx, url, time.Minute, 0, ""); err != nil {
		t.Fatal(err)
	}
	fields, err := s.FormFields(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range fields[:min(len(fields), 1)] {
		var option *string
		if f.Type == "select" {
			option = &f.Options[len(f.Options)-1].Value
		}
		if !f.Disabled && (f.Type == "select" || f.Type == "radio") {
			if err := s.Activate(ctx, f, option); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err := s.Capture(ctx, 0); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for form := range s.doc.index().forms {
		if _, err := s.doc.submission(form, nil); err != nil {
			t.Fatal(err)
		}
	}
	return time.Since(start)
}

func TestHostilePagesScale(t *testing.T) {
	const n = 20000
	for _, c := range hostile {
		t.Run(c.name, func(t *testing.T) {
			site := newSite(t, map[string]http.HandlerFunc{"/small": page(c.markup(n / 4)), "/large": page(c.markup(n))})
			best := func(path string) time.Duration {
				return slices.Min([]time.Duration{exercise(t, site.URL+path), exercise(t, site.URL+path)})
			}
			small, large := best("/small"), best("/large")
			// Linear work takes about 4 times as long, quadratic 16. A busy
			// machine can slow one side down, so measure again before failing.
			slow := func() bool { return large > 9*small+250*time.Millisecond || large > 20*time.Second }
			for range 3 {
				if !slow() {
					break
				}
				large = min(large, best("/large"))
			}
			t.Logf("n/4: %v, n: %v", small, large)
			if slow() {
				t.Errorf("n/4 took %v and n took %v", small, large)
			}
		})
	}
}
