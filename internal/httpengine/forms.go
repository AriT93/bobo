package httpengine

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/AriT93/bobo/internal/engine"
)

// FormFields lists the controls of the current document.
func (s *Session) FormFields(ctx context.Context) ([]engine.Field, error) {
	if err := alive(s.ctx); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.doc == nil {
		return []engine.Field{}, nil
	}
	return s.doc.fields(), nil
}

// control finds the node f names, in the document f was scanned in and only
// when that document's origin is origin. Callers hold s.mu.
func (s *Session) control(origin string, f engine.Field) (*document, *html.Node, error) {
	d := s.doc
	switch {
	case origin == "" || f.Origin != origin || d == nil || d.root == nil || d.origin != origin:
		return nil, nil, fmt.Errorf("%w (origin)", engine.ErrFillAborted)
	case f.Doc == "" || d.token != f.Doc:
		return nil, nil, fmt.Errorf("%w (document)", engine.ErrFillAborted)
	}
	n := d.nodes[f.Selector]
	if n == nil {
		return nil, nil, fmt.Errorf("%w (node)", engine.ErrFillAborted)
	}
	return d, n, nil
}

// FillField replaces the text of f. Errors never contain text.
func (s *Session) FillField(ctx context.Context, origin string, f engine.Field, text string) error {
	if err := alive(s.ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, n, err := s.control(origin, f)
	if err != nil {
		return fmt.Errorf("fill %s: %w", f.Selector, err)
	}
	if n.DataAtom != atom.Input && n.DataAtom != atom.Textarea || disabled(n) || has(n, "readonly") {
		return fmt.Errorf("fill %s: %w (node)", f.Selector, engine.ErrFillAborted)
	}
	switch controlType(n) {
	case "hidden", "file", "range", "color", "checkbox", "radio", "submit", "button", "reset", "image":
		return fmt.Errorf("fill %s: could not focus the field", f.Selector)
	}
	if !visible(n) {
		return fmt.Errorf("fill %s: could not focus the field", f.Selector)
	}
	s.private.Store(true)
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	if n.DataAtom == atom.Input {
		text = newlines.Replace(text)
	}
	if limit, err := strconv.Atoi(attr(n, "maxlength")); err == nil && limit >= 0 {
		if r := []rune(text); len(r) > limit {
			text = string(r[:limit])
		}
	}
	d.edit(n).value = &text
	return nil
}

// Submit submits the form owning f, with its first submit button if it has
// one. Snapshot sends it. A control outside a form has nothing to submit
// without script.
func (s *Session) Submit(ctx context.Context, origin string, f engine.Field) error {
	if err := alive(s.ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, n, err := s.control(origin, f)
	if err != nil {
		return err
	}
	if disabled(n) {
		return engine.ErrFillAborted
	}
	s.private.Store(true)
	form := d.formOwner(n)
	if form == nil {
		return nil
	}
	var button *html.Node
	elements(d.root, func(e *html.Node) bool {
		if button == nil && isControl(e) && (e.DataAtom == atom.Input || e.DataAtom == atom.Button) &&
			controlType(e) == "submit" && !disabled(e) && d.formOwner(e) == form {
			button = e
		}
		return button == nil
	})
	return s.submit(d, form, button)
}

// Activate clicks a control or selects an option.
func (s *Session) Activate(ctx context.Context, f engine.Field, option *string) error {
	if err := alive(s.ctx); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, n, err := s.control(f.Origin, f)
	if err != nil || disabled(n) {
		return engine.ErrFillAborted
	}
	s.private.Store(true)
	if option != nil {
		return d.choose(n, *option)
	}
	switch controlType(n) {
	case "checkbox":
		on := !d.checked(n)
		d.edit(n).checked = &on
	case "radio":
		form, name := d.formOwner(n), attr(n, "name")
		var group []*html.Node
		elements(d.root, func(e *html.Node) bool {
			if name != "" && e != n && isControl(e) && controlType(e) == "radio" && attr(e, "name") == name && d.formOwner(e) == form {
				group = append(group, e)
			}
			return true
		})
		for _, e := range group {
			off := false
			d.edit(e).checked = &off
		}
		on := true
		d.edit(n).checked = &on
	case "submit", "image":
		if form := d.formOwner(n); form != nil && (n.DataAtom == atom.Input || n.DataAtom == atom.Button) {
			return s.submit(d, form, n)
		}
	case "reset":
		if form := d.formOwner(n); form != nil {
			for e := range d.state {
				if d.formOwner(e) == form {
					delete(d.state, e)
				}
			}
		}
	}
	return nil
}

func (d *document) choose(n *html.Node, value string) error {
	if n.DataAtom != atom.Select {
		return engine.ErrFillAborted
	}
	options := d.options(n)
	for _, o := range options {
		if o.Value != value || o.Disabled {
			continue
		}
		selected := map[*html.Node]bool{}
		if has(n, "multiple") {
			for _, other := range options {
				selected[other.node] = other.Selected
			}
			selected[o.node] = !o.Selected
		} else {
			selected[o.node] = true
		}
		d.edit(n).selected = selected
		return nil
	}
	return engine.ErrFillAborted
}

// submit queues the form for Snapshot. Callers hold s.mu.
func (s *Session) submit(d *document, form, button *html.Node) error {
	nav, err := d.submission(form, button)
	if err != nil || nav == nil {
		return err
	}
	s.pending = nav
	return nil
}
