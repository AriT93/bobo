package property_test

import (
	"os"
	"path"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/css/internal/csstest"
	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/syntax"
)

type tally struct{ pass, fail, skip int }

// specified parses value for name and returns it as CSSOM would report it.
func specified(name, value string) (string, bool) {
	p := property.Lookup(name)
	v := syntax.ParseValues(value)
	if !syntax.ValidAnyValue(v) {
		return "", false
	}
	d, ok := p.Parse(v, property.Options{})
	if !ok {
		return "", false
	}
	vals := map[property.ID]property.Value{}
	for _, x := range d {
		vals[x.ID] = x.Value
	}
	return p.Serialize(func(id property.ID) property.Value { return vals[id] }), true
}

func expected(arg any) []string {
	switch a := arg.(type) {
	case string:
		return []string{a}
	case []string:
		return a
	}
	return nil
}

// TestWPTParsing measures the property grammars against the parsing tests.
// Set BOBO_CSS_VERBOSE to a directory name to list its failures.
func TestWPTParsing(t *testing.T) {
	files := csstest.Files(t, "css/*/parsing/*.html")
	verbose := os.Getenv("BOBO_CSS_VERBOSE")
	groups := map[string]*tally{}
	var total tally
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, file := range names {
		src := files[file]
		group := strings.Split(file, "/")[1]
		g := groups[group]
		if g == nil {
			g = &tally{}
			groups[group] = g
		}
		check := func(ok bool, format string, args ...any) {
			if ok {
				g.pass++
				return
			}
			g.fail++
			if verbose == group {
				t.Logf(path.Base(file)+": "+format, args...)
			}
		}
		// str returns the property and value of a call, or skips it.
		str := func(c []any) (string, string, bool) {
			if len(c) < 2 {
				g.skip++
				return "", "", false
			}
			name, ok1 := c[0].(string)
			value, ok2 := c[1].(string)
			if !ok1 || !ok2 || property.Lookup(name) == nil {
				g.skip++
				return "", "", false
			}
			return name, value, true
		}
		for _, c := range csstest.Calls(src, "test_valid_value") {
			name, value, ok := str(c)
			if !ok {
				continue
			}
			want := []string{value}
			if len(c) > 2 {
				if want = expected(c[2]); want == nil {
					g.skip++
					continue
				}
			}
			got, ok := specified(name, value)
			check(ok && slices.Contains(want, got), "%s: %q -> %q ok=%v, want %q", name, value, got, ok, want)
		}
		for _, c := range csstest.Calls(src, "test_invalid_value") {
			name, value, ok := str(c)
			if !ok {
				continue
			}
			got, ok := specified(name, value)
			check(!ok, "%s: %q should be invalid, got %q", name, value, got)
		}
		for _, c := range csstest.Calls(src, "test_shorthand_value") {
			name, value, ok := str(c)
			if !ok {
				continue
			}
			// The third argument is an object, which Calls skips, so only
			// parsing is tested.
			_, parsed := specified(name, value)
			check(parsed, "shorthand %s: %q did not parse", name, value)
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g := groups[k]
		if g.pass+g.fail+g.skip > 0 {
			t.Logf("%-28s pass %5d  fail %5d  skip %5d", k, g.pass, g.fail, g.skip)
		}
		total.pass, total.fail, total.skip = total.pass+g.pass, total.fail+g.fail, total.skip+g.skip
	}
	t.Logf("%-28s pass %5d  fail %5d  skip %5d", "total", total.pass, total.fail, total.skip)
	if total.pass < wptFloor {
		t.Errorf("passed %d, want at least %d", total.pass, wptFloor)
	}
}

// wptFloor guards against regressions.
const wptFloor = 5100
