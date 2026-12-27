package httpengine

import (
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// index holds what every control needs to know about its surroundings. It is
// built in one pass, so no control walks the tree by itself and a page with
// many controls stays linear. It is built on first use: the tree does not
// change after prepare, only attributes that the index does not read.
type index struct {
	controls []*html.Node // in document order
	forms    map[*html.Node]int
	ids      map[string]*html.Node // first element per id
	labelFor map[string]*html.Node // first label per for attribute
	info     map[*html.Node]controlInfo
	members  map[*html.Node][]*html.Node // controls per form
	radios   map[radioGroup][]*html.Node
	texts    map[textKey]string
}

type controlInfo struct {
	form     *html.Node // owner
	label    *html.Node // enclosing label
	disabled bool
	hidden   bool
	datalist bool // inside a datalist
}

type radioGroup struct {
	form *html.Node
	name string
}

// surroundings is what an element passes on to its children.
type surroundings struct {
	form, label                *html.Node
	disabled, hidden, datalist bool
}

func (d *document) index() *index {
	if d.idx != nil {
		return d.idx
	}
	x := &index{forms: map[*html.Node]int{}, ids: map[string]*html.Node{}, labelFor: map[string]*html.Node{},
		info: map[*html.Node]controlInfo{}, members: map[*html.Node][]*html.Node{},
		radios: map[radioGroup][]*html.Node{}, texts: map[textKey]string{}}
	d.idx = x
	if d.root == nil {
		return x
	}
	x.walk(d.root, surroundings{})
	// A form attribute may name an element further on, so owners come last.
	for _, n := range x.controls {
		info := x.info[n]
		if id, ok := lookup(n, "form"); ok {
			info.form = nil
			if owner := x.ids[id]; owner != nil && owner.DataAtom == atom.Form {
				info.form = owner
			}
			x.info[n] = info
		}
		if info.form != nil {
			x.members[info.form] = append(x.members[info.form], n)
		}
		if controlType(n) == "radio" {
			if name := attr(n, "name"); name != "" {
				key := radioGroup{info.form, name}
				x.radios[key] = append(x.radios[key], n)
			}
		}
	}
	return x
}

func (x *index) walk(parent *html.Node, in surroundings) {
	// What a disabled fieldset or a closed details lets through.
	var legend *html.Node
	fieldset := parent.DataAtom == atom.Fieldset && has(parent, "disabled")
	details := parent.DataAtom == atom.Details && !has(parent, "open")
	for n := parent.FirstChild; n != nil; n = n.NextSibling {
		if n.Type != html.ElementNode {
			continue
		}
		s := in
		if fieldset {
			if legend == nil && n.DataAtom == atom.Legend {
				legend = n
			} else {
				s.disabled = true
			}
		}
		if details && n.DataAtom != atom.Summary {
			s.hidden = true
		}
		style := strings.ToLower(strings.ReplaceAll(attr(n, "style"), " ", ""))
		if has(n, "hidden") || strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden") ||
			n.DataAtom == atom.Template || n.DataAtom == atom.Dialog && !has(n, "open") {
			s.hidden = true
		}
		if id := attr(n, "id"); id != "" && x.ids[id] == nil {
			x.ids[id] = n
		}
		switch {
		case n.DataAtom == atom.Form && n.Namespace == "":
			x.forms[n] = len(x.forms)
			s.form = n
		case n.DataAtom == atom.Label:
			if f := attr(n, "for"); f != "" && x.labelFor[f] == nil {
				x.labelFor[f] = n
			}
			s.label = n
		case n.DataAtom == atom.Datalist:
			s.datalist = true
		case isControl(n):
			x.controls = append(x.controls, n)
			x.info[n] = controlInfo{form: s.form, label: s.label, hidden: s.hidden,
				disabled: s.disabled || has(n, "disabled"), datalist: s.datalist}
		}
		if n.DataAtom != atom.Template {
			x.walk(n, s)
		}
	}
}

// formOwner is the form named by the form attribute, else the enclosing one.
func (d *document) formOwner(n *html.Node) *html.Node { return d.index().info[n].form }

func (d *document) disabled(n *html.Node) bool { return d.index().info[n].disabled }

// visible follows what markup and inline style say. There is no layout.
func (d *document) visible(n *html.Node) bool {
	return controlType(n) != "hidden" && !d.index().info[n].hidden
}

type textKey struct {
	node *html.Node
	// own leaves out the text of controls inside a label.
	own bool
}

// Label text is cut short anyway, so only so much of an element is read.
const (
	labelNodes = 1000
	labelBytes = 400
)

// text is the start of an element's text, read once per element: one element
// can name any number of controls.
func (x *index) text(n *html.Node, own bool) string {
	key := textKey{n, own}
	if s, ok := x.texts[key]; ok {
		return s
	}
	var b strings.Builder
	budget := labelNodes
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if own {
			switch n.DataAtom {
			case atom.Select, atom.Textarea, atom.Datalist, atom.Script, atom.Style:
				return
			}
		}
		if n.Type == html.TextNode {
			b.WriteString(n.Data[:min(len(n.Data), 8*labelBytes)])
		}
		for c := n.FirstChild; c != nil && budget > 0 && b.Len() < labelBytes; c = c.NextSibling {
			budget--
			walk(c)
		}
	}
	walk(n)
	s := strings.ToValidUTF8(strings.Join(strings.Fields(b.String()), " "), "")
	x.texts[key] = s
	return s
}
