package web

// The data of Intl that golang.org/x/text has: locales, the signs of numbers,
// plural rules, collation and time zones. jsapi/intl.js does the rest.

import (
	"os"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // the sandbox may not let the process read the system's

	"golang.org/x/text/collate"
	"golang.org/x/text/feature/plural"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
	"golang.org/x/text/number"

	"github.com/AriT93/bobo/engine/js"
)

// maxCached bounds the collators and time zones that are kept.
const maxCached = 32

var pluralForms = [...]string{plural.Other: "other", plural.Zero: "zero", plural.One: "one",
	plural.Two: "two", plural.Few: "few", plural.Many: "many"}

func (n *natives) intl() {
	collators, zones := map[string]*collate.Collator{}, map[string]*time.Location{}
	text := func(name string, args int, f func(a []string) string) {
		n.add(name, args, func(c *js.Call) (js.Value, error) {
			a := make([]string, args)
			for i := range a {
				var err error
				if a[i], err = str0(c, i); err != nil {
					return js.Undefined, err
				}
			}
			return c.Realm.NewString(f(a))
		})
	}
	// intlLocale(tag) is the tag in its canonical form, "" for a language that
	// there is no data of and "!" for what is no tag.
	text("intlLocale", 1, func(a []string) string {
		t, err := language.Parse(a[0])
		if _, unknown := err.(language.ValueError); unknown {
			return ""
		}
		if err != nil || len(a[0]) > 100 {
			return "!"
		}
		return t.String()
	})
	// intlSymbols(locale) is a sample that shows the signs, digits and groups.
	text("intlSymbols", 1, func(a []string) string {
		return message.NewPrinter(language.Make(a[0])).Sprint(number.Decimal(-1234567.5))
	})
	// intlPlural(locale, type, number) is the plural form of a decimal number.
	text("intlPlural", 3, func(a []string) string {
		rules := plural.Cardinal
		if a[1] == "ordinal" {
			rules = plural.Ordinal
		}
		whole, part, _ := strings.Cut(strings.TrimPrefix(a[2], "-"), ".")
		// The rules look at the last digits and the size only.
		digits := func(s string) (int, int) {
			if len(s) > 7 {
				s = "1" + s[len(s)-6:]
			}
			k, _ := strconv.Atoi(s)
			return k, len(s)
		}
		i, _ := digits(whole)
		short := strings.TrimRight(part, "0")
		f, v := digits(part)
		t, w := digits(short)
		if part == "" {
			v = 0
		}
		if short == "" {
			w = 0
		}
		return pluralForms[rules.MatchPlural(language.Make(a[0]), i, v, w, f, t)]
	})
	// intlCompare(locale, sensitivity, numeric, a, b) is -1, 0 or 1.
	text("intlCompare", 5, func(a []string) string {
		key := a[0] + " " + a[1] + " " + a[2]
		c := collators[key]
		if c == nil {
			var o []collate.Option
			switch a[1] {
			case "base":
				o = append(o, collate.IgnoreCase, collate.IgnoreDiacritics, collate.IgnoreWidth)
			case "accent":
				o = append(o, collate.IgnoreCase, collate.IgnoreWidth)
			case "case":
				o = append(o, collate.IgnoreDiacritics)
			}
			if a[2] == "true" {
				o = append(o, collate.Numeric)
			}
			if len(collators) >= maxCached {
				clear(collators)
			}
			c = collate.New(language.Make(a[0]), o...)
			collators[key] = c
		}
		return strconv.Itoa(c.CompareString(a[3], a[4]))
	})
	// intlZone(name, milliseconds) is the offset in minutes and the short name of
	// a time zone at a moment, or "" for an unknown zone.
	text("intlZone", 2, func(a []string) string {
		l := zones[a[0]]
		if l == nil {
			var err error
			if len(a[0]) > 100 || a[0] == "" || a[0] == "Local" {
				return ""
			}
			if l, err = time.LoadLocation(a[0]); err != nil {
				return ""
			}
			if len(zones) >= maxCached {
				clear(zones)
			}
			zones[a[0]] = l
		}
		ms, _ := strconv.ParseInt(a[1], 10, 64)
		name, offset := time.UnixMilli(ms).In(l).Zone()
		return strconv.Itoa(offset/60) + " " + name
	})
	// intlLocalZone() is the name of the zone of the system, or "".
	text("intlLocalZone", 0, func([]string) string {
		if tz := os.Getenv("TZ"); tz != "" {
			return strings.TrimPrefix(tz, ":")
		}
		path, _ := os.Readlink("/etc/localtime")
		_, name, _ := strings.Cut(path, "zoneinfo/")
		return name
	})
}
