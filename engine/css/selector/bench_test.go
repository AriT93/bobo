package selector_test

import (
	"os"
	"testing"

	"github.com/AriT93/bobo/engine/css/internal/csstest"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/syntax"
)

// benchSheet reads a large stylesheet, such as Bootstrap.
func benchSheet(b *testing.B) string {
	name := os.Getenv("BOBO_CSS_BENCH_FILE")
	if name == "" {
		b.Skip("BOBO_CSS_BENCH_FILE unset")
	}
	data, err := os.ReadFile(name)
	if err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(data)))
	return string(data)
}

func selectors(rules []*syntax.Rule) (out []*selector.Complex) {
	for _, r := range rules {
		if r.At != "" {
			for _, it := range r.Block {
				if it.Rule != nil {
					out = append(out, selectors([]*syntax.Rule{it.Rule})...)
				}
			}
			continue
		}
		if l, err := selector.ParseValues(r.Prelude, nil, selector.TopLevel); err == nil {
			out = append(out, l...)
		}
	}
	return out
}

func BenchmarkParseSheet(b *testing.B) {
	src := benchSheet(b)
	b.ReportAllocs()
	for b.Loop() {
		syntax.ParseStylesheet(src)
	}
}

func BenchmarkParseSelectors(b *testing.B) {
	rules := syntax.ParseStylesheet(benchSheet(b))
	b.ReportAllocs()
	for b.Loop() {
		selectors(rules)
	}
}

// BenchmarkMatch tests every selector of the sheet on every element, with the
// ancestor filter but without rule buckets.
func BenchmarkMatch(b *testing.B) {
	list := selectors(syntax.ParseStylesheet(benchSheet(b)))
	doc := csstest.Parse(page)
	all, _ := selector.Parse("*")
	els := (&selector.Matcher{}).QueryAll(doc, all)
	b.ReportMetric(float64(len(list)*len(els)), "tests/op")
	for b.Loop() {
		m := selector.Matcher{}
		for _, el := range els {
			m.Enter(el)
			for _, c := range list {
				if m.MayMatch(c) {
					m.MatchesComplex(c, el)
				}
			}
		}
	}
}
