package style

import (
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/sheet"
)

func userAgentSheets(bool) []*sheet.Sheet { return nil }

// attached returns the declarations that the element carries itself.
func (e *Engine) attached(el selector.Element) []*block {
	var out []*block
	if src, ok := el.Attr("", "style"); ok {
		decls := sheet.ParseStyleAttribute(src, sheet.Options{Quirks: e.opts.Quirks})
		if len(decls) > 0 {
			out = append(out, &block{decls: decls, origin: Author, depth: treeDepth(el.ShadowHost()), inline: true})
		}
	}
	return out
}
