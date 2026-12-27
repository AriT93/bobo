package web

import (
	"fmt"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/syntax"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// style is a CSSStyleDeclaration: that of a style attribute, or a read-only
// one of getComputedStyle.
type style struct {
	w      *Window
	n      *node
	items  []item
	source string // the attribute that items was parsed from
	parsed bool
	rule   *cssRule // whose declarations it has, else nil
	from   *sheet.Declaration

	of     *dom.Node // of getComputedStyle, else nil
	pseudo string
}

// item is a declaration of a longhand or of a custom property.
type item struct {
	name      string
	value     property.Value
	text      string             // of a custom property or a value with var()
	from      *property.Property // the shorthand that text is a value of
	important bool
}

func (i *item) String() string {
	switch {
	case i.from != nil:
		return ""
	case i.text != "" || i.value == nil:
		return i.text
	}
	return i.value.String()
}

func (n *node) Style() api.CSSStyleProperties {
	if n.css == nil {
		n.css = &style{w: n.w, n: n}
	}
	return n.css
}

func (*style) IDLName() string { return "CSSStyleProperties" }
func (s *style) TraceJS(t idl.Trace) {
	if s.n != nil {
		s.n.n.TraceTo(t)
	}
	if s.of != nil {
		s.of.TraceTo(t)
	}
	if s.rule != nil {
		t.Keep(s.rule.self)
	}
}

// longhands is what a computed style lists.
var longhands = slices.Collect(func(yield func(string) bool) {
	for _, name := range property.Names() {
		if p := property.Lookup(name); p.Name == name && !p.IsShorthand() && !yield(name) {
			return
		}
	}
})

func (s *style) list() []item {
	if s.rule != nil {
		s.load()
		return s.items
	}
	if s.n != nil {
		if v := s.n.attr("style"); !s.parsed || v != s.source {
			s.parse(v)
		}
	}
	return s.items
}

// load takes the declarations of a rule.
func (s *style) load() {
	l := s.rule.decls()
	if l == nil {
		if d, ok := s.rule.r.(*sheet.Descriptors); ok && !s.parsed {
			s.parsed = true
			for _, d := range d.List {
				s.items = append(s.items, item{name: d.Name, text: d.Text})
			}
		}
		return
	}
	var first *sheet.Declaration
	if len(*l) > 0 {
		first = &(*l)[0]
	}
	if s.parsed && first == s.from {
		return
	}
	s.items, s.parsed, s.from = nil, true, first
	for _, d := range *l {
		s.put(d, true)
	}
}

func (s *style) quirks() bool {
	if s.rule != nil {
		o := s.rule.sheet()
		return o != nil && o.s.Quirks
	}
	return s.n != nil && s.n.n.Document().Mode == dom.Quirks
}

func (s *style) parse(src string) {
	s.source, s.parsed, s.items = src, true, nil
	quirks := s.quirks()
	for _, d := range sheet.ParseStyleAttribute(js.USVString(src), sheet.Options{Quirks: quirks}) {
		s.put(d, true)
	}
}

// apply adds a compiled declaration. It tells whether anything changed.
func (s *style) apply(d sheet.Declaration) (changed bool) { return s.put(d, false) }

// put is apply for a declaration that a script sets, or for one of a block. An
// important declaration there wins over a later one.
func (s *style) put(d sheet.Declaration, block bool) (changed bool) {
	put := func(v item) {
		v.important = d.Important
		i := slices.IndexFunc(s.items, func(o item) bool { return o.name == v.name })
		if i < 0 {
			s.items = append(s.items, v)
			changed = true
			return
		}
		if s.items[i].important && !v.important && block {
			return
		}
		if old := &s.items[i]; old.String() != v.String() || old.important != v.important || old.from != v.from {
			s.items[i] = v
			changed = true
		}
	}
	switch {
	case d.Property == nil:
		put(item{name: d.Custom, text: d.Text})
	case d.Pending != nil:
		text := strings.TrimSpace(syntax.Serialize(d.Pending))
		if !d.Property.IsShorthand() {
			put(item{name: d.Property.Name, text: text})
			break
		}
		for _, id := range d.Property.Longhands {
			put(item{name: property.ByID(id).Name, text: text, from: d.Property})
		}
	default:
		for _, v := range d.Set {
			put(item{name: property.ByID(v.ID).Name, value: v.Value})
		}
	}
	return changed
}

// find looks in the declarations that list returned last.
func (s *style) find(name string) *item {
	for i := range s.items {
		if s.items[i].name == name {
			return &s.items[i]
		}
	}
	return nil
}

// shorthand gives the text of a shorthand, if its longhands allow one.
func (s *style) shorthand(p *property.Property) (text string, important bool) {
	var pending *item
	for i, id := range p.Longhands {
		v := s.find(property.ByID(id).Name)
		if v == nil || i > 0 && v.important != important {
			return "", false
		}
		important = v.important
		if v.text != "" {
			pending = v
		}
	}
	if pending != nil {
		for _, id := range p.Longhands {
			if v := s.find(property.ByID(id).Name); v.from != p || v.text != pending.text {
				return "", false
			}
		}
		return pending.text, important
	}
	return p.Serialize(func(id property.ID) property.Value { return s.find(property.ByID(id).Name).value }), important
}

func propertyName(name string) string {
	if strings.HasPrefix(name, "--") {
		return name
	}
	name = lower(name)
	if p := property.Lookup(name); p != nil {
		return p.Name
	}
	return name
}

func (s *style) GetPropertyValue(name string) (string, error) {
	name = propertyName(name)
	if s.of != nil {
		if s.of.Document() != s.w.doc.n || property.Lookup(name) == nil && !strings.HasPrefix(name, "--") {
			return "", nil
		}
		return s.w.view().ResolvedValue(s.of, s.pseudo, name)
	}
	s.list()
	if p := property.Lookup(name); p != nil && p.IsShorthand() {
		v, _ := s.shorthand(p)
		return v, nil
	}
	if v := s.find(name); v != nil {
		return v.String(), nil
	}
	return "", nil
}

func (s *style) GetPropertyPriority(name string) (string, error) {
	if s.of != nil {
		return "", nil
	}
	s.list()
	name = propertyName(name)
	if p := property.Lookup(name); p != nil && p.IsShorthand() {
		for _, id := range p.Longhands {
			if v := s.find(property.ByID(id).Name); v == nil || !v.important {
				return "", nil
			}
		}
		return "important", nil
	}
	if v := s.find(name); v != nil && v.important {
		return "important", nil
	}
	return "", nil
}

func (s *style) writable() error {
	if s.of != nil {
		return idl.NewDOMException("NoModificationAllowedError", "a computed style is read-only")
	}
	if s.rule != nil && s.rule.decls() == nil {
		return idl.NewDOMException("NoModificationAllowedError", "descriptors are read-only")
	}
	return nil
}

func (s *style) SetProperty(name, value, priority string) error {
	if err := s.writable(); err != nil {
		return err
	}
	name = propertyName(name)
	if !strings.HasPrefix(name, "--") && property.Lookup(name) == nil {
		return nil
	}
	if strings.TrimSpace(value) == "" && !strings.HasPrefix(name, "--") || value == "" {
		_, err := s.RemoveProperty(name)
		return err
	}
	if priority != "" && lower(priority) != "important" {
		return nil
	}
	value = strings.TrimSpace(js.USVString(value))
	d := &syntax.Declaration{Name: name, Value: syntax.Trim(syntax.ParseValues(value)), Text: value, Important: priority != ""}
	c, ok := sheet.Compile(d, property.Options{Quirks: s.quirks()})
	if !ok {
		return nil
	}
	s.list()
	if s.apply(c) {
		s.write()
	}
	return nil
}

func (s *style) RemoveProperty(name string) (string, error) {
	if err := s.writable(); err != nil {
		return "", err
	}
	name = propertyName(name)
	old, _ := s.GetPropertyValue(name)
	names := map[string]bool{name: true}
	if p := property.Lookup(name); p != nil {
		for _, id := range p.Longhands {
			names[property.ByID(id).Name] = true
		}
	}
	size := len(s.list())
	s.items = slices.DeleteFunc(s.items, func(i item) bool { return names[i.name] })
	if len(s.items) != size {
		s.write()
	}
	return old, nil
}

// write puts the declarations into the attribute or the rule.
func (s *style) write() {
	if s.rule != nil {
		text := s.text() // before the sheet may be compiled again
		done := s.rule.edit()
		l := s.rule.decls()
		*l = sheet.ParseStyleAttribute(text, sheet.Options{Quirks: s.quirks()})
		if s.from = nil; len(*l) > 0 {
			s.from = &(*l)[0]
		}
		done()
		return
	}
	s.source, s.parsed = s.text(), true
	s.n.set("style", s.source)
}

// shorthandsOf lists the shorthands of a longhand, the widest first.
var shorthandsOf = func() map[string][]*property.Property {
	m := map[string][]*property.Property{}
	for _, name := range property.Names() {
		if p := property.Lookup(name); p.IsShorthand() && p.Name == name && name != "all" {
			for _, id := range p.Longhands {
				l := property.ByID(id).Name
				m[l] = append(m[l], p)
			}
		}
	}
	for _, l := range m {
		slices.SortStableFunc(l, func(a, b *property.Property) int { return len(b.Longhands) - len(a.Longhands) })
	}
	return m
}()

// text is "serialize a CSS declaration block".
func (s *style) text() string {
	var b strings.Builder
	done := map[string]bool{}
	add := func(name, value string, important bool) {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(name + ":")
		if value != "" {
			b.WriteString(" " + value)
		}
		if important {
			b.WriteString(" !important")
		}
		b.WriteByte(';')
	}
next:
	for _, v := range s.items {
		if done[v.name] {
			continue
		}
		for _, p := range shorthandsOf[v.name] {
			if slices.ContainsFunc(p.Longhands, func(id property.ID) bool { return done[property.ByID(id).Name] }) {
				continue
			}
			if text, important := s.shorthand(p); text != "" {
				add(p.Name, text, important)
				for _, id := range p.Longhands {
					done[property.ByID(id).Name] = true
				}
				continue next
			}
		}
		done[v.name] = true
		add(v.name, v.String(), v.important)
	}
	return b.String()
}

func (s *style) CssText() string {
	if s.of != nil {
		return ""
	}
	s.list()
	return s.text()
}
func (s *style) SetCssText(v string) error {
	if err := s.writable(); err != nil {
		return err
	}
	s.list()
	s.parse(v)
	s.write()
	return nil
}
func (s *style) Length() uint32 {
	if s.of != nil {
		return uint32(len(longhands))
	}
	return uint32(len(s.list()))
}
func (s *style) Item(i uint32) (string, error) {
	if s.of != nil {
		if int64(i) < int64(len(longhands)) {
			return longhands[i], nil
		}
		return "", nil
	}
	if list := s.list(); int64(i) < int64(len(list)) {
		return list[i].name, nil
	}
	return "", nil
}
func (s *style) CssFloat() string           { v, _ := s.GetPropertyValue("float"); return v }
func (s *style) SetCssFloat(v string) error { return s.SetProperty("float", v, "") }

// styleNames maps the names of the properties of a style object, such as
// backgroundColor, to those of CSS. styleKeys lists them.
var styleNames, styleKeys = func() (map[string]string, []string) {
	m := map[string]string{}
	var keys []string
	add := func(k, name string) {
		if m[k] == "" {
			m[k] = name
			keys = append(keys, k)
		}
	}
	for _, name := range property.Names() {
		var b strings.Builder
		for i := 0; i < len(name); i++ {
			if name[i] == '-' && i+1 < len(name) {
				i++
				b.WriteByte(name[i] &^ 0x20)
			} else {
				b.WriteByte(name[i])
			}
		}
		add(b.String(), name)
		if strings.HasPrefix(name, "-webkit-") {
			add("w"+b.String()[1:], name)
		}
		add(name, name)
	}
	return m, keys
}()

// The properties for each CSS property would be a thousand accessors for each
// page. They are named properties instead.
func init() {
	e := *binding.Classes["CSSStyleDeclaration"].Exotic
	e.FixedNames = true
	e.Names = func(any) []string { return styleKeys }
	e.HasKey = func(_ any, name string) bool { return styleNames[name] != "" }
	e.Named = func(rl *js.Realm, o any, name string) (js.Value, error) {
		v, err := o.(*style).GetPropertyValue(styleNames[name])
		if err != nil {
			return js.Value{}, bind.Throwable(err)
		}
		return rl.NewString(v)
	}
	e.SetNamed = func(rl *js.Realm, o any, name string, v js.Value) error {
		text := ""
		if v.Kind() != js.KindNull {
			var err error
			if text, err = rl.ToString(v); err != nil {
				return err
			}
		}
		return bind.Throwable(o.(*style).SetProperty(styleNames[name], text, ""))
	}
	binding.Classes["CSSStyleProperties"].Exotic = &e
}

// escapeCSS is "serialize an identifier" (CSSOM §2.1). SerializeIdent escapes
// more.
func escapeCSS(s string) string {
	var b strings.Builder
	for i, r := range s {
		digit := r >= '0' && r <= '9'
		switch {
		case r == 0:
			b.WriteRune('\uFFFD')
		case r < 0x20 || r == 0x7f || digit && (i == 0 || i == 1 && s[0] == '-'):
			fmt.Fprintf(&b, "\\%x ", r)
		case r == '-' && len(s) == 1 || r < 0x80 && !digit && r != '-' && r != '_' && (r|0x20 < 'a' || r|0x20 > 'z'):
			b.WriteString("\\" + string(r))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// installCSS defines the CSS object.
func (w *Window) installCSS() error {
	css, err := w.rl.NewObject()
	if err != nil {
		return err
	}
	for name, f := range map[string]js.HostFunc{
		"escape": func(c *js.Call) (js.Value, error) {
			if c.Len() == 0 {
				return js.Value{}, js.TypeErrorf("an argument is missing")
			}
			s, err := c.Realm.ToString(c.Arg(0))
			if err != nil {
				return js.Value{}, err
			}
			return c.Realm.NewString(escapeCSS(s))
		},
		"supports": func(c *js.Call) (js.Value, error) {
			if c.Len() == 0 {
				return js.Value{}, js.TypeErrorf("an argument is missing")
			}
			s, err := c.Realm.ToString(c.Arg(0))
			if err != nil {
				return js.Value{}, err
			}
			if c.Len() > 1 {
				v, err := c.Realm.ToString(c.Arg(1))
				if err != nil {
					return js.Value{}, err
				}
				d := &syntax.Declaration{Name: propertyName(s), Value: syntax.Trim(syntax.ParseValues(v)), Text: v}
				_, ok := sheet.Compile(d, property.Options{})
				return js.Bool(ok), nil
			}
			return js.Bool(sheet.Supports(s) || sheet.Supports("("+s+")")), nil
		},
	} {
		f, err := w.rl.NewFunction(name, 1, f)
		if err != nil {
			return err
		}
		if err := w.rl.Set(css, name, f); err != nil {
			return err
		}
	}
	name, err := w.rl.NewString("CSS")
	if err != nil {
		return err
	}
	if err := w.rl.Define(css, js.SymbolToStringTag, name, js.Configurable); err != nil {
		return err
	}
	return w.rl.Define(w.rl.Global(), "CSS", css, js.Writable|js.Configurable)
}
