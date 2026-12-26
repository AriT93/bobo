package style

import (
	"testing"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/syntax"
)

// Every rule and declaration of the user agent sheets must be understood.
func TestUserAgentSheetsComplete(t *testing.T) {
	var walk func(name string, items []syntax.Item)
	walk = func(name string, items []syntax.Item) {
		for _, it := range items {
			switch {
			case it.Decl != nil:
				if _, ok := sheet.Compile(it.Decl, property.Options{}); !ok {
					t.Errorf("%s: %s: %s is not understood", name, it.Decl.Name, it.Decl.Text)
				}
			case it.Rule.At == "":
				ns := selector.HTMLNamespace
				if _, err := selector.ParseValues(it.Rule.Prelude, &selector.Namespaces{Default: &ns}, selector.TopLevel); err != nil {
					t.Errorf("%s: selector %q: %v", name, it.Rule.PreludeText, err)
				}
				walk(name, it.Rule.Block)
			default:
				walk(name, it.Rule.Block)
			}
		}
	}
	for name, src := range map[string]string{"ua.css": uaCSS, "quirks.css": quirksCSS} {
		for _, r := range syntax.ParseStylesheet(src) {
			if r.At != "namespace" {
				walk(name, []syntax.Item{{Rule: r}})
			}
		}
	}
}
