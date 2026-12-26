package httpengine

import (
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/AriT93/bobo/internal/engine"
)

// control holds the edits made to one control. The DOM keeps the defaults,
// so a reset only drops these.
type control struct {
	value    *string
	checked  *bool
	selected map[*html.Node]bool // per option
}

func (d *document) edit(n *html.Node) *control {
	if d.state == nil {
		d.state = map[*html.Node]*control{}
	}
	if d.state[n] == nil {
		d.state[n] = &control{}
	}
	return d.state[n]
}

// controlType is the type of an input, textarea, select or button.
func controlType(n *html.Node) string {
	t := strings.ToLower(attr(n, "type"))
	switch n.DataAtom {
	case atom.Textarea:
		return "textarea"
	case atom.Select:
		return "select"
	case atom.Button:
		if t == "reset" || t == "button" {
			return t
		}
		return "submit"
	}
	switch t {
	case "hidden", "search", "tel", "url", "email", "password", "date", "month", "week", "time", "datetime-local", "number", "range", "color", "checkbox", "radio", "file", "submit", "image", "reset", "button":
		return t
	}
	return "text"
}

func isControl(n *html.Node) bool {
	if n.Namespace != "" {
		return false
	}
	switch n.DataAtom {
	case atom.Input, atom.Textarea, atom.Select, atom.Button:
		return true
	}
	return false
}

// formOwner is the form named by the form attribute, else the enclosing one.
func (d *document) formOwner(n *html.Node) *html.Node {
	if id, ok := lookup(n, "form"); ok {
		var owner *html.Node
		seen := false
		elements(d.root, func(e *html.Node) bool {
			if !seen && attr(e, "id") == id {
				seen = true
				if e.DataAtom == atom.Form {
					owner = e
				}
			}
			return !seen
		})
		return owner
	}
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Form && p.Namespace == "" {
			return p
		}
	}
	return nil
}

func disabled(n *html.Node) bool {
	if has(n, "disabled") {
		return true
	}
	for child, p := n, n.Parent; p != nil; child, p = p, p.Parent {
		if p.DataAtom != atom.Fieldset || !has(p, "disabled") {
			continue
		}
		var legend *html.Node
		for c := p.FirstChild; c != nil && legend == nil; c = c.NextSibling {
			if c.DataAtom == atom.Legend {
				legend = c
			}
		}
		if legend == nil || child != legend {
			return true
		}
	}
	return false
}

// visible follows what markup and inline style say. There is no layout.
func visible(n *html.Node) bool {
	if controlType(n) == "hidden" {
		return false
	}
	for child, p := (*html.Node)(nil), n; p != nil; child, p = p, p.Parent {
		if p.Type != html.ElementNode {
			continue
		}
		style := strings.ToLower(strings.ReplaceAll(attr(p, "style"), " ", ""))
		if has(p, "hidden") || strings.Contains(style, "display:none") || strings.Contains(style, "visibility:hidden") {
			return false
		}
		switch p.DataAtom {
		case atom.Template:
			return false
		case atom.Dialog:
			if !has(p, "open") {
				return false
			}
		case atom.Details:
			if child != nil && child.DataAtom != atom.Summary && !has(p, "open") {
				return false
			}
		}
	}
	return true
}

var newlines = strings.NewReplacer("\r", "", "\n", "")

// value is the current value of a control other than a select.
func (d *document) value(n *html.Node) string {
	if c := d.state[n]; c != nil && c.value != nil {
		return *c.value
	}
	switch typ := controlType(n); typ {
	case "textarea":
		return textContent(n)
	case "checkbox", "radio":
		if v, ok := lookup(n, "value"); ok {
			return v
		}
		return "on"
	case "text", "search", "tel", "password", "url", "email":
		return newlines.Replace(attr(n, "value"))
	}
	return attr(n, "value")
}

func (d *document) checked(n *html.Node) bool {
	if c := d.state[n]; c != nil && c.checked != nil {
		return *c.checked
	}
	return has(n, "checked")
}

type option struct {
	node *html.Node
	engine.Option
}

