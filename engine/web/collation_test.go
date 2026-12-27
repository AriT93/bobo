package web

import (
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

func testComparers(yield func(*comparer) bool) {
	tables := map[string]*asciiTable{}
	var tags []string
	for t := range tableLocales {
		tags = append(tags, t)
	}
	slices.Sort(tags)
	tags = append(tags, "en-US", "en-GB", "de-AT", "es-MX", "fr-CA", "pt-BR", "zh-Hant", "en-u-kn", "und")
	for _, tag := range tags {
		for _, s := range []string{"variant", "base", "accent", "case"} {
			for _, numeric := range []bool{false, true} {
				if !yield(newComparer(collation{tag, s, numeric}, tables)) {
					return
				}
			}
		}
	}
}

// The table of each locale orders every string of up to two ASCII characters as
// the collator does, so none of them has a rule of its own for two. Sorted by
// the table, neighbours compare alike, and so does every pair.
func TestCollationTable(t *testing.T) {
	words := []string{""}
	for a := range rune(128) {
		words = append(words, string(a))
		for b := range rune(128) {
			words = append(words, string(a)+string(b))
		}
	}
	for c := range testComparers {
		if c.table == nil {
			if c.locale != "und" {
				t.Fatal("no table for", c.locale)
			}
			continue
		}
		// The sensitivity and the numbers do not change the table, so the other
		// orders need no full run in each locale.
		if c.locale != "en" && (c.sensitivity != "variant" || c.numeric) {
			continue
		}
		sorted := slices.Clone(words)
		slices.SortFunc(sorted, c.compare)
		for i, b := range sorted[1:] {
			if a := sorted[i]; c.compare(a, b) != c.full.CompareString(a, b) {
				t.Fatalf("%v: %q and %q: %d, the collator says %d", c.collation, a, b, c.compare(a, b), c.full.CompareString(a, b))
			}
		}
	}
}

// Longer strings, of characters that are likely to matter.
func TestCollationRandom(t *testing.T) {
	const chars = "aaAbBzZ001199 -_.,'\t\x00\x01#"
	r := rand.New(rand.NewPCG(1, 2))
	word := func() string {
		s := make([]byte, r.IntN(8))
		for i := range s {
			s[i] = chars[r.IntN(len(chars))]
		}
		return string(s)
	}
	for c := range testComparers {
		for range 300 {
			a, b := word(), word()
			if r.IntN(2) == 0 {
				b = a[:r.IntN(len(a)+1)] + b
			}
			if got, want := c.compare(a, b), c.full.CompareString(a, b); got != want {
				t.Fatalf("%v: %q and %q: %d, the collator says %d", c.collation, a, b, got, want)
			}
		}
	}
}

func FuzzCollation(f *testing.F) {
	var all []*comparer
	for c := range testComparers {
		all = append(all, c)
	}
	for _, s := range [][2]string{{"", ""}, {"", "a"}, {"ab", "abc"}, {"a10", "a9"}, {"007", "7"}, {"00", "0"}, {"0a", "5"},
		{"0 ", "05"}, {strings.Repeat("1", 300), "2"}, {"a" + strings.Repeat("0", 300) + "1", "a2"}, {"a b", "a-b"}, {"A", "a"}, {"a\x00b", "ab"}, {"1\x002", "12"}, {"x00y", "x0y"}, {"é", "e"}, {"e\u0301", "é"}} {
		for i := range all {
			f.Add(i, s[0], s[1])
		}
	}
	f.Fuzz(func(t *testing.T, i int, a, b string) {
		if i < 0 || i >= len(all) || len(a)+len(b) > 4000 || !utf8.ValidString(a+b) {
			return
		}
		c := all[i]
		if got, want := c.compare(a, b), c.full.CompareString(a, b); got != want {
			t.Errorf("%v: %q and %q: %d, the collator says %d", c.collation, a, b, got, want)
		}
	})
}

func TestSorting(t *testing.T) {
	p := open(t, nil, "<p>", options_{})
	for _, c := range [][2]string{
		{`["z", "f", "é", "e", "ss", "ß", "st", "Å", "a", "A"].sort((a, b) => a.localeCompare(b)).join()`, "a,A,Å,e,é,f,ss,ß,st,z"},
		{`["z", "Å", "a"].sort(new Intl.Collator("sv").compare).join()`, "a,z,Å"},
		{`["é".localeCompare("e\u0301"), "a".localeCompare("A", "en", {sensitivity: "base"}), "b".localeCompare("a", undefined, {})].join()`, "0,0,1"},
		{`const c = new Intl.Collator().compare; [c.name === "", c.length, "".localeCompare.name, "".localeCompare.length, c(2, 10), c("a")].join()`, "true,2,localeCompare,1,1,-1"},
		{`const seen = [], o = n => ({toString() { seen.push(n); return n }})
			String.prototype.localeCompare.call(o("this"), o("that"))
			String.prototype.localeCompare.call(o("this2"), o("that2"), {toString() { seen.push("locale"); return "en" }})
			seen.join()`, "this,that,this2,that2"},
		{`[null, undefined].map(x => { try { String.prototype.localeCompare.call(x, "a") } catch (e) { return e.name } }).join()`, "TypeError,TypeError"},
		{`try { "a".localeCompare(Symbol()) } catch (e) { e.name }`, "TypeError"},
	} {
		if got := p.eval(c[0]); got != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}
