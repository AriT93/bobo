// Package sheet turns parsed style sheets into rules that the cascade can
// use: style rules with their declarations, and the at-rules that hold,
// condition or describe them.
package sheet

import (
	"math"
	"strings"

	"github.com/AriT93/bobo/engine/css/property"
	"github.com/AriT93/bobo/engine/css/selector"
	"github.com/AriT93/bobo/engine/css/syntax"
)

// Declaration is one declaration that the engine understands. Exactly one of
// Set, Pending and Custom is used.
type Declaration struct {
	// Property is nil for custom properties.
	Property *property.Property
	// Set holds the longhand values of a declaration without references.
	Set []property.Declared
	// Pending holds a value with var() or env(), parsed at computed time.
	Pending []syntax.Value
	// Custom is the name of a custom property. Value and Text are its tokens
	// and source.
	Custom    string
	Value     []syntax.Value
	Text      string
	Important bool
}

// Rule is a pointer to one of the types below.
type Rule interface{ isRule() }

// Style is a style rule.
type Style struct {
	// Selectors is as written, for serialization. Match uses & resolved.
	Selectors selector.List
	Match     selector.List
	Decls     []Declaration
	// Nested holds the rules inside, including the declarations that follow
	// a nested rule, as rules of their own.
	Nested []Rule
	// Bare is set for such declarations. Their selectors are those around them.
	Bare bool
}

// Group holds rules under @media or @supports.
type Group struct {
	// Supports is the text of an @supports condition, and empty for @media.
	Supports  string
	Supported bool // its result
	Media     MediaList
	Rules     []Rule
}

// Matches tells whether the condition of the group holds.
func (g *Group) Matches(env *Environment) bool {
	if g.Supports != "" {
		return g.Supported
	}
	return g.Media.Matches(env)
}

// Layer is an @layer block, or a statement when Rules is nil and Block false.
type Layer struct {
	// Names lists the declared layers, each a path. A block has one, which is
	// empty for an anonymous layer.
	Names [][]string
	Block bool
	Rules []Rule
}

// Scope is an @scope rule.
type Scope struct {
	// StartText and EndText are for serialization.
	StartText, EndText string
	// Start is nil when the root is the parent of the style element.
	Start, End selector.List
	Rules      []Rule
}

// Container is an @container rule. The caller evaluates the condition.
type Container struct {
	// Condition is the source text of the prelude.
	Condition string
	Name      string
	Query     []syntax.Value
	Rules     []Rule
}

// Import is an @import rule. The caller loads URL and sets Sheet.
type Import struct {
	URL   string
	Layer []string // nil when not layered, empty when anonymous
	// Supported is false when a supports() condition failed. Such a sheet is
	// not loaded.
	Supported bool
	// Condition is the text of supports().
	Condition string
	Media     MediaList
	Sheet     *Sheet
	Base      string // the address of Sheet, for its URLs
}

func (*Style) isRule()     {}
func (*Group) isRule()     {}
func (*Layer) isRule()     {}
func (*Scope) isRule()     {}
func (*Container) isRule() {}
func (*Import) isRule()    {}

// The rules below style no element. They apply whatever layers and containers
// surround them.

// Namespace is an @namespace rule. The prefix is empty for the default.
type Namespace struct{ Prefix, URI string }

// Descriptors is a rule with descriptors: @font-face, @page or @counter-style.
type Descriptors struct {
	At, Prelude string
	List        []*syntax.Declaration
}

// Get returns the source text of a descriptor. The last one counts.
func (d *Descriptors) Get(name string) string {
	for i := len(d.List) - 1; i >= 0; i-- {
		if d.List[i].Name == name {
			return d.List[i].Text
		}
	}
	return ""
}

// Keyframe is one step of an animation.
type Keyframe struct {
	Offsets []float64 // 0 to 1
	Decls   []Declaration
}

// Keyframes is an @keyframes rule.
type Keyframes struct {
	Name   string
	Frames []Rule // of the type *Keyframe
}

func (*Namespace) isRule()          {}
func (*Descriptors) isRule()        {}
func (*Keyframe) isRule()           {}
func (*Keyframes) isRule()          {}
func (*RegisteredProperty) isRule() {}