func (d *document) options(sel *html.Node) []option {
	var out []option
	elements(sel, func(n *html.Node) bool {
		if n.DataAtom != atom.Option {
			return true
		}
		text := strings.Join(strings.Fields(textContent(n)), " ")
		o := option{node: n, Option: engine.Option{Label: text, Value: text, Selected: has(n, "selected"),
			Disabled: has(n, "disabled") || n.Parent.DataAtom == atom.Optgroup && has(n.Parent, "disabled")}}
		if v, ok := lookup(n, "label"); ok && v != "" {
			o.Label = v
		}
		if v, ok := lookup(n, "value"); ok {
			o.Value = v
		}
		out = append(out, o)
		return false
	})
	if c := d.state[sel]; c != nil && c.selected != nil {
		for i := range out {
			out[i].Selected = c.selected[out[i].node]
		}
		return out
	}
	if has(sel, "multiple") {
		return out
	}
	// A single select has one choice: the last marked, else the first.
	chosen := -1
	for i := range out {
		if out[i].Selected {
			chosen = i
		}
		out[i].Selected = false
	}
	if size, _ := strconv.Atoi(attr(sel, "size")); chosen < 0 && size <= 1 {
		chosen = slices.IndexFunc(out, func(o option) bool { return !o.Disabled })
	}
	if chosen >= 0 {
		out[chosen].Selected = true
	}
	return out
}

var (
	credentialAutocomplete = regexp.MustCompile(`(?:^|\s)(?:username|current-password|new-password|one-time-code)(?:$|\s)`)
	credentialName         = regexp.MustCompile(`(?i)pass(?:word|wd)?|otp|totp|token|secret|user(?:name)?|login|auth.?code`)
)

// credential marks controls whose values never leave the engine, the same
// ones the Chrome engine blanks.
func credential(n *html.Node) bool {
	return controlType(n) == "password" ||
		credentialAutocomplete.MatchString(strings.ToLower(attr(n, "autocomplete"))) ||
		credentialName.MatchString(attr(n, "name")+" "+attr(n, "id"))
}

// id numbers a control and returns its selector.
func (d *document) id(n *html.Node) string {
	if d.ids == nil {
		d.ids, d.nodes = map[*html.Node]string{}, map[string]*html.Node{}
	}
	sel, ok := d.ids[n]
	if !ok {
		d.nextID++
		v := strconv.Itoa(d.nextID)
		setAttr(n, "data-bobo-id", v)
		sel = `[data-bobo-id="` + v + `"]`
		d.ids[n], d.nodes[sel] = sel, n
	}
	return sel
}

// fields lists the fillable controls, as the Chrome engine's scan does.
func (d *document) fields() []engine.Field {
	if d.root == nil {
		return []engine.Field{}
	}
	forms := map[*html.Node]int{}
	labels := map[string]*html.Node{} // label for=ID, the first one
	ids := map[string]*html.Node{}
	var controls []*html.Node
	elements(d.root, func(n *html.Node) bool {
		if id := attr(n, "id"); id != "" && ids[id] == nil {
			ids[id] = n
		}
		switch {
		case n.DataAtom == atom.Form && n.Namespace == "":
			forms[n] = len(forms)
		case n.DataAtom == atom.Label:
			if f := attr(n, "for"); f != "" && labels[f] == nil {
				labels[f] = n
			}
		case isControl(n):
			controls = append(controls, n)
		}
		return true
	})
	out := []engine.Field{}
	for _, n := range controls {
		typ := controlType(n)
		if typ == "hidden" || typ == "file" || typ == "range" || typ == "color" {
			continue
		}
		form := -1
		if i, ok := forms[d.formOwner(n)]; ok {
			form = i
		}
		f := engine.Field{Form: form, Selector: d.id(n), Type: typ, Name: attr(n, "name"), ID: attr(n, "id"),
			Label: d.label(n, typ, labels, ids), Autocomplete: strings.ToLower(attr(n, "autocomplete")),
			Visible: visible(n), Disabled: disabled(n), Origin: d.origin, Doc: d.token}
		if typ == "checkbox" || typ == "radio" {
			f.Checked = d.checked(n)
		}
		if !credential(n) {
			if typ == "select" {
				for _, o := range d.options(n) {
					f.Options = append(f.Options, o.Option)
					if o.Selected && f.Value == "" {
						f.Value = o.Value
					}
				}
			} else {
				f.Value = d.value(n)
			}
		}
		out = append(out, f)
	}
	return out
}

