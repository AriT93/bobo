package html

import (
	"github.com/AriT93/bobo/engine/dom"
	a "golang.org/x/net/html/atom"
)

type selection struct{ content, option *Node }

// Track the first selectedcontent and the selected option as elements arrive.
// This avoids rescanning the entire select for each new option.
func (p *parser) trackSelection(n *Node) {
	if n.NamespaceURI != dom.HTML {
		return
	}
	for parent := n.Parent; parent != nil; parent = parent.Parent {
		if parent.NamespaceURI != dom.HTML {
			continue
		}
		if parent.DataAtom == a.Option || parent.Data == "selectedcontent" {
			return
		}
		if parent.DataAtom != a.Select {
			continue
		}
		if parent.HasAttribute("multiple") {
			return
		}
		if p.selections == nil {
			p.selections = make(map[*Node]*selection)
		}
		s := p.selections[parent]
		if s == nil {
			s = &selection{}
			p.selections[parent] = s
			p.selects = append(p.selects, s)
		}
		if n.DataAtom == a.Option {
			if s.option == nil || n.HasAttribute("selected") {
				s.option = n
			}
		} else if s.content == nil {
			s.content = n
		}
		return
	}
}

func (p *parser) fillSelections() {
	// Outer selects go first, or each level would copy the copies below it.
	for _, s := range p.selects {
		if s.content == nil || s.option == nil {
			continue
		}
		s.content.SetTextContent("")
		for c := s.option.FirstChild; c != nil; c = c.NextSibling {
			clone, err := c.CloneNode(true)
			if err == nil {
				s.content.AppendChild(clone)
			}
		}
	}
	p.selections, p.selects = nil, nil
}