// RegisteredProperty is an @property rule.
type RegisteredProperty struct {
	Name       string
	Syntax     *property.Syntax
	SyntaxText string
	Inherits   bool
	// Initial is nil when there is no initial value.
	Initial []syntax.Value
	Text    string
}

// Sheet is a compiled style sheet. Whoever shares it must not change it.
type Sheet struct {
	Rules      []Rule
	Imports    []*Import
	Namespaces *selector.Namespaces
	// Quirks records how the sheet was parsed.
	Quirks bool
}

// Options changes how a sheet is compiled.
type Options struct {
	Quirks bool
}

type compiler struct{ sheet *Sheet }

// Parse compiles a style sheet. It never fails: what it cannot use is
// dropped, as browsers do.
func Parse(src string, o Options) *Sheet {
	c := &compiler{sheet: &Sheet{Quirks: o.Quirks}}
	rules := syntax.ParseStylesheet(src)
	items := make([]syntax.Item, len(rules))
	for i, r := range rules {
		items[i] = syntax.Item{Rule: r}
	}
	c.sheet.Rules = c.top(items)
	return c.sheet
}

// top handles the rules that are only valid at the start of a sheet.
func (c *compiler) top(items []syntax.Item) []Rule {
	var out []Rule
	stage := 0 // 0 imports allowed, 1 namespaces allowed, 2 body
	i := 0
	for ; i < len(items); i++ {
		r := items[i].Rule
		if r.At == "layer" && !r.HasBlock && stage == 0 {
			// Layer statements may come before imports.
			if l := c.layer(r, nil); l != nil {
				out = append(out, l)
				if len(c.sheet.Imports) > 0 {
					stage = 1
				}
			}
			continue
		}
		if r.At == "import" && stage == 0 && !r.HasBlock {
			if im := c.importRule(r); im != nil {
				c.sheet.Imports = append(c.sheet.Imports, im)
				out = append(out, im)
			}
			continue
		}
		if r.At == "namespace" && !r.HasBlock {
			if n := c.namespace(r); n != nil {
				out = append(out, n)
			}
			stage = 1
			continue
		}
		break
	}
	return append(out, c.rules(items[i:], nil, false, 0)...)
}

func (c *compiler) namespace(r *syntax.Rule) Rule {
	var prefix string
	v := syntax.Trim(r.Prelude)
	if len(v) > 0 && v[0].Type == syntax.Ident {
		prefix, v = v[0].Text, syntax.Trim(v[1:])
	}
	if len(v) != 1 {
		return nil
	}
	uri, ok := urlValue(&v[0])
	if !ok {
		return nil
	}
	n := &Namespace{prefix, uri}
	c.sheet.AddNamespace(n)
	return n
}

// AddNamespace makes a prefix known to the rules that are parsed later.
func (s *Sheet) AddNamespace(n *Namespace) {
	if s.Namespaces == nil {
		s.Namespaces = &selector.Namespaces{Prefixes: map[string]string{}}
	}
	if n.Prefix == "" {
		s.Namespaces.Default = &n.URI
	} else {
		s.Namespaces.Prefixes[n.Prefix] = n.URI
	}
}

// urlValue reads a string or url().
func urlValue(v *syntax.Value) (string, bool) {
	switch v.Type {
	case syntax.String, syntax.URL:
		return v.Text, true
	case syntax.Function:
		if a := syntax.Trim(v.Args); syntax.EqualFold(v.Text, "url") && len(a) == 1 && a[0].Type == syntax.String {
			return a[0].Text, true
		}
	}
	return "", false
}

