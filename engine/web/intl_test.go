package web

import (
	"strings"
	"testing"
)

func TestIntl(t *testing.T) {
	p := open(t, nil, "<p>", options_{})
	for _, c := range [][2]string{
		{`(1234567.891).toLocaleString()`, "1,234,567.891"},
		{`(1234567.891).toLocaleString("de-DE")`, "1.234.567,891"},
		{`(1234567).toLocaleString("en-IN")`, "12,34,567"},
		{`[1.005, -0, 0.0000001].map(x => new Intl.NumberFormat("en", {maximumFractionDigits: 2}).format(x)).join()`, "1.01,-0,0"},
		{`(12345678901234567890n).toLocaleString()`, "12,345,678,901,234,567,890"},
		{`[new Intl.NumberFormat("en-US", {style: "currency", currency: "USD"}).format(-1234.5),
			Intl.NumberFormat("de", {style: "currency", currency: "EUR"}).format(9)].join(" ")`, "-$1,234.50 9,00\u00a0€"},
		{`new Intl.NumberFormat("en", {style: "percent"}).format(0.256)`, "26%"},
		{`[999, 1200, 1234567, 999999, 15000].map(x => new Intl.NumberFormat("en", {notation: "compact"}).format(x)).join()`, "999,1.2K,1.2M,1M,15K"},
		{`new Intl.NumberFormat("en", {maximumSignificantDigits: 3}).format(123456)`, "123,000"},
		{`new Intl.NumberFormat("en").formatToParts(-1.5).map(p => p.type).join()`, "minusSign,integer,decimal,fraction"},
		{`const d = new Date(Date.UTC(2000, 0, 5, 15, 4, 5)), utc = {timeZone: "UTC"}; d.toLocaleString("en-US", utc)`, "1/5/2000, 3:04:05 PM"},
		{`[d.toLocaleDateString("en-CA", utc), d.toLocaleDateString("de-DE", utc), d.toLocaleDateString("en-GB", utc), d.toLocaleTimeString("fr", utc)].join(" ")`,
			"2000-01-05 5.1.2000 05/01/2000 15:04:05"},
		{`d.toLocaleDateString("en-US", {...utc, weekday: "long", year: "numeric", month: "long", day: "numeric"})`, "Wednesday, January 5, 2000"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "America/New_York", dateStyle: "medium", timeStyle: "long"}).format(d)`, "Jan 5, 2000, 10:04:05 AM EST"},
		{`new Intl.DateTimeFormat("de", {...utc, dateStyle: "long"}).format(d)`, "5. Januar 2000"},
		{`new Intl.DateTimeFormat("ja", {...utc, month: "short", day: "numeric"}).format(d)`, "Jan 5"},
		{`new Intl.DateTimeFormat("en-US", {timeZone: "Asia/Kolkata", hour: "2-digit", minute: "2-digit", hourCycle: "h23"}).format(d)`, "20:34"},
		{`new Date(NaN).toLocaleDateString()`, "Invalid Date"},
		{`Intl.DateTimeFormat().resolvedOptions().timeZone.length > 0 && typeof d.toLocaleString()`, "string"},
		{`try { new Intl.DateTimeFormat("en", {timeZone: "../x"}) } catch (e) { e.name }`, "RangeError"},
		{`try { new Intl.NumberFormat("e!") } catch (e) { e.name }`, "RangeError"},
		{`["b", "a10", "a9", "B", "ä"].sort((a, b) => a.localeCompare(b)).join()`, "ä,a10,a9,b,B"},
		{`["a10", "a9"].sort(new Intl.Collator(undefined, {numeric: true}).compare).join()`, "a9,a10"},
		{`["a".localeCompare("A", undefined, {sensitivity: "base"}), "z".localeCompare("ö", "de"), "z".localeCompare("ö", "sv")].join()`, "0,1,-1"},
		{`[0, 1, 2].map(x => new Intl.PluralRules("en").select(x)).join()`, "other,one,other"},
		{`[1, 2, 3, 4, 11, 22].map(x => new Intl.PluralRules("en", {type: "ordinal"}).select(x)).join()`, "one,two,few,other,other,two"},
		{`[1, 2, 5].map(x => new Intl.PluralRules("pl").select(x)).join()`, "one,few,many"},
		{`const r = new Intl.RelativeTimeFormat("en", {numeric: "auto"}); [r.format(-1, "day"), r.format(2, "weeks"), r.format(-1000, "year"), new Intl.RelativeTimeFormat("de").format(-3, "day")].join("; ")`,
			"yesterday; in 2 weeks; 1,000 years ago; vor 3 Tagen"},
		{`[new Intl.ListFormat("en").format(["a", "b", "c"]), new Intl.ListFormat("de", {type: "disjunction"}).format(["a", "b"])].join("; ")`, "a, b, and c; a oder b"},
		{`[String(Intl), Intl.getCanonicalLocales(["EN-us"]), Intl.NumberFormat.supportedLocalesOf("fr"), typeof Intl.Segmenter].join()`, "[object Intl],en-US,fr,undefined"},
	} {
		got := p.eval(c[0])
		if strings.TrimSpace(got) != c[1] {
			t.Errorf("%s = %q, want %q", c[0], got, c[1])
		}
	}
}
