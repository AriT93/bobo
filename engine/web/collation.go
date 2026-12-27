package web

// Sorting is what pages do most with locales, so the comparison of two strings
// is a native function, and ASCII strings are compared by a table that is taken
// from the collator.

import (
	"slices"
	"strings"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"

	"github.com/AriT93/bobo/engine/js"
)

// tableLocales are the languages whose collation has no contractions,
// expansions or other rules between ASCII characters. TestCollationTable holds
// each to it.
var tableLocales = map[string]bool{"de": true, "en": true, "es": true, "fi": true, "fr": true, "it": true,
	"ja": true, "ko": true, "nb": true, "nl": true, "pl": true, "pt": true, "ru": true, "sv": true, "tr": true, "zh": true}

// asciiTable is the order of the ASCII characters: the primary weight, which
// tells letters apart, and the tertiary one, which tells their cases apart.
// Characters that do not count have no primary weight.
type asciiTable struct{ primary, tertiary [128]uint16 }

// tableWeights is above the length of every number that the table compares.
const tableWeights = 0x100

func newASCIITable(t language.Tag) *asciiTable {
	full, first := collate.New(t), collate.New(t, collate.IgnoreCase, collate.IgnoreDiacritics, collate.IgnoreWidth)
	var all []string
	for c := range rune(128) {
		if s := string(c); full.CompareString(s, "") != 0 {
			if first.CompareString(s, "") == 0 {
				return nil // counts for case or accent only
			}
			all = append(all, s)
		}
	}
	slices.SortStableFunc(all, func(a, b string) int {
		if k := first.CompareString(a, b); k != 0 {
			return k
		}
		return full.CompareString(a, b)
	})
	out := &asciiTable{}
	primary, tertiary := uint16(tableWeights), uint16(0)
	for i, s := range all {
		switch {
		case i == 0 || first.CompareString(all[i-1], s) != 0:
			primary, tertiary = primary+1, 0
		case full.CompareString(all[i-1], s) != 0:
			tertiary++
		}
		out.primary[s[0]], out.tertiary[s[0]] = primary, tertiary
	}
	return out
}

func isDigit(c byte) bool { return '0' <= c && c <= '9' }

// compare is CompareString of the collator for two ASCII strings. It is false
// for what the table cannot tell.
func (t *asciiTable) compare(a, b string, numeric, cases bool) (int, bool) {
	var other byte
	for i := range len(a) {
		other |= a[i]
	}
	for i := range len(b) {
		other |= b[i]
	}
	if other >= 128 {
		return 0, false
	}
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	// A number is compared as a whole.
	for numeric && i > 0 && isDigit(a[i-1]) {
		i--
	}
	j, third := i, 0
	for {
		for i < len(a) && t.primary[a[i]] == 0 {
			i++
		}
		for j < len(b) && t.primary[b[j]] == 0 {
			j++
		}
		if i == len(a) || j == len(b) {
			switch {
			case i < len(a):
				return 1, true
			case j < len(b):
				return -1, true
			case cases:
				return third, true
			}
			return 0, true
		}
		x, y := a[i], b[j]
		if numeric && isDigit(x) && isDigit(y) {
			// Leading zeros do not count. More digits are more, and a number of
			// zero comes before whatever else follows.
			for i < len(a) && a[i] == '0' {
				i++
			}
			for j < len(b) && b[j] == '0' {
				j++
			}
			k, l := i, j
			for k < len(a) && isDigit(a[k]) {
				k++
			}
			for l < len(b) && isDigit(b[l]) {
				l++
			}
			n, m := k-i, l-j
			switch {
			case n >= tableWeights || m >= tableWeights:
				return 0, false
			case n != m && n == 0 && t.more(a[k:]):
				return 1, true
			case n != m && m == 0 && t.more(b[l:]):
				return -1, true
			case n != m:
				return sign(n - m), true
			}
			if c := strings.Compare(a[i:k], b[j:l]); c != 0 {
				return c, true
			}
			i, j = k, l
			continue
		}
		if p, q := t.primary[x], t.primary[y]; p != q {
			return sign(int(p) - int(q)), true
		}
		if third == 0 {
			third = sign(int(t.tertiary[x]) - int(t.tertiary[y]))
		}
		i, j = i+1, j+1
	}
}