// rules compiles the contents of a block. parent is the enclosing style rule,
// if any, and scoped tells whether an @scope is the closest such context.
func (c *compiler) rules(items []syntax.Item, parent selector.List, scoped bool, depth int) []Rule {
	var out []Rule
	var run []*syntax.Declaration
	// Declarations inside a group rule that is nested in a style rule apply
	// to the parent's elements, or to the scoping root inside @scope.
	flush := func() {
		if len(run) == 0 {
			return
		}
		decls := c.declarations(run)
		run = nil
		if len(decls) == 0 {
			return
		}
		var sel selector.List
		switch {
		case parent != nil:
			sel = parent
		case scoped:
			sel, _ = selector.Parse(":where(:scope)")
		default:
			return
		}
		out = append(out, &Style{Selectors: sel, Match: sel, Decls: decls, Bare: true})
	}
	for _, it := range items {
		if it.Decl != nil {
			run = append(run, it.Decl)
			continue
		}
		flush()
		if r := c.rule(it.Rule, parent, scoped, depth); r != nil {
			out = append(out, r)
		}
	}
	flush()
	return out
}

func (c *compiler) rule(r *syntax.Rule, parent selector.List, scoped bool, depth int) Rule {
	if depth > syntax.MaxDepth {
		return nil
	}
	if r.At == "" {
		return c.style(r, parent, scoped, depth)
	}
	nested := parent != nil
	switch r.At {
	case "media":
		if !r.HasBlock {
			return nil
		}
		return &Group{Media: ParseMedia(r.Prelude), Rules: c.rules(r.Block, parent, scoped, depth+1)}
	case "supports":
		if !r.HasBlock {
			return nil
		}
		ok, valid := c.supports(r.Prelude)
		if !valid {
			return nil
		}
		return &Group{Supports: r.PreludeText, Supported: ok, Rules: c.rules(r.Block, parent, scoped, depth+1)}
	case "layer":
		if l := c.layer(r, func(items []syntax.Item) []Rule { return c.rules(items, parent, scoped, depth+1) }); l != nil {
			return l
		}
	case "scope":
		if !r.HasBlock {
			return nil
		}
		s := &Scope{}
		if !c.scopeBounds(r.Prelude, s, parent, scoped) {
			return nil
		}
		s.Rules = c.rules(r.Block, nil, true, depth+1)
		return s
	case "container":
		if !r.HasBlock {
			return nil
		}
		ct := &Container{Condition: r.PreludeText, Query: syntax.Trim(r.Prelude)}
		if len(ct.Query) > 0 && ct.Query[0].Type == syntax.Ident && !ct.Query[0].Is("not") {
			ct.Name, ct.Query = ct.Query[0].Text, syntax.Trim(ct.Query[1:])
		}
		if ct.Name == "" && len(ct.Query) == 0 {
			return nil
		}
		ct.Rules = c.rules(r.Block, parent, scoped, depth+1)
		return ct
	case "font-face":
		if r.HasBlock && !nested {
			return &Descriptors{r.At, r.PreludeText, blockDeclarations(r)}
		}
	case "page", "counter-style":
		if r.HasBlock && !nested && (r.At == "page" || r.PreludeText != "") {
			return &Descriptors{r.At, r.PreludeText, blockDeclarations(r)}
		}
	case "keyframes", "-webkit-keyframes":
		if r.HasBlock && !nested {
			if k := c.keyframes(r); k != nil {
				return k
			}
		}
	case "property":
		if r.HasBlock && !nested {
			if p := c.registered(r); p != nil {
				return p
			}
		}
	}
	// Others, such as @starting-style and unknown ones, are dropped.
	return nil
}

func (c *compiler) style(r *syntax.Rule, parent selector.List, scoped bool, depth int) Rule {
	if !r.HasBlock {
		return nil
	}
	mode := selector.TopLevel
	switch {
	case parent != nil:
		mode = selector.Nested
	case scoped:
		mode = selector.Scoped
	}
	sel, err := selector.ParseValues(r.Prelude, c.sheet.Namespaces, mode)
	if err != nil {
		return nil
	}
	s := &Style{Selectors: sel, Match: sel.Bind(parent)}
	// The leading declarations belong to the rule itself.
	i := 0
	var lead []*syntax.Declaration
	for ; i < len(r.Block) && r.Block[i].Decl != nil; i++ {
		lead = append(lead, r.Block[i].Decl)
	}
	s.Decls = c.declarations(lead)
	s.Nested = c.rules(r.Block[i:], s.Match, scoped, depth+1)
	return s
}

func (c *compiler) declarations(in []*syntax.Declaration) []Declaration {
	var out []Declaration
	for _, d := range in {
		if x, ok := Compile(d, property.Options{Quirks: c.sheet.Quirks}); ok {
			out = append(out, x)
		}
	}
	return out
}

