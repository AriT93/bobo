package web

import (
	"slices"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/css/sheet"
	"github.com/AriT93/bobo/engine/css/syntax"
	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
	"github.com/AriT93/bobo/engine/web/binding"
	"github.com/AriT93/bobo/engine/webidl/bind"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// This file is the CSS object model. The rules are those of package sheet. The
// objects that scripts see are made when they ask for them, and lie beside the
// rules, so that a sheet of thousands of rules costs nothing more.

type styleSheets struct{ w *Window }

func (s styleSheets) New(o api.CSSStyleSheetInit) (api.CSSStyleSheet, error) {
	d := s.w.doc.n
	x := &styleSheet{w: s.w, constructed: d, base: s.w.base(d).Href(), disabled: o.Disabled}
	if o.BaseURL.Set {
		u, err := s.w.resolve(d, o.BaseURL.Value)
		if err != nil {
			return nil, idl.NewDOMException("NotAllowedError", "the base URL is not valid")
		}
		x.base = u.Href()
	}
	switch m := o.Media.(type) {
	case string:
		x.media = sheet.ParseMediaText(m)
	case *mediaList:
		x.media = slices.Clone(*m.at())
	}
	x.s = sheet.Parse("", x.options())
	return x, nil
}

func (*styleSheet) IDLName() string { return "CSSStyleSheet" }
func (s *styleSheet) TraceJS(t idl.Trace) {
	if s.owner != nil {
		s.owner.TraceTo(t)
	}
	if s.parent != nil {
		t.Keep(s.parent)
	}
}

func text(s string, ok bool) *string {
	if !ok {
		return nil
	}
	return &s
}

func (s *styleSheet) Type() string  { return "text/css" }
func (s *styleSheet) Href() *string { return text(s.href, s.href != "") }
func (s *styleSheet) OwnerNode() api.Element {
	if s.owner == nil {
		return nil
	}
	return as[api.Element](s.owner)
}
func (s *styleSheet) ParentStyleSheet() api.CSSStyleSheet {
	if s.parent == nil {
		return nil
	}
	return s.parent
}
func (s *styleSheet) Title() *string { return text(s.title, s.title != "") }
func (s *styleSheet) Media() api.MediaList {
	if s.mediaObj == nil {
		s.mediaObj = &mediaList{of: s, at: func() *sheet.MediaList { return &s.media }, changed: s.changed}
	}
	return s.mediaObj
}
func (s *styleSheet) Disabled() bool { return s.disabled }
func (s *styleSheet) SetDisabled(v bool) error {
	if s.disabled != v {
		s.disabled = v
		s.changed()
	}
	return nil
}
func (s *styleSheet) OwnerRule() api.CSSRule {
	if s.parent == nil {
		return nil
	}
	l := s.parent.list()
	for i, r := range *l.rules() {
		if r == sheet.Rule(s.importing) {
			return l.at(i).self
		}
	}
	return nil
}

// changed is for everything that the layout has to read again.
func (s *styleSheet) changed() {
	for s.parent != nil {
		s = s.parent
	}
	if s.owner != nil || s.adopted > 0 {
		s.w.sheetsChanged()
	}
}

// own makes the rules those of this sheet only, before they change.
func (s *styleSheet) own() {
	if !s.shared {
		return
	}
	s.shared = false
	s.s = sheet.Parse(s.text, s.options())
	s.w.sheets.stale = true
	if s.rules != nil {
		s.rules.rebind()
	}
}

func (s *styleSheet) list() *ruleList {
	if s.rules == nil {
		s.rules = &ruleList{s: s}
	}
	return s.rules
}

func (s *styleSheet) readable() error {
	if s.opaque {
		return idl.NewDOMException("SecurityError", "the style sheet is of another origin")
	}
	return nil
}

func (s *styleSheet) CssRules() (api.CSSRuleList, error) {
	if err := s.readable(); err != nil {
		return nil, err
	}
	return s.list(), nil
}
func (s *styleSheet) Rules() (api.CSSRuleList, error) { return s.CssRules() }

func (s *styleSheet) InsertRule(text string, i uint32) (uint32, error) {
	if err := s.readable(); err != nil {
		return 0, err
	}
	return i, s.list().insert(text, i)
}
func (s *styleSheet) DeleteRule(i uint32) error {
	if err := s.readable(); err != nil {
		return err
	}
	return s.list().delete(i)
}
func (s *styleSheet) AddRule(selector, block string, i idl.Optional[uint32]) (int32, error) {
	at := s.list().Length()
	if i.Set {
		at = i.Value
	}
	_, err := s.InsertRule(selector+" { "+block+" }", at)
	return -1, err
}
func (s *styleSheet) RemoveRule(i uint32) error { return s.DeleteRule(i) }

func (s *styleSheet) ReplaceSync(text string) error {
	if s.constructed == nil {
		return idl.NewDOMException("NotAllowedError", "the style sheet was not made by a script")
	}
	if s.rules != nil {
		s.rules.drop()
		s.rules.made = nil
	}
	s.text, s.shared = "", false
	s.s = sheet.Parse(text, s.options())
	// Imports are not allowed here.
	s.s.Imports = nil
	s.s.Rules = slices.DeleteFunc(s.s.Rules, func(r sheet.Rule) bool { _, ok := r.(*sheet.Import); return ok })
	s.changed()
	return nil
}
func (s *styleSheet) Replace(text string) (*idl.Promise[api.CSSStyleSheet], error) {
	p := &idl.Promise[api.CSSStyleSheet]{}
	if err := s.ReplaceSync(text); err != nil {
		p.Reject(err)
	} else {
		p.Resolve(s)
	}
	return p, nil
}

// mediaList is a MediaList.
type mediaList struct {
	of      idl.Object
	at      func() *sheet.MediaList
	changed func()
}

func (*mediaList) IDLName() string         { return "MediaList" }
func (m *mediaList) TraceJS(t idl.Trace)   { t.Keep(m.of) }
func (m *mediaList) MediaText() string     { return m.at().String() }
func (m *mediaList) String() string        { return m.MediaText() }
func (m *mediaList) Length() uint32        { return uint32(len(*m.at())) }
func (m *mediaList) set(l sheet.MediaList) { *m.at() = l; m.changed() }
func (m *mediaList) SetMediaText(v string) error {
	m.set(sheet.ParseMediaText(v))
	return nil
}
func (m *mediaList) Item(i uint32) (*string, error) {
	if l := *m.at(); int64(i) < int64(len(l)) {
		return text(l[i:i+1].String(), true), nil
	}
	return nil, nil
}
func (m *mediaList) find(v string) (sheet.MediaList, int) {
	q := sheet.ParseMediaText(v)
	if len(q) != 1 {
		return nil, -1
	}
	return q, slices.IndexFunc(*m.at(), func(x sheet.Query) bool { return sheet.MediaList{x}.String() == q.String() })
}
func (m *mediaList) AppendMedium(v string) error {
	if q, i := m.find(v); q != nil && i < 0 {
		m.set(append(slices.Clone(*m.at()), q[0]))
	}
	return nil
}
func (m *mediaList) DeleteMedium(v string) error {
	q, i := m.find(v)
	if i < 0 {
		return idl.NewDOMException("NotFoundError", "the list has no such medium")
	}
	m.set(slices.DeleteFunc(slices.Clone(*m.at()), func(x sheet.Query) bool { return sheet.MediaList{x}.String() == q.String() }))
	return nil
}

// sheetList is a StyleSheetList: the sheets of the elements of one tree.
type sheetList struct {
	w    *Window
	root *dom.Node
}

func (*sheetList) IDLName() string                    { return "StyleSheetList" }
func (l *sheetList) TraceJS(t idl.Trace)              { l.root.TraceTo(t) }
func (d *document) StyleSheets() api.StyleSheetList   { return &sheetList{d.w, d.n} }
func (s *shadowRoot) StyleSheets() api.StyleSheetList { return &sheetList{s.w, s.n} }
func (l *sheetList) all() []*styleSheet {
	l.w.flushSheets()
	l.w.styleSheets()
	return l.w.sheets.trees[l.root]
}
func (l *sheetList) Length() uint32 { return uint32(len(l.all())) }
func (l *sheetList) Item(i uint32) (api.CSSStyleSheet, error) {
	if s := l.all(); int64(i) < int64(len(s)) {
		return s[i], nil
	}
	return nil, nil
}

// Sheet is the sheet of a style or link element.
func (n *node) Sheet() api.CSSStyleSheet {
	if s := n.flush(); s != nil {
		return s
	}
	return nil
}

// ruleList is a CSSRuleList: the rules of a sheet or inside a rule.
type ruleList struct {
	s    *styleSheet
	in   *cssRule   // or nil
	made []*cssRule // by index, nil for those that nobody asked for
}

func (*ruleList) IDLName() string { return "CSSRuleList" }
func (l *ruleList) TraceJS(t idl.Trace) {
	if l.in != nil {
		t.Keep(l.in.self)
	} else {
		t.Keep(l.s)
	}
}

func inside(r sheet.Rule) *[]sheet.Rule {
	switch r := r.(type) {
	case *sheet.Style:
		return &r.Nested
	case *sheet.Group:
		return &r.Rules
	case *sheet.Layer:
		return &r.Rules
	case *sheet.Scope:
		return &r.Rules
	case *sheet.Container:
		return &r.Rules
	case *sheet.Keyframes:
		return &r.Frames
	}
	return &[]sheet.Rule{}
}

func (l *ruleList) rules() *[]sheet.Rule {
	if l.in != nil {
		return inside(l.in.r)
	}
	return &l.s.s.Rules
}

// at makes the object of a rule.
func (l *ruleList) at(i int) *cssRule {
	rules := *l.rules()
	if len(l.made) < len(rules) {
		l.made = append(l.made, make([]*cssRule, len(rules)-len(l.made))...)
	}
	if l.made[i] == nil {
		c := &cssRule{s: l.s, in: l.in, r: rules[i]}
		c.self = c
		if _, ok := c.r.(*sheet.Keyframes); ok {
			k := &keyframesRule{}
			k.cssRule = *c
			c = &k.cssRule
			c.self = k
		}
		l.made[i] = c
	}
	return l.made[i]
}

// rebind follows a sheet that was compiled again.
func (l *ruleList) rebind() {
	rules := *l.rules()
	for i, c := range l.made {
		if c != nil {
			c.r = rules[i]
			if c.kids != nil {
				c.kids.rebind()
			}
		}
	}
}

// drop takes the objects out of the sheet.
func (l *ruleList) drop() {
	for _, c := range l.made {
		if c != nil {
			c.in, c.s = nil, nil
		}
	}
}

func (l *ruleList) Length() uint32 { return uint32(len(*l.rules())) }
func (l *ruleList) Item(i uint32) (api.CSSRule, error) {
	if int64(i) < int64(len(*l.rules())) {
		return l.at(int(i)).self, nil
	}
	return nil, nil
}

func (l *ruleList) around() []sheet.Rule {
	var out []sheet.Rule
	for c := l.in; c != nil; c = c.in {
		out = append(out, c.r)
	}
	slices.Reverse(out)
	return out
}

// sheet is the sheet of the list, or nil when its rule was removed.
func (l *ruleList) sheet() *styleSheet {
	if l.in != nil {
		return l.in.sheet()
	}
	return l.s
}

// insert is "insert a CSS rule".
func (l *ruleList) insert(src string, at uint32) error {
	if int64(at) > int64(len(*l.rules())) {
		return idl.NewDOMException("IndexSizeError", "there are only %d rules", len(*l.rules()))
	}
	s := l.sheet()
	base := &sheet.Sheet{}
	if s != nil {
		s.own()
		base = s.s
	}
	around := l.around()
	if len(around) >= sheet.MaxNesting {
		return idl.NewDOMException("HierarchyRequestError", "too many rules inside each other")
	}
	r, err := base.ParseRule(js.USVString(src), around)
	if err != nil {
		return idl.NewDOMException("SyntaxError", "the rule is not valid")
	}
	rules, i := l.rules(), int(at)
	if l.in == nil {
		if err := s.place(r, i); err != nil {
			return err
		}
	}
	last := i == len(*rules)
	*rules = slices.Insert(*rules, i, r)
	if i < len(l.made) {
		l.made = slices.Insert(l.made, i, nil)
	}
	if s == nil {
		return nil
	}
	if im, ok := r.(*sheet.Import); ok {
		s.s.Imports = append(s.s.Imports, im)
		if s.owner != nil && s.owner.Wrapper != nil {
			o := s.w.obj(s.owner).(based).base()
			(&sheetLoad{w: s.w, n: o, sheets: s.w.sheets, until: sheetLimit(), quiet: true}).fetchImport(s, im, []string{s.base})
		}
	}
	w := s.w
	if last && l.in == nil && s.parent == nil && !s.disabled && (s.owner != nil || s.adopted > 0) && !w.sheets.stale && w.layout.of == w.doc.n {
		w.layout.RuleAdded(s.s, r)
		return nil
	}
	s.changed()
	return nil
}

// place checks where a rule may be, and notes namespaces.
func (s *styleSheet) place(r sheet.Rule, i int) error {
	order := idl.NewDOMException("HierarchyRequestError", "the rule cannot be there")
	// stage is that of the start of a sheet to which a rule belongs.
	stage := func(r sheet.Rule) int {
		switch r := r.(type) {
		case *sheet.Import:
			return 0
		case *sheet.Namespace:
			return 1
		case *sheet.Layer:
			if !r.Block {
				return -1 // anywhere
			}
		}
		return 2
	}
	k := stage(r)
	if k == 0 && s.constructed != nil {
		return idl.NewDOMException("SyntaxError", "imports are not allowed in a constructed style sheet")
	}
	if k == 0 || k == 1 {
		for _, x := range s.s.Rules[:i] {
			if stage(x) > k {
				return order
			}
		}
	}
	for j := i; k > 0 && j < len(s.s.Rules) && j < i+sheet.MaxImports; j++ {
		if x := stage(s.s.Rules[j]); x >= 0 && x < k {
			return order
		}
	}
	if n, ok := r.(*sheet.Namespace); ok {
		if slices.ContainsFunc(s.s.Rules, func(r sheet.Rule) bool { return stage(r) == 2 }) {
			return idl.NewDOMException("InvalidStateError", "a namespace must come before all other rules")
		}
		s.s.AddNamespace(n)
	}
	return nil
}

func (l *ruleList) delete(at uint32) error {
	if int64(at) >= int64(len(*l.rules())) {
		return idl.NewDOMException("IndexSizeError", "there are only %d rules", len(*l.rules()))
	}
	s, i := l.sheet(), int(at)
	if s != nil {
		s.own()
	}
	rules := l.rules()
	if _, ok := (*rules)[i].(*sheet.Namespace); ok && slices.ContainsFunc(*rules, func(r sheet.Rule) bool {
		_, im := r.(*sheet.Import)
		_, ns := r.(*sheet.Namespace)
		return !im && !ns
	}) {
		return idl.NewDOMException("InvalidStateError", "a namespace is in use")
	}
	*rules = slices.Delete(*rules, i, i+1)
	if i < len(l.made) {
		if c := l.made[i]; c != nil {
			c.in, c.s = nil, nil
		}
		l.made = slices.Delete(l.made, i, i+1)
	}
	if s != nil {
		s.changed()
	}
	return nil
}

// cssRule is a CSSRule of any type but CSSKeyframesRule.
type cssRule struct {
	self  api.CSSRule
	s     *styleSheet // nil when it was removed
	in    *cssRule
	r     sheet.Rule
	kids  *ruleList
	css   *style
	media *mediaList
}

// keyframesRule is a CSSKeyframesRule.
type keyframesRule struct{ cssRule }

func (c *cssRule) IDLName() string { name, _ := c.kind(); return name }
func (c *cssRule) TraceJS(t idl.Trace) {
	if c.in != nil {
		t.Keep(c.in.self)
	}
	if c.s != nil {
		t.Keep(c.s)
	}
}

func (c *cssRule) kind() (string, uint16) {
	switch r := c.r.(type) {
	case *sheet.Style:
		if r.Bare {
			return "CSSNestedDeclarations", 0
		}
		return "CSSStyleRule", 1
	case *sheet.Group:
		if r.Supports != "" {
			return "CSSSupportsRule", 12
		}
		return "CSSMediaRule", 4
	case *sheet.Layer:
		if r.Block {
			return "CSSLayerBlockRule", 0
		}
		return "CSSLayerStatementRule", 0
	case *sheet.Scope:
		return "CSSScopeRule", 0
	case *sheet.Container:
		return "CSSContainerRule", 0
	case *sheet.Import:
		return "CSSImportRule", 3
	case *sheet.Namespace:
		return "CSSNamespaceRule", 10
	case *sheet.Keyframes:
		return "CSSKeyframesRule", 7
	case *sheet.Keyframe:
		return "CSSKeyframeRule", 8
	case *sheet.RegisteredProperty:
		return "CSSPropertyRule", 0
	case *sheet.Descriptors:
		switch r.At {
		case "font-face":
			return "CSSFontFaceRule", 5
		case "page":
			return "CSSPageRule", 6
		}
		return "CSSCounterStyleRule", 11
	}
	return "CSSRule", 0
}

func (c *cssRule) sheet() *styleSheet {
	for c.in != nil {
		c = c.in
	}
	return c.s
}

// edit is called before the rule changes, and the result after it.
func (c *cssRule) edit() func() {
	s := c.sheet()
	if s == nil {
		return func() {}
	}
	s.own()
	return s.changed
}

func (c *cssRule) around() []sheet.Rule { return (&ruleList{in: c.in}).around() }

func (c *cssRule) Type() uint16            { _, k := c.kind(); return k }
func (c *cssRule) CssText() string         { return ruleText(c.r, 0) }
func (c *cssRule) SetCssText(string) error { return nil }
func (c *cssRule) ParentRule() api.CSSRule {
	if c.in == nil {
		return nil
	}
	return c.in.self
}
func (c *cssRule) ParentStyleSheet() api.CSSStyleSheet {
	if s := c.sheet(); s != nil {
		return s
	}
	return nil
}
func (c *cssRule) rules() *ruleList {
	if c.kids == nil {
		c.kids = &ruleList{s: c.s, in: c}
	}
	return c.kids
}
func (c *cssRule) CssRules() api.CSSRuleList { return c.rules() }
func (c *cssRule) InsertRule(text string, i uint32) (uint32, error) {
	return i, c.rules().insert(text, i)
}
func (c *cssRule) DeleteRule(i uint32) error { return c.rules().delete(i) }

func (c *cssRule) SelectorText() string {
	switch r := c.r.(type) {
	case *sheet.Style:
		return r.Selectors.String()
	case *sheet.Descriptors:
		return r.Prelude
	}
	return ""
}
func (c *cssRule) SetSelectorText(v string) error {
	done, s := c.edit(), c.sheet()
	base := &sheet.Sheet{}
	if s != nil {
		base = s.s
	}
	if base.SetSelectors(c.r.(*sheet.Style), js.USVString(v), c.around()) == nil {
		done()
	}
	return nil
}
func (c *cssRule) Style() api.CSSStyleProperties {
	if c.css == nil {
		c.css = &style{w: c.window(), rule: c}
	}
	return c.css
}
func (c *cssRule) window() *Window {
	if s := c.sheet(); s != nil {
		return s.w
	}
	return nil
}

// decls are the declarations of a rule with a style. Descriptors are read only.
func (c *cssRule) decls() *[]sheet.Declaration {
	switch r := c.r.(type) {
	case *sheet.Style:
		return &r.Decls
	case *sheet.Keyframe:
		return &r.Decls
	}
	return nil
}

func (c *cssRule) ConditionText() string {
	switch r := c.r.(type) {
	case *sheet.Group:
		if r.Supports != "" {
			return r.Supports
		}
		return r.Media.String()
	case *sheet.Container:
		return r.Condition
	}
	return ""
}
func (c *cssRule) Matches() bool {
	w := c.window()
	if w == nil {
		return false
	}
	env := w.view().Environment()
	return c.r.(*sheet.Group).Matches(&env)
}
func (c *cssRule) Media() api.MediaList {
	if im, ok := c.r.(*sheet.Import); ok && im.Sheet != nil {
		if s := c.imported(); s != nil {
			return s.Media()
		}
	}
	if c.media == nil {
		c.media = &mediaList{of: c.self, at: func() *sheet.MediaList {
			if im, ok := c.r.(*sheet.Import); ok {
				return &im.Media
			}
			return &c.r.(*sheet.Group).Media
		}, changed: func() {
			if s := c.sheet(); s != nil {
				s.changed()
			}
		}}
	}
	return c.media
}
func (c *cssRule) ContainerName() string { return c.r.(*sheet.Container).Name }
func (c *cssRule) ContainerQuery() string {
	return syntax.Serialize(c.r.(*sheet.Container).Query)
}
func (c *cssRule) Name() string {
	switch r := c.r.(type) {
	case *sheet.Layer:
		return strings.Join(r.Names[0], ".")
	case *sheet.Descriptors:
		return r.Prelude
	case *sheet.RegisteredProperty:
		return r.Name
	case *sheet.Keyframes:
		return r.Name
	}
	return ""
}
func (c *cssRule) NameList() []string {
	var out []string
	for _, n := range c.r.(*sheet.Layer).Names {
		out = append(out, strings.Join(n, "."))
	}
	return out
}
func (c *cssRule) Start() *string {
	r := c.r.(*sheet.Scope)
	return text(r.StartText, r.Start != nil)
}
func (c *cssRule) End() *string {
	r := c.r.(*sheet.Scope)
	return text(r.EndText, r.End != nil)
}
func (c *cssRule) Href() string { return c.r.(*sheet.Import).URL }
func (c *cssRule) imported() *styleSheet {
	if s := c.sheet(); s != nil {
		return s.imports[c.r.(*sheet.Import)]
	}
	return nil
}
func (c *cssRule) StyleSheet() api.CSSStyleSheet {
	if s := c.imported(); s != nil {
		return s
	}
	return nil
}
func (c *cssRule) LayerName() *string {
	l := c.r.(*sheet.Import).Layer
	return text(strings.Join(l, "."), l != nil)
}
func (c *cssRule) SupportsText() *string {
	v := c.r.(*sheet.Import).Condition
	return text(v, v != "")
}
func (c *cssRule) NamespaceURI() string { return c.r.(*sheet.Namespace).URI }
func (c *cssRule) Prefix() string       { return c.r.(*sheet.Namespace).Prefix }
func (c *cssRule) Syntax() string       { return c.r.(*sheet.RegisteredProperty).SyntaxText }
func (c *cssRule) Inherits() bool       { return c.r.(*sheet.RegisteredProperty).Inherits }
func (c *cssRule) InitialValue() *string {
	r := c.r.(*sheet.RegisteredProperty)
	return text(r.Text, r.Initial != nil)
}
func (c *cssRule) KeyText() string { return keyText(c.r.(*sheet.Keyframe).Offsets) }
func (c *cssRule) SetKeyText(v string) error {
	k := sheet.KeyText(syntax.ParseValues(js.USVString(v)))
	if k == nil {
		return idl.NewDOMException("SyntaxError", "%q is not a keyframe selector", v)
	}
	done := c.edit()
	c.r.(*sheet.Keyframe).Offsets = k
	done()
	return nil
}

func keyText(l []float64) string {
	var out []string
	for _, x := range l {
		out = append(out, syntax.FormatNumber(x*100)+"%")
	}
	return strings.Join(out, ", ")
}

func (c *keyframesRule) SetName(v string) error {
	done := c.edit()
	c.r.(*sheet.Keyframes).Name = v
	done()
	return nil
}
func (c *keyframesRule) Length() uint32 { return c.rules().Length() }
func (c *keyframesRule) AppendRule(v string) error {
	// A wrong rule is ignored here.
	_ = c.rules().insert(v, c.Length())
	return nil
}
func (c *keyframesRule) find(v string) int {
	want := keyText(sheet.KeyText(syntax.ParseValues(js.USVString(v))))
	frames := c.r.(*sheet.Keyframes).Frames
	for i := len(frames) - 1; i >= 0 && want != ""; i-- {
		if keyText(frames[i].(*sheet.Keyframe).Offsets) == want {
			return i
		}
	}
	return -1
}
func (c *keyframesRule) DeleteRule(v string) error {
	if i := c.find(v); i >= 0 {
		return c.rules().delete(uint32(i))
	}
	return nil
}
func (c *keyframesRule) FindRule(v string) (api.CSSKeyframeRule, error) {
	if i := c.find(v); i >= 0 {
		return c.rules().at(i), nil
	}
	return nil, nil
}
func (c *keyframesRule) Index(i uint32) (api.CSSKeyframeRule, error) {
	if i < c.Length() {
		return c.rules().at(int(i)), nil
	}
	return nil, nil
}

// blockText is "serialize a CSS declaration block".
func blockText(l []sheet.Declaration) string {
	s := &style{parsed: true}
	for _, d := range l {
		s.put(d, true)
	}
	return s.text()
}

func descriptorText(l []*syntax.Declaration) string {
	var out []string
	for _, d := range l {
		out = append(out, d.Name+": "+d.Text+";")
	}
	return strings.Join(out, " ")
}

// ruleText is "serialize a CSS rule".
func ruleText(r sheet.Rule, depth int) string {
	if depth > sheet.MaxNesting {
		return ""
	}
	// group writes the rules inside, each on a line of its own.
	group := func(head, decls string) string {
		var b strings.Builder
		b.WriteString(head + " {")
		if decls != "" {
			b.WriteString("\n  " + decls)
		}
		for _, x := range *inside(r) {
			if t := ruleText(x, depth+1); t != "" {
				b.WriteString("\n  " + strings.ReplaceAll(t, "\n", "\n  "))
			}
		}
		b.WriteString("\n}")
		return b.String()
	}
	line := func(head, decls string) string {
		if decls == "" {
			return head + " { }"
		}
		return head + " { " + decls + " }"
	}
	switch r := r.(type) {
	case *sheet.Style:
		switch text := blockText(r.Decls); {
		case r.Bare:
			return text
		case len(r.Nested) > 0:
			return group(r.Selectors.String(), text)
		default:
			return line(r.Selectors.String(), text)
		}
	case *sheet.Group:
		if r.Supports != "" {
			return group("@supports "+r.Supports, "")
		}
		return group(strings.TrimSpace("@media "+r.Media.String()), "")
	case *sheet.Layer:
		var names []string
		for _, n := range r.Names {
			names = append(names, strings.Join(n, "."))
		}
		if head := strings.TrimSpace("@layer " + strings.Join(names, ", ")); r.Block {
			return group(head, "")
		} else {
			return head + ";"
		}
	case *sheet.Scope:
		head := "@scope"
		if r.Start != nil {
			head += " (" + r.StartText + ")"
		}
		if r.End != nil {
			head += " to (" + r.EndText + ")"
		}
		return group(head, "")
	case *sheet.Container:
		return group("@container "+r.Condition, "")
	case *sheet.Import:
		head := "@import " + syntax.SerializeURL(r.URL)
		if r.Layer != nil {
			head += " layer"
			if len(r.Layer) > 0 {
				head += "(" + strings.Join(r.Layer, ".") + ")"
			}
		}
		if r.Condition != "" {
			head += " supports(" + r.Condition + ")"
		}
		if len(r.Media) > 0 {
			head += " " + r.Media.String()
		}
		return head + ";"
	case *sheet.Namespace:
		if r.Prefix != "" {
			return "@namespace " + syntax.SerializeIdent(r.Prefix) + " " + syntax.SerializeURL(r.URI) + ";"
		}
		return "@namespace " + syntax.SerializeURL(r.URI) + ";"
	case *sheet.Keyframes:
		return group("@keyframes "+syntax.SerializeIdent(r.Name), "")
	case *sheet.Keyframe:
		return line(keyText(r.Offsets), blockText(r.Decls))
	case *sheet.Descriptors:
		return line(strings.TrimSpace("@"+r.At+" "+r.Prelude), descriptorText(r.List))
	case *sheet.RegisteredProperty:
		text := "syntax: " + syntax.SerializeString(r.SyntaxText) + "; inherits: " + strconv.FormatBool(r.Inherits) + ";"
		if r.Initial != nil {
			text += " initial-value: " + r.Text + ";"
		}
		return line("@property "+r.Name, text)
	}
	return ""
}

// observable makes the array of adoptedStyleSheets: a proxy that checks what
// comes in and tells of each change (Web IDL §3.10).
const observable = `(function (array, check, changed) {
  const index = k => typeof k === "string" && String(k >>> 0) === k && k >>> 0 !== 4294967295;
  const set = (t, k, v) => {
    if (k === "length") {
      if (!(v <= t.length)) return false;
      t.length = v;
    } else if (index(k)) {
      if (k > t.length) return false;
      check(v);
      t[k] = v;
    } else return Reflect.set(t, k, v);
    changed(t);
    return true;
  };
  return new Proxy(array, {
    set,
    defineProperty: (t, k, d) => k === "length" || index(k) ? "value" in d && set(t, k, d.value) : Reflect.defineProperty(t, k, d),
    deleteProperty: (t, k) => {
      if (!index(k)) return Reflect.deleteProperty(t, k);
      if (k >= t.length) return true;
      if (k != t.length - 1) return false;
      t.length--;
      changed(t);
      return true;
    },
  });
})`

// adopts is implemented by a document and a shadow root.
func (w *Window) adopts(v js.Value) (any, *node, error) {
	o, _ := w.rt.Unwrap(v)
	switch x := o.(type) {
	case *document:
		return o, &x.node, nil
	case *shadowRoot:
		return o, &x.node, nil
	}
	return nil, nil, js.TypeErrorf("this is not a document or a shadow root")
}

func (w *Window) adoptable(n *node, v js.Value) (*styleSheet, error) {
	o, _ := w.rt.Unwrap(v)
	s, ok := o.(*styleSheet)
	switch {
	case !ok:
		return nil, js.TypeErrorf("the value is not a CSSStyleSheet")
	case s.constructed != n.n.Document():
		return nil, bind.Throwable(idl.NewDOMException("NotAllowedError", "only a style sheet that was constructed for this document can be adopted"))
	}
	return s, nil
}

// adopt sets the sheets that a tree uses besides those of its elements.
func (w *Window) adopt(n *node, l []*styleSheet) {
	for _, s := range n.adopted {
		s.adopted--
	}
	for _, s := range l {
		s.adopted++
	}
	n.adopted = l
	w.sheets.adopting = w.sheets.adopting || len(l) > 0
	w.sheetsChanged()
}

// adoptedArray is the value of adoptedStyleSheets of o.
func (w *Window) adoptedArray(o any, n *node) (js.Value, error) {
	const key = "web.adopted"
	if v, _ := w.rt.Cached(o, key); v.Kind() == js.KindObject {
		return v, nil
	}
	rl := w.rl
	var items []js.Value
	for _, s := range n.adopted {
		v, err := binding.Classes.Wrap(rl, s)
		if err != nil {
			return js.Value{}, err
		}
		items = append(items, v)
	}
	array, err := rl.NewArray(items...)
	if err != nil {
		return js.Value{}, err
	}
	check, err := rl.NewFunction("", 1, func(c *js.Call) (js.Value, error) {
		_, err := w.adoptable(n, c.Arg(0))
		return js.Undefined, err
	})
	if err != nil {
		return js.Value{}, err
	}
	changed, err := rl.NewFunction("", 1, func(c *js.Call) (js.Value, error) {
		l, err := w.sheetsOf(n, c.Arg(0))
		if err == nil {
			w.adopt(n, l)
		}
		return js.Undefined, err
	})
	if err != nil {
		return js.Value{}, err
	}
	f, err := rl.Eval("adoptedStyleSheets", observable)
	if err != nil {
		return js.Value{}, err
	}
	v, err := rl.Call(f, js.Undefined, array, check, changed)
	if err == nil {
		w.rt.SetCached(o, key, v, nil)
	}
	return v, err
}

// sheetsOf reads an array of sheets.
func (w *Window) sheetsOf(n *node, array js.Value) ([]*styleSheet, error) {
	v, err := w.rl.Get(array, "length")
	if err != nil {
		return nil, err
	}
	size, _ := v.Float()
	var out []*styleSheet
	for i := range int(min(size, 1<<20)) {
		if v, err = w.rl.Get(array, i); err != nil {
			return nil, err
		}
		s, err := w.adoptable(n, v)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, nil
}

// installAdopted defines adoptedStyleSheets.
func (w *Window) installAdopted() error {
	rl := w.rl
	get, err := rl.NewFunction("get adoptedStyleSheets", 0, func(c *js.Call) (js.Value, error) {
		o, n, err := w.adopts(c.This())
		if err != nil {
			return js.Undefined, err
		}
		return w.adoptedArray(o, n)
	})
	if err != nil {
		return err
	}
	set, err := rl.NewFunction("set adoptedStyleSheets", 1, func(c *js.Call) (js.Value, error) {
		o, n, err := w.adopts(c.This())
		if err != nil {
			return js.Undefined, err
		}
		from, err := rl.Get(rl.Global(), "Array")
		if err != nil {
			return js.Undefined, err
		}
		f, err := rl.Get(from, "from")
		if err != nil {
			return js.Undefined, err
		}
		list, err := rl.Call(f, from, c.Arg(0))
		if err != nil {
			return js.Undefined, err
		}
		l, err := w.sheetsOf(n, list)
		if err != nil {
			return js.Undefined, err
		}
		// The array stays the same object.
		a, err := w.adoptedArray(o, n)
		if err != nil {
			return js.Undefined, err
		}
		if err := rl.Set(a, "length", js.Int(0)); err != nil {
			return js.Undefined, err
		}
		for i := range l {
			v, err := rl.Get(list, i)
			if err == nil {
				err = rl.Set(a, i, v)
			}
			if err != nil {
				return js.Undefined, err
			}
		}
		return js.Undefined, nil
	})
	if err != nil {
		return err
	}
	for _, name := range []string{"Document", "ShadowRoot"} {
		p, err := rl.Proto(binding.Classes[name])
		if err != nil {
			return err
		}
		if err := rl.DefineAccessor(p, "adoptedStyleSheets", get, set, js.Enumerable|js.Configurable); err != nil {
			return err
		}
	}
	return nil
}
