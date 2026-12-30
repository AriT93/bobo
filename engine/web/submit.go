package web

// Form submission: the entry list and the three encodings.

import (
	"strings"

	"github.com/AriT93/bobo/engine/csp"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/encoding"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
	"golang.org/x/net/html/atom"
)

type formEntry struct {
	name  string
	value *string // nil for a file input without files
	file  idl.Any
}

func (w *Window) customFormEntries(out *[]formEntry, name string, value idl.Any) error {
	if value == nil {
		return nil
	}
	v, err := bind.ToAny(nil)(&bind.Ctx{Realm: w.rl}, value)
	if err != nil {
		return err
	}
	if v.Kind() == js.KindString {
		s, err := w.rl.ToString(v)
		if err != nil {
			return err
		}
		s = js.USVString(s)
		*out = append(*out, formEntry{name: js.USVString(name), value: &s})
		return nil
	}
	file, err := w.call("blob", "isFile", v)
	if err != nil {
		return err
	}
	if file == js.True {
		*out = append(*out, formEntry{name: js.USVString(name), file: value})
		return nil
	}
	formData, err := w.call("formdata", "is", v)
	if err != nil {
		return err
	}
	if formData != js.True {
		return idl.TypeErrorf("invalid custom element form value")
	}
	list, err := w.call("formdata", "list", v)
	if err != nil {
		return err
	}
	length, err := w.rl.Get(list, "length")
	if err != nil {
		return err
	}
	count, _ := length.Float()
	for k := 0; k < int(count); k++ {
		pair, err := w.rl.Get(list, k)
		if err != nil {
			return err
		}
		key, err := w.rl.Get(pair, 0)
		if err != nil {
			return err
		}
		keyString, err := w.rl.ToString(key)
		if err != nil {
			return err
		}
		item, err := w.rl.Get(pair, 1)
		if err != nil {
			return err
		}
		if item.Kind() == js.KindString {
			s, err := w.rl.ToString(item)
			if err != nil {
				return err
			}
			s = js.USVString(s)
			*out = append(*out, formEntry{name: js.USVString(keyString), value: &s})
		} else {
			v, err := bind.Any(&bind.Ctx{Realm: w.rl}, item)
			if err != nil {
				return err
			}
			*out = append(*out, formEntry{name: js.USVString(keyString), file: v})
		}
	}
	return nil
}

// direction is the value of a dirname entry.
func direction(n *dom.Node) string {
	for v := n; v != nil && v.Type == dom.ElementNode; v = v.Parent {
		switch lower(getAttr(v, "dir")) {
		case "rtl":
			return "rtl"
		case "ltr":
			return "ltr"
		}
	}
	return "ltr"
}

// entries constructs the entry list, but for the formdata event.
func (f *form) entries(submitter *dom.Node, charset string) (out []formEntry) {
	add := func(name, value string) {
		v := js.USVString(value)
		out = append(out, formEntry{name: js.USVString(name), value: &v})
	}
	r := f.n.Root()
	for n := r; n != nil; n = n.Next(r) {
		if !listed(n) && !n.Is(atom.Input) && !customFormAssociated(n) || formOwner(n) != f.n {
			continue
		}
		name := getAttr(n, "name")
		typ := ""
		if n.Is(atom.Input) {
			typ = inputType(n)
		}
		button := n.Is(atom.Button) || typ == "submit" || typ == "image" || typ == "button" || typ == "reset"
		if disabled(n) || ancestor(n, atom.Datalist) != nil || button && n != submitter ||
			(typ == "checkbox" || typ == "radio") && !isChecked(n) {
			continue
		}
		if typ == "image" {
			prefix := ""
			if name != "" {
				prefix = name + "."
			}
			add(prefix+"x", "0")
			add(prefix+"y", "0")
			continue
		}
		if customFormAssociated(n) {
			ce := f.w.obj(n).(based).base().ce
			if ce.formValueSet && (name != "" || ce.formValueFormData) {
				for _, entry := range ce.formValue {
					if !ce.formValueFormData {
						entry.name = js.USVString(name)
					}
					out = append(out, entry)
				}
			}
			continue
		}
		if name == "" || n.Is(atom.Object) || n.Is(atom.Fieldset) || n.Is(atom.Output) {
			continue
		}
		switch {
		case n.Is(atom.Select):
			for _, o := range selectOptions(n) {
				if isSelected(o) && !disabled(o) {
					add(name, optionValue(o))
				}
			}
		case typ == "file":
			if control, ok := f.w.obj(n).(based); ok {
				if files := control.base().selectedFiles(); len(files) > 0 {
					for _, file := range files {
						out = append(out, formEntry{name: js.USVString(name), file: file.value})
					}
					continue
				}
			}
			out = append(out, formEntry{name: js.USVString(name)})
		case typ == "hidden" && lower(name) == "_charset_":
			add(name, charset)
		case n.Is(atom.Textarea):
			add(name, strings.ReplaceAll(controlValue(n), "\n", "\r\n"))
		case n.Is(atom.Button):
			add(name, getAttr(n, "value"))
		default:
			add(name, controlValue(n))
		}
		if dir := getAttr(n, "dirname"); dir != "" && (n.Is(atom.Textarea) || n.Is(atom.Input)) {
			add(dir, direction(n))
		}
	}
	return out
}