// Compile reads one declaration. It reports false when the engine does not
// know the property or cannot read the value.
func Compile(d *syntax.Declaration, o property.Options) (Declaration, bool) {
	out := Declaration{Important: d.Important}
	if strings.HasPrefix(d.Name, "--") {
		if len(d.Name) < 3 || !syntax.ValidDeclarationValue(d.Value) {
			return out, false
		}
		out.Custom, out.Value, out.Text = d.Name, d.Value, d.Text
		return out, true
	}
	p := property.Lookup(d.Name)
	if p == nil || !syntax.ValidAnyValue(d.Value) {
		return out, false
	}
	out.Property = p
	if property.HasReference(d.Value) {
		out.Pending = d.Value
		return out, true
	}
	set, ok := p.Parse(d.Value, o)
	out.Set = set
	return out, ok
}

// ParseStyleAttribute reads the declarations of a style attribute. Nested
// rules are not allowed there and are dropped.
func ParseStyleAttribute(src string, o Options) []Declaration {
	c := &compiler{sheet: &Sheet{Quirks: o.Quirks}}
	var decls []*syntax.Declaration
	for _, it := range syntax.ParseBlockContents(src) {
		if it.Decl != nil {
			decls = append(decls, it.Decl)
		}
	}
	return c.declarations(decls)
}

func layerName(v []syntax.Value) ([]string, bool) {
	var out []string
	v = syntax.Trim(v)
	for i, x := range v {
		if i%2 == 0 {
			if x.Type != syntax.Ident || property.IsWide(x.Text) {
				return nil, false
			}
			out = append(out, x.Text)
		} else if !x.IsDelim(".") {
			return nil, false
		}
	}
	return out, len(v)%2 == 1
}

func (c *compiler) layer(r *syntax.Rule, body func([]syntax.Item) []Rule) *Layer {
	l := &Layer{Block: r.HasBlock}
	for _, part := range syntax.Split(r.Prelude) {
		n, ok := layerName(part)
		if !ok {
			return nil
		}
		l.Names = append(l.Names, n)
	}
	if !r.HasBlock {
		if l.Names == nil {
			return nil
		}
		return l
	}
	switch len(l.Names) {
	case 0:
		l.Names = [][]string{{}}
	case 1:
	default:
		return nil
	}
	if body != nil {
		l.Rules = body(r.Block)
	}
	return l
}

func (c *compiler) importRule(r *syntax.Rule) *Import {
	v := syntax.Trim(r.Prelude)
	if len(v) == 0 {
		return nil
	}
	url, ok := urlValue(&v[0])
	if !ok {
		return nil
	}
	im := &Import{URL: url, Supported: true}
	v = syntax.Trim(v[1:])
	if len(v) > 0 && v[0].Is("layer") {
		im.Layer, v = []string{}, syntax.Trim(v[1:])
	} else if len(v) > 0 && v[0].Type == syntax.Function && syntax.EqualFold(v[0].Text, "layer") {
		n, ok := layerName(v[0].Args)
		if !ok {
			return nil
		}
		im.Layer, v = n, syntax.Trim(v[1:])
	}
	if len(v) > 0 && v[0].Type == syntax.Function && syntax.EqualFold(v[0].Text, "supports") {
		ok, valid := c.supports(v[0].Args)
		if !valid {
			ok = c.supportsDeclaration(v[0].Args)
		}
		im.Condition = syntax.Serialize(v[0].Args)
		im.Supported, v = ok, syntax.Trim(v[1:])
	}
	if len(v) > 0 {
		im.Media = ParseMedia(v)
	}
	return im
}