// more tells whether anything in s counts.
func (t *asciiTable) more(s string) bool {
	for i := range len(s) {
		if t.primary[s[i]] != 0 {
			return true
		}
	}
	return false
}

func sign(n int) int { return max(-1, min(1, n)) }

// collation is one order of strings.
type collation struct {
	locale, sensitivity string
	numeric             bool
}

type comparer struct {
	full  *collate.Collator
	table *asciiTable // or nil
	collation
}

func newComparer(c collation, tables map[string]*asciiTable) *comparer {
	t := language.Make(c.locale)
	var o []collate.Option
	switch c.sensitivity {
	case "base":
		o = append(o, collate.IgnoreCase, collate.IgnoreDiacritics, collate.IgnoreWidth)
	case "accent":
		o = append(o, collate.IgnoreCase, collate.IgnoreWidth)
	case "case":
		o = append(o, collate.IgnoreDiacritics)
	}
	if c.numeric {
		o = append(o, collate.Numeric)
	}
	out := &comparer{full: collate.New(t, o...), collation: c}
	// Of the options of a tag only the one for numbers leaves the table right.
	base, _ := t.Base()
	plain := true
	for _, x := range t.Extensions() {
		plain = plain && (x.String() == "u-kn" || x.String() == "u-kn-true")
	}
	if name := base.String(); plain && tableLocales[name] {
		table, known := tables[name]
		if !known {
			table = newASCIITable(language.Make(name))
			tables[name] = table
		}
		out.table = table
		// A tag may ask for numbers too.
		out.numeric = c.numeric || out.full.CompareString("9", "10") < 0
	}
	return out
}

func (c *comparer) compare(a, b string) int {
	if c.table != nil {
		if k, ok := c.table.compare(a, b, c.numeric, c.sensitivity == "variant" || c.sensitivity == "case"); ok {
			return k
		}
	}
	return c.full.CompareString(a, b)
}

// comparers are the orders in use. A page can ask for any number of them, so
// only some are kept.
type comparers struct {
	all    map[collation]*comparer
	tables map[string]*asciiTable
}

func (c *comparers) get(k collation) *comparer {
	v := c.all[k]
	if v == nil {
		if len(c.all) >= maxCached {
			clear(c.all)
		}
		v = newComparer(k, c.tables)
		c.all[k] = v
	}
	return v
}

func (n *natives) collation() {
	cache := &comparers{map[collation]*comparer{}, map[string]*asciiTable{}}
	compare := func(c *js.Call, k collation, i, j int) (js.Value, error) {
		r, err := c.CompareStrings(i, j, cache.get(k).compare)
		return js.Int(int32(r)), err
	}
	// intlComparer(locale, sensitivity, numeric) is a function that compares two
	// strings.
	n.add("intlComparer", 3, func(c *js.Call) (js.Value, error) {
		var a [3]string
		for i := range a {
			var err error
			if a[i], err = str0(c, i); err != nil {
				return js.Undefined, err
			}
		}
		k := collation{a[0], a[1], a[2] == "true"}
		return c.Realm.NewFunction("", 2, func(c *js.Call) (js.Value, error) {
			return compare(c, k, 0, 1)
		})
	})
	// localeCompare(rest) makes String.prototype.localeCompare, which calls rest
	// with this and its arguments when a locale or options are given.
	n.add("localeCompare", 1, func(c *js.Call) (js.Value, error) {
		plain := collation{"en-US", "variant", false}
		return c.Realm.NewFunction("localeCompare", 1, func(c *js.Call) (js.Value, error) {
			if c.NullishThis() {
				return js.Undefined, js.TypeErrorf("String.prototype.localeCompare called on null or undefined")
			}
			if c.Len() < 2 || c.Arg(1).IsUndefined() && c.Arg(2).IsUndefined() {
				return compare(c, plain, -1, 0)
			}
			return c.Realm.Call(c.Kept(0), js.Undefined, c.This(), c.Arg(0), c.Arg(1), c.Arg(2))
		}, c.Arg(0))
	})
}
