package encoding

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
)

// The digests are of the standard's index files, one "pointer codepoint" line
// per entry, so that a change in x/text cannot go unnoticed. They were made
// from https://encoding.spec.whatwg.org/index-NAME.txt.
var digests = map[string]string{
	"IBM866":         "cc97e49ded28dc85",
	"ISO-8859-2":     "3106b5cd86d0afd7",
	"ISO-8859-3":     "615d3e756286216d",
	"ISO-8859-4":     "862349d32590dace",
	"ISO-8859-5":     "d0e339f7616e09f9",
	"ISO-8859-6":     "c8f3d188569f9c74",
	"ISO-8859-7":     "b63304ac0f312a65",
	"ISO-8859-8":     "524a472e1cac6a86",
	"ISO-8859-8-I":   "524a472e1cac6a86",
	"ISO-8859-10":    "240e9dbee9c00f7e",
	"ISO-8859-13":    "3e61c7331f7a295e",
	"ISO-8859-14":    "a41a58eaa0095f9e",
	"ISO-8859-15":    "e2cd81391861a603",
	"ISO-8859-16":    "33a8b944b95d088d",
	"KOI8-R":         "e2692fb00d0a1d44",
	"KOI8-U":         "f91075bbb3d12abc",
	"macintosh":      "0f3eb1f90336e33e",
	"windows-874":    "c199553d846f9264",
	"windows-1250":   "5ab5756e31071973",
	"windows-1251":   "7105fdc04763cc02",
	"windows-1252":   "97e3dff00e6a01f8",
	"windows-1253":   "337dbe7ffa2cb2dd",
	"windows-1254":   "f401c365b8eb9993",
	"windows-1255":   "84d6d229641bfac4",
	"windows-1256":   "22e0dc394d8bc63d",
	"windows-1257":   "c22b315d4e8fa9fa",
	"windows-1258":   "fdf587493d22627f",
	"x-mac-cyrillic": "f21f6c89d16c351d",
	"big5":           "e7aea50d349526dc",
	"euc-kr":         "a626ac20b444175a",
	"gb18030":        "0f098afb69d86387",
	"gb18030-ranges": "bd9a19eb3121cc94",
	"jis0208":        "ebfbec9d61e5e7b8",
	"jis0212":        "3537f319d2bbf4b0",
	"katakana":       "89990f308d30560e",
}

func TestIndexes(t *testing.T) {
	check := func(name string, dec []rune) {
		var b strings.Builder
		for p, r := range dec {
			if r != 0 {
				fmt.Fprintf(&b, "%d %d\n", p, r)
			}
		}
		if got := fmt.Sprintf("%x", sha256.Sum256([]byte(b.String())))[:16]; got != digests[name] {
			t.Errorf("index %s: digest %s, want %s", name, got, digests[name])
		}
	}
	seen := 0
	for _, e := range labels {
		if e.kind == kindSingleByte {
			s := e.sb.load()
			check(e.name, s.dec[:])
			seen++
		}
	}
	if seen == 0 {
		t.Fatal("no single-byte encodings")
	}
	check("big5", big5().dec)
	check("euc-kr", eucKR().dec)
	check("gb18030", gb18030().dec)
	check("jis0208", jis0208().dec)
	check("jis0212", jis0212().dec)
	ranges := make([]rune, 39420)
	for p := range ranges {
		ranges[p] = gbRangeRune(p)
	}
	check("gb18030-ranges", ranges)
	var k []rune
	for r := rune(0xff61); r <= 0xff9f; r++ {
		k = append(k, katakana(r))
	}
	check("katakana", k)
}