func (w *Window) entryList(list []formEntry) (js.Value, error) {
	rl := w.rl
	out := make([]js.Value, len(list))
	for i, e := range list {
		name, err := rl.NewString(e.name)
		if err != nil {
			return js.Undefined, err
		}
		value := js.Null
		if e.file != nil {
			value, err = bind.ToAny(nil)(&bind.Ctx{Realm: rl}, e.file)
			if err != nil {
				return js.Undefined, err
			}
		}
		if e.value != nil {
			if value, err = rl.NewString(*e.value); err != nil {
				return js.Undefined, err
			}
		}
		if out[i], err = rl.NewArray(name, value); err != nil {
			return js.Undefined, err
		}
	}
	return rl.NewArray(out...)
}

// formCharset picks the encoding of a submission.
func (f *form) formCharset() *encoding.Encoding {
	for _, label := range dom.Tokens(f.attr("accept-charset")) {
		if e, ok := encoding.Lookup(label); ok {
			return e.OutputEncoding()
		}
	}
	if e, ok := encoding.Lookup(f.n.Document().Info.Encoding); ok {
		return e.OutputEncoding()
	}
	return encoding.UTF8
}

// navigate gives the form to the host as a navigation.
// navigate submits the entries. It is submitted by the user or as the user
// would, or else by form.submit().
func (f *form) navigate(submitter *dom.Node, submitted bool) error {
	w := f.w
	if f.building || f.n.Document() != w.doc.n || !f.n.Connected() {
		return nil
	}
	pick := func(name string) string {
		if submitter != nil && submitter.HasAttributeNS("", "form"+name) {
			return getAttr(submitter, "form"+name)
		}
		return f.attr(name)
	}
	if w.flags&csp.SandboxForms != 0 {
		w.host.Console("error", "the sandbox of the frame forbids forms")
		return nil
	}
	method := lower(pick("method"))
	if method == "dialog" {
		if d := ancestor(f.n, atom.Dialog); d != nil {
			v := idl.Optional[string]{}
			if submitter != nil && submitter.HasAttributeNS("", "value") {
				v = idl.Some(getAttr(submitter, "value"))
			}
			return w.obj(d).(*node).Close(v)
		}
		return nil
	}
	u, err := w.resolve(f.n.Document(), pick("action"))
	if err != nil {
		return nil
	}
	enctype := lower(pick("enctype"))
	if method != "post" || enctype != "multipart/form-data" && enctype != "text/plain" {
		enctype = "application/x-www-form-urlencoded"
	}
	charset := f.formCharset()
	f.building = true
	defer func() { f.building = false }()
	// The formdata event runs scripts, which may change the entries.
	list, err := w.entryList(f.entries(submitter, charset.Name()))
	if err != nil {
		return err
	}
	self, err := binding.Classes.Wrap(w.rl, w.obj(f.n).(idl.Object))
	if err != nil {
		return err
	}
	name, err := w.rl.NewString(enctype)
	if err != nil {
		return err
	}
	label, err := w.rl.NewString(charset.Name())
	if err != nil {
		return err
	}
	r, err := w.call("formdata", "submit", self, list, name, label)
	if err != nil {
		return err
	}
	data, err := w.rl.Get(r, 0)
	if err != nil {
		return err
	}
	kind, err := w.rl.Get(r, 1)
	if err != nil {
		return err
	}
	body, err := w.rl.Bytes(data)
	if err != nil {
		return err
	}
	contentType, err := w.rl.ToString(kind)
	if err != nil {
		return err
	}
	if !f.n.Connected() {
		return nil
	}
	nav := Navigation{Method: "GET"}
	switch {
	case method == "post":
		// The host bounds the size.
		nav.Method, nav.Body, nav.ContentType = "POST", string(body), contentType
	case u.Protocol() != "mailto:" && u.Protocol() != "data:" && u.Protocol() != "javascript:":
		u.SetSearch(string(body))
	}
	nav.URL = u.Href()
	target := getAttr(f.n, "target")
	if submitter != nil && submitter.HasAttributeNS("", "formtarget") {
		target = getAttr(submitter, "formtarget")
	} else if !f.n.HasAttributeNS("", "target") {
		target = w.targetOf(f.n, "target")
	}
	f.plan(target, nav, submitted)
	return nil
}

