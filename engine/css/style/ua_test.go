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

// Rules taken from the Rendering section of the HTML standard.
func TestRenderingRules(t *testing.T) {
	run(t, "rendering", `<form id=form></form><dfn id=dfn></dfn><bdo id=bdo dir=ltr></bdo><div dir=bogus><span id=bogus dir=bogus></span></div>
		<input id=txt dir=auto><input id=box type=checkbox><input id=img type=image><select id=sel></select>
		<table id=t border=1><caption id=cap></caption><tr hidden id=row><th id=th></th></tr></table>
		<table><form id=stray></form></table><dialog id=dg open></dialog>`,
		Options{}, []want{
			{"form", "unicode-bidi", "isolate"}, {"dfn", "unicode-bidi", "normal"}, {"bdo", "unicode-bidi", "isolate-override"},
			{"bogus", "unicode-bidi", "normal"}, {"txt", "unicode-bidi", "plaintext"},
			{"txt", "appearance", "auto"}, {"txt", "overflow-x", "clip"}, {"box", "overflow-x", "visible"}, {"box", "box-sizing", "border-box"},
			{"img", "appearance", "none"}, {"sel", "box-sizing", "border-box"}, {"sel", "align-content", "center"},
			{"cap", "text-align", "center"}, {"th", "text-align", "center"}, {"row", "visibility", "collapse"},
			{"stray", "display", "none"}, {"dg::backdrop", "background-color", "rgba(0, 0, 0, 0.1)"},
		})
	run(t, "quirks inputs", `<select id=sel></select><input id=txt>`, Options{Quirks: true},
		[]want{{"sel", "box-sizing", "border-box"}, {"txt", "box-sizing", "border-box"}})
}

func TestRenderingHints(t *testing.T) {
	src := `<p id=p align=CENTER></p><div id=div align=middle></div><table><tbody align=absmiddle id=body><tr height=9 width=9 id=tr>
		<td id=zero width=0 height=0></td><td id=wrap nowrap width=50></td></tr></tbody></table>
		<input id=txt align=right width=9><input id=image type=image align=right><embed id=embed hspace=3>
		<hr id=plain size=10><hr id=thin size=1><hr id=shade noshade size=6><hr id=colored color=red>
		<iframe id=yes frameborder=yes></iframe><iframe id=one frameborder=1></iframe>
		<body id=b topmargin=3 leftmargin=4>`
	run(t, "hints", src, Options{}, []want{
		{"p", "text-align", "center"}, {"div", "text-align", "-webkit-center"}, {"body", "text-align", "center"},
		{"tr", "height", "9px"}, {"tr", "width", "auto"}, {"zero", "width", "auto"}, {"zero", "height", "auto"},
		{"wrap", "white-space", "nowrap"},
		{"txt", "float", "none"}, {"txt", "width", "auto"}, {"image", "float", "right"}, {"embed", "margin-left", "3px"},
		{"plain", "height", "8px"}, {"thin", "border-bottom-width", "0px"}, {"thin", "border-top-width", "1px"},
		{"shade", "border-top-width", "3px"}, {"shade", "height", "auto"}, {"colored", "border-top-style", "solid"},
		{"yes", "border-top-width", "0px"}, {"one", "border-top-width", "2px"},
		{"b", "margin-top", "3px"}, {"b", "margin-bottom", "3px"}, {"b", "margin-left", "4px"}, {"b", "margin-right", "4px"},
	})
	run(t, "quirks hints", src, Options{Quirks: true}, []want{{"wrap", "white-space", "normal"}})
}

func TestTableRulesAndFrame(t *testing.T) {
	run(t, "rules", `<table id=t rules=GROUPS><colgroup id=cg></colgroup><tbody id=tb><tr id=tr><td id=td></td></tr></tbody></table>
		<table rules=rows><tr id=rows><td></td></tr></table><table rules=cols border=3 id=bt><tr><td id=cols></td></tr></table>
		<table frame=above id=above></table><table frame=void border=2 id=void></table><table frame=box bordercolor=red id=red></table>
		<table id=none><tr><td id=plain></td></tr></table>`,
		Options{}, []want{
			{"t", "border-top-style", "hidden"}, {"t", "border-collapse", "collapse"}, {"t", "border-top-color", "rgb(0, 0, 0)"},
			{"cg", "border-left-style", "solid"}, {"cg", "border-top-style", "none"}, {"tb", "border-top-style", "solid"},
			{"tr", "border-top-style", "none"}, {"td", "border-top-style", "none"}, {"rows", "border-top-style", "solid"},
			{"bt", "border-top-style", "outset"}, {"cols", "border-left-style", "solid"}, {"cols", "border-top-style", "none"},
			{"cols", "border-left-width", "1px"},
			{"above", "border-top-style", "outset"}, {"above", "border-left-style", "hidden"}, {"void", "border-top-style", "hidden"},
			{"red", "border-top-color", "rgb(255, 0, 0)"},
			{"none", "border-top-style", "none"}, {"none", "border-top-color", "rgb(128, 128, 128)"}, {"plain", "border-top-style", "none"},
		})
}
