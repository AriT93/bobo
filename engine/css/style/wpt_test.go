package style

import (
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/AriT93/bobo/engine/css/internal/csstest"
	"github.com/AriT93/bobo/engine/css/property"
)

// wptFloor guards against regressions.
const wptFloor = 2100

// TestWPTComputed runs the computed value tests of the parsing directories
// against the engine. Calls that need script are skipped, and so is layout.
// Set BOBO_CSS_VERBOSE to a directory name to list its failures.
func TestWPTComputed(t *testing.T) {
	files := csstest.Files(t, "css/*/parsing/*.html")
	verbose := os.Getenv("BOBO_CSS_VERBOSE")
	type tally struct{ pass, fail, skip int }
	groups := map[string]*tally{}
	var total tally
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, file := range names {
		calls := csstest.Calls(files[file], "test_computed_value")
		if calls == nil {
			continue
		}
		group := strings.Split(file, "/")[1]
		g := groups[group]
		if g == nil {
			g = &tally{}
			groups[group] = g
		}
		o := Options{}
		o.Environment = New(o).env
		o.Environment.Width, o.Environment.Height = 800, 600
		doc, e := page(files[file], o)
		target := doc.Find("target")
		if target == nil {
			g.skip += len(calls)
			continue
		}
		style, _ := target.Attr("", "style")
		for _, c := range calls {
			if len(c) < 2 {
				g.skip++
				continue
			}
			name, ok1 := c[0].(string)
			value, ok2 := c[1].(string)
			if !ok1 || !ok2 || property.Lookup(name) == nil {
				g.skip++
				continue
			}
			wanted := []string{value}
			if len(c) > 2 {
				switch a := c[2].(type) {
				case string:
					wanted = []string{a}
				case []string:
					wanted = a
				default:
					g.skip++
					continue
				}
			}
			target.SetAttr("style", style+";"+name+": "+value)
			e.Invalidate()
			got := e.Style(target).Get(name)
			if slices.Contains(wanted, got) {
				g.pass++
			} else {
				g.fail++
				if verbose == group {
					t.Logf("%s: %s: %q = %q, want %q", file[strings.LastIndexByte(file, '/')+1:], name, value, got, wanted)
				}
			}
		}
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		g := groups[k]
		t.Logf("%-28s pass %5d  fail %5d  skip %5d", k, g.pass, g.fail, g.skip)
		total.pass, total.fail, total.skip = total.pass+g.pass, total.fail+g.fail, total.skip+g.skip
	}
	t.Logf("%-28s pass %5d  fail %5d  skip %5d", "total", total.pass, total.fail, total.skip)
	if total.pass < wptFloor {
		t.Errorf("passed %d, want at least %d", total.pass, wptFloor)
	}
}