// plan navigates in a task of its own, so that the submission of a button takes
// the place of what its click handler submitted, and one request is sent. The
// submissions of a script replace each other only for the same target. A change
// of the location of the target in the meantime wins.
func (f *form) plan(target string, nav Navigation, submitted bool) {
	w := f.w
	if submitted || f.planned == nil {
		f.planned = map[string]*Navigation{}
	}
	f.planned[target] = &nav
	frame := w.existing(target)
	var moves int
	if frame != nil {
		moves = frame.moves
	}
	w.page.all.planned++
	w.loop.Post(js.SourceDOM, func() error {
		w.page.all.planned--
		if w.gone || f.planned[target] != &nav {
			return nil
		}
		delete(f.planned, target)
		if frame == nil || frame.moves == moves {
			w.follow(f.n, target, nav)
		}
		return nil
	})
}

// Planned calls f once the forms that were submitted until now have been sent.
// It is for the host, in a task.
func (p *Page) Planned(f func()) {
	if p.all.planned == 0 {
		f()
		return
	}
	p.Loop.Post(js.SourceDOM, func() error { f(); return nil })
}

// formNatives are what new FormData(form, submitter) needs.
func (n *natives) forms() {
	w := n.w
	n.add("formEntries", 2, func(c *js.Call) (js.Value, error) {
		o, _ := w.rt.Unwrap(c.Arg(0))
		f, ok := o.(*form)
		if !ok {
			return js.Undefined, js.TypeErrorf("not a form")
		}
		var submitter *dom.Node
		if v := c.Arg(1); !v.IsNullish() {
			o, _ := w.rt.Unwrap(v)
			e, ok := o.(based)
			if !ok || !isSubmit(e.base().n) {
				return js.Undefined, js.TypeErrorf("the submitter is not a submit button")
			}
			if submitter = e.base().n; formOwner(submitter) != f.n {
				return js.Undefined, w.exception(c.Realm, &idl.DOMException{Name: "NotFoundError", Message: "the button is of another form"})
			}
		}
		if f.building {
			return js.Undefined, w.exception(c.Realm, &idl.DOMException{Name: "InvalidStateError", Message: "the entry list is being made"})
		}
		return w.entryList(f.entries(submitter, f.formCharset().Name()))
	})
	// sniffEncoding(bytes, label) is the encoding of a document that arrived by
	// XMLHttpRequest, and setEncoding(document, name) records it.
	n.add("sniffEncoding", 2, func(c *js.Call) (js.Value, error) {
		b, err := bytesArg(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		label, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		s := encoding.Sniff(b, encoding.SniffOptions{Label: label, Default: encoding.UTF8})
		return c.Realm.NewString(s.Encoding.Name())
	})
	n.add("setEncoding", 2, func(c *js.Call) (js.Value, error) {
		o, _ := w.rt.Unwrap(c.Arg(0))
		name, err := str0(c, 1)
		if d, ok := o.(*document); ok && err == nil {
			d.n.Info.Encoding = name
		}
		return js.Undefined, err
	})
	n.add("encodeForm", 2, func(c *js.Call) (js.Value, error) {
		label, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		s, err := str0(c, 1)
		if err != nil {
			return js.Undefined, err
		}
		e, ok := encoding.Lookup(label)
		if !ok {
			e = encoding.UTF8
		}
		out, err := e.OutputEncoding().NewEncoder(encoding.EncodeHTML).Encode(nil, js.USVString(s), false)
		if err != nil {
			return js.Undefined, js.TypeErrorf("the text cannot be encoded")
		}
		return newBytes(c.Realm, out)
	})
}