func (c *compiler) scopeBounds(v []syntax.Value, s *Scope, parent selector.List, scoped bool) bool {
	v = syntax.Trim(v)
	bound := func(v syntax.Value, mode selector.Mode) (selector.List, bool) {
		if v.Type != syntax.OpenParen {
			return nil, false
		}
		l, err := selector.ParseValues(v.Args, c.sheet.Namespaces, mode)
		return l, err == nil
	}
	if len(v) > 0 && v[0].Type == syntax.OpenParen {
		mode := selector.TopLevel
		if parent != nil {
			mode = selector.Nested
		} else if scoped {
			mode = selector.Scoped
		}
		l, ok := bound(v[0], mode)
		if !ok {
			return false
		}
		s.StartText = l.String()
		s.Start, v = l.Bind(parent), syntax.Trim(v[1:])
	}
	if len(v) == 0 {
		return true
	}
	if len(v) < 2 || !v[0].Is("to") {
		return false
	}
	rest := syntax.Trim(v[1:])
	if len(rest) != 1 {
		return false
	}
	l, ok := bound(rest[0], selector.Scoped)
	if ok {
		s.End, s.EndText = l, l.String()
	}
	return ok
}

// blockDeclarations returns the declarations of a descriptor block.
func blockDeclarations(r *syntax.Rule) []*syntax.Declaration {
	var out []*syntax.Declaration
	for _, it := range r.Block {
		if it.Decl != nil && !it.Decl.Important {
			out = append(out, it.Decl)
		}
	}
	return out
}

// maxFrames bounds one @keyframes rule.
const maxFrames = 4096

func (c *compiler) keyframes(r *syntax.Rule) *Keyframes {
	v := syntax.Trim(r.Prelude)
	if len(v) != 1 || v[0].Type != syntax.String && (v[0].Type != syntax.Ident || property.IsWide(v[0].Text) || v[0].Is("none")) {
		return nil
	}
	k := &Keyframes{Name: v[0].Text}
	for _, it := range r.Block {
		if it.Rule == nil || it.Rule.At != "" || len(k.Frames) >= maxFrames {
			continue
		}
		if f := c.keyframe(it.Rule); f != nil {
			k.Frames = append(k.Frames, f)
		}
	}
	return k
}

func (c *compiler) keyframe(r *syntax.Rule) *Keyframe {
	f := &Keyframe{Offsets: KeyText(r.Prelude)}
	if f.Offsets == nil {
		return nil
	}
	f.Decls = c.declarations(blockDeclarations(r))
	return f
}

// KeyText reads the selector of a keyframe. It gives nil if it is wrong.
func KeyText(v []syntax.Value) []float64 {
	var out []float64
	for _, part := range syntax.Split(v) {
		switch {
		case len(part) != 1:
			return nil
		case part[0].Is("from"):
			out = append(out, 0)
		case part[0].Is("to"):
			out = append(out, 1)
		case part[0].Type == syntax.Percentage && part[0].Num >= 0 && part[0].Num <= 100:
			out = append(out, math.Round(part[0].Num*1e4)/1e6)
		default:
			return nil
		}
	}
	return out
}

func (c *compiler) registered(r *syntax.Rule) *RegisteredProperty {
	v := syntax.Trim(r.Prelude)
	if len(v) != 1 || v[0].Type != syntax.Ident || !strings.HasPrefix(v[0].Text, "--") || len(v[0].Text) < 3 {
		return nil
	}
	p := &RegisteredProperty{Name: v[0].Text}
	var inherits, initial *syntax.Declaration
	for _, d := range blockDeclarations(r) {
		switch d.Name {
		case "syntax":
			if x := syntax.Trim(d.Value); len(x) == 1 && x[0].Type == syntax.String {
				p.Syntax, _ = property.ParseSyntax(x[0].Text)
				p.SyntaxText = x[0].Text
			}
		case "inherits":
			inherits = d
		case "initial-value":
			initial = d
		}
	}
	if p.Syntax == nil || inherits == nil {
		return nil
	}
	switch strings.ToLower(inherits.Text) {
	case "true":
		p.Inherits = true
	case "false":
	default:
		return nil
	}
	if initial != nil {
		if property.HasReference(initial.Value) || !syntax.ValidDeclarationValue(initial.Value) {
			return nil
		}
		p.Initial, p.Text = initial.Value, initial.Text
		if !p.Syntax.Universal() {
			if _, ok := p.Syntax.Match(initial.Value); !ok {
				return nil
			}
		}
	} else if !p.Syntax.Universal() {
		return nil
	}
	return p
}