func (d *document) label(n *html.Node, typ string, labels, ids map[string]*html.Node) string {
	var owner *html.Node
	if id := attr(n, "id"); id != "" {
		owner = labels[id]
	}
	for p := n.Parent; owner == nil && p != nil; p = p.Parent {
		if p.DataAtom == atom.Label {
			owner = p
		}
	}
	label := ""
	if owner != nil {
		// A wrapping label also holds the control's own text.
		var b strings.Builder
		var walk func(*html.Node)
		walk = func(e *html.Node) {
			switch e.DataAtom {
			case atom.Select, atom.Textarea, atom.Datalist, atom.Script, atom.Style:
				return
			}
			if e.Type == html.TextNode {
				b.WriteString(e.Data)
			}
			for c := e.FirstChild; c != nil; c = c.NextSibling {
				walk(c)
			}
		}
		walk(owner)
		label = b.String()
	}
	if label == "" {
		label = first(attr(n, "aria-label"), attr(n, "placeholder"))
	}
	if label == "" {
		var parts []string
		for _, id := range strings.Fields(attr(n, "aria-labelledby")) {
			if t := ids[id]; t != nil {
				parts = append(parts, first(attr(t, "aria-label"), textContent(t)))
			}
		}
		label = strings.Join(parts, " ")
	}
	if strings.TrimSpace(label) == "" && (typ == "submit" || typ == "button" || typ == "reset" || typ == "image") {
		text := ""
		if n.DataAtom == atom.Button {
			text = strings.TrimSpace(textContent(n))
		}
		label = first(text, attr(n, "value"), attr(n, "alt"), attr(n, "title"))
		if label == "" {
			elements(n, func(e *html.Node) bool {
				if label == "" {
					label = first(attr(e, "aria-label"), attr(e, "alt"), attr(e, "title"))
					if e.Data == "title" && e.Namespace == "svg" {
						label = textContent(e)
					}
				}
				return label == ""
			})
		}
	}
	r := []rune(strings.Join(strings.Fields(label), " "))
	return string(r[:min(len(r), 80)])
}

func first(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

// snapshotTree copies the DOM with the current control values.
func (d *document) snapshotTree() *html.Node {
	var clone func(*html.Node) *html.Node
	clone = func(n *html.Node) *html.Node {
		c := &html.Node{Type: n.Type, DataAtom: n.DataAtom, Data: n.Data, Namespace: n.Namespace, Attr: slices.Clone(n.Attr)}
		for child := n.FirstChild; child != nil; child = child.NextSibling {
			c.AppendChild(clone(child))
		}
		if n.DataAtom == atom.Input && strings.EqualFold(attr(n, "type"), "password") {
			removeAttr(c, "value")
		}
		if n.Type == html.ElementNode && isControl(n) {
			d.apply(n, c)
		}
		return c
	}
	return clone(d.root)
}

// apply writes the current state of n into its copy c.
func (d *document) apply(n, c *html.Node) {
	edit := d.state[n]
	setText := func(v string) {
		for c.FirstChild != nil {
			c.RemoveChild(c.FirstChild)
		}
		c.AppendChild(&html.Node{Type: html.TextNode, Data: v})
	}
	switch controlType(n) {
	case "hidden", "file", "range", "color", "password", "submit", "button", "reset", "image":
	case "checkbox", "radio":
		removeAttr(c, "checked")
		if d.checked(n) {
			setAttr(c, "checked", "")
		}
	case "select":
		if edit == nil || edit.selected == nil || credential(n) {
			return
		}
		// Options come in the same order in the copy.
		var i int
		elements(c, func(o *html.Node) bool {
			if o.DataAtom != atom.Option {
				return true
			}
			options := d.options(n)
			removeAttr(o, "selected")
			if i < len(options) && options[i].Selected {
				setAttr(o, "selected", "")
			}
			i++
			return false
		})
	case "textarea":
		if credential(n) {
			setText("")
		} else if edit != nil && edit.value != nil {
			setText(*edit.value)
		}
	default:
		if credential(n) {
			if attr(n, "value") != "" || edit != nil {
				setAttr(c, "value", "")
			}
		} else if edit != nil && edit.value != nil {
			setAttr(c, "value", *edit.value)
		}
	}
}
