package web

import (
	"encoding/xml"
	"io"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/html"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/web/api"
)

// XML documents: a parser on the tokens of encoding/xml, which are read one by
// one and so need no recursion, and a serializer.

type xmlParser struct {
	w     *Window
	doc   *dom.Node
	d     *xml.Decoder
	at    *dom.Node
	scope []xmlns
	depth int
}

// xmlns has the prefixes that the element at a depth declares.
type xmlns struct {
	depth int
	m     map[string]string
}

func (p *xmlParser) lookup(prefix string) (string, bool) {
	if prefix == "xml" {
		return dom.XML, true
	}
	for i := len(p.scope) - 1; i >= 0; i-- {
		if ns, ok := p.scope[i].m[prefix]; ok {
			return ns, ns != "" || prefix == ""
		}
	}
	return "", prefix == ""
}

func qualify(n xml.Name) string {
	if n.Space != "" {
		return n.Space + ":" + n.Local
	}
	return n.Local
}

func malformed(what string) error { return syntaxError("the XML is not well-formed: %s", what) }

// run parses into the node at. depth is the number of elements around it.
func (p *xmlParser) run() error {
	start := p.at
	for {
		t, err := p.d.RawToken()
		if err == io.EOF {
			if p.at != start {
				return malformed("an element is not closed")
			}
			return nil
		}
		if err != nil {
			return malformed(err.Error())
		}
		if p.w.rt.Interrupted() {
			return js.ErrInterrupted
		}
		switch t := t.(type) {
		case xml.StartElement:
			if err := p.open(t); err != nil {
				return err
			}
		case xml.EndElement:
			if p.at == start || p.at.Type != dom.ElementNode || nameOf(p.at) != qualify(t.Name) {
				return malformed("the end tag " + qualify(t.Name) + " does not match")
			}
			p.at = p.at.Parent
			if k := len(p.scope) - 1; k >= 0 && p.scope[k].depth == p.depth {
				p.scope = p.scope[:k]
			}
			p.depth--
		case xml.CharData:
			if p.at.Type == dom.DocumentNode {
				if strings.Trim(string(t), " \t\r\n") != "" {
					return malformed("text outside the root element")
				}
				continue
			}
			if l := p.at.LastChild; l != nil && l.Type == dom.TextNode {
				l.Data += string(t)
				continue
			}
			p.at.AppendChild(p.doc.CreateTextNode(string(t)))
		case xml.Comment:
			p.at.AppendChild(p.doc.CreateComment(string(t)))
		case xml.ProcInst:
			if t.Target == "xml" {
				continue
			}
			n, err := p.doc.CreateProcessingInstruction(t.Target, string(t.Inst))
			if err != nil {
				return ex(err)
			}
			p.at.AppendChild(n)
		case xml.Directive:
			if err := p.doctype(string(t)); err != nil {
				return err
			}
		}
	}
}

func nameOf(n *dom.Node) string {
	if n.Prefix != "" {
		return n.Prefix + ":" + n.Data
	}
	return n.Data
}

func (p *xmlParser) open(t xml.StartElement) error {
	scope := map[string]string(nil)
	for _, a := range t.Attr {
		if a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns" {
			if scope == nil {
				scope = map[string]string{}
			}
			key := a.Name.Local
			if a.Name.Space == "" {
				key = ""
			} else if a.Value == "" {
				return malformed("an empty namespace")
			}
			scope[key] = a.Value
		}
	}
	if p.depth++; scope != nil {
		p.scope = append(p.scope, xmlns{p.depth, scope})
	}
	ns, ok := p.lookup(t.Name.Space)
	if !ok {
		return malformed("the prefix " + t.Name.Space + " is not bound")
	}
	n, err := p.doc.CreateElementNS(ns, qualify(t.Name))
	if err != nil {
		return malformed("a bad name")
	}
	for _, a := range t.Attr {
		ns := ""
		switch {
		case a.Name.Space == "xmlns" || a.Name.Space == "" && a.Name.Local == "xmlns":
			ns = dom.XMLNS
		case a.Name.Space != "":
			if ns, ok = p.lookup(a.Name.Space); !ok {
				return malformed("the prefix " + a.Name.Space + " is not bound")
			}
		}
		if !n.AppendAttribute(dom.Attribute{Namespace: ns, Key: a.Name.Local, Prefix: a.Name.Space, Val: a.Value}) {
			return malformed("an attribute appears twice")
		}
	}
	n.Create()
	at := p.at
	if at.Content != nil && at.NamespaceURI == dom.HTML {
		at = at.Content
	}
	if err := at.AppendChild(n); err != nil {
		return malformed("more than one root element")
	}
	p.at = n
	return nil
}

func (p *xmlParser) doctype(s string) error {
	rest, ok := strings.CutPrefix(s, "DOCTYPE")
	if !ok || p.at.Type != dom.DocumentNode {
		return malformed("a declaration in the wrong place")
	}
	if i := strings.IndexByte(rest, '['); i >= 0 {
		rest = rest[:i]
	}
	name, rest, _ := strings.Cut(strings.TrimSpace(rest), " ")
	var ids []string
	kind, rest, _ := strings.Cut(strings.TrimSpace(rest), " ")
	for rest = strings.TrimSpace(rest); rest != "" && (rest[0] == '"' || rest[0] == '\''); rest = strings.TrimSpace(rest) {
		id, after, ok := strings.Cut(rest[1:], rest[:1])
		if !ok {
			return malformed("the doctype")
		}
		ids, rest = append(ids, id), after
	}
	public, system := "", ""
	switch {
	case kind == "PUBLIC" && len(ids) == 2:
		public, system = ids[0], ids[1]
	case kind == "SYSTEM" && len(ids) == 1:
		system = ids[0]
	}
	if err := p.doc.AppendChild(p.doc.CreateDocumentType(name, public, system)); err != nil {
		return malformed("the doctype")
	}
	return nil
}

func (w *Window) xmlDecoder(s string) *xml.Decoder {
	d := xml.NewDecoder(strings.NewReader(strings.TrimPrefix(js.USVString(s), "\ufeff")))
	d.Strict = true
	d.Entity = map[string]string{}
	d.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil } // decoded already
	return d
}

// parseXML fills a document. An error leaves a parsererror element.
func (w *Window) parseXML(doc *dom.Node, s string) error {
	p := &xmlParser{w: w, doc: doc, d: w.xmlDecoder(s), at: doc}
	err := p.run()
	if err == nil && doc.FirstElement() == nil {
		err = malformed("no root element")
	}
	if err == nil || err == js.ErrInterrupted {
		return err
	}
	w.xmlError(doc, err)
	return nil
}

func (w *Window) xmlError(doc *dom.Node, err error) {
	doc.ReplaceAll(nil)
	e, _ := doc.CreateElementNS("http://www.mozilla.org/newlayout/xml/parsererror.xml", "parsererror")
	e.AppendChild(doc.CreateTextNode(err.Error()))
	doc.AppendChild(e)
}

func (w *Window) parseXMLFragment(context *dom.Node, s string) (*dom.Node, error) {
	f := context.CreateDocumentFragment()
	around := map[string]string{}
	p := &xmlParser{w: w, doc: context.Document(), d: w.xmlDecoder(s), at: f, scope: []xmlns{{m: around}}}
	for c := context; c != nil && c.Type == dom.ElementNode; c = c.Parent {
		for _, a := range c.Attributes {
			if a.Namespace == dom.XMLNS {
				key := a.Key
				if a.Prefix == "" {
					key = ""
				}
				if _, ok := around[key]; !ok {
					around[key] = a.Val
				}
			}
		}
		if _, ok := around[c.Prefix]; !ok {
			around[c.Prefix] = c.NamespaceURI
		}
	}
	if err := p.run(); err != nil {
		return nil, err
	}
	for n := f.FirstChild; n != nil; n = n.Next(f) {
		if isScript(n) {
			n.SetHostFlag(true)
		}
	}
	return f, nil
}

type domParsers struct{ w *Window }

func (s domParsers) New() (api.DOMParser, error) { return &domParser{s.w}, nil }

type domParser struct{ w *Window }

func (*domParser) IDLName() string { return "DOMParser" }
func (p *domParser) ParseFromString(s string, kind api.DOMParserSupportedType) (api.Document, error) {
	d := p.w.adoptDocument(dom.NewDocument())
	d.Info.URL, d.Info.ContentType = p.w.doc.n.Info.URL, string(kind)
	if kind != api.DOMParserSupportedTypeTextHtml {
		d.Info.XML = true
		if err := p.w.parseXML(d, s); err != nil {
			return nil, err
		}
		return as[api.Document](d), nil
	}
	h := html.NewParser(html.Options{Document: d})
	s = js.USVString(s)
	for len(s) > 0 {
		k := min(len(s), parseChunk)
		if err := p.w.feedInert(h, h.Feed, []byte(s[:k])); err != nil {
			return nil, err
		}
		s = s[k:]
	}
	if err := p.w.feedInert(h, func([]byte) (html.Status, error) { return h.Finish() }, nil); err != nil {
		return nil, err
	}
	return as[api.Document](d), nil
}

// feedInert parses without running scripts.
func (w *Window) feedInert(h *html.Parser, f func([]byte) (html.Status, error), b []byte) error {
	status, err := f(b)
	for status == html.Paused && err == nil {
		h.Script().SetHostFlag(true)
		status, err = h.Resume()
	}
	if err == nil && w.rt.Interrupted() {
		err = js.ErrInterrupted
	}
	return err
}

type serializers struct{}

func (serializers) New() (api.XMLSerializer, error) { return &xmlSerializer{}, nil }

type xmlSerializer struct{ _ int }

func (*xmlSerializer) IDLName() string { return "XMLSerializer" }
func (*xmlSerializer) SerializeToString(n api.Node) (string, error) {
	return serializeXML(domNode(n), true)
}

// serializeXML writes the XML of a node, or of its children. Prefixes are made
// up where a namespace has none, as DOM Parsing and Serialization says.
func serializeXML(n *dom.Node, outer bool) (string, error) {
	s := &xmlWriter{}
	if !outer {
		// The children see the namespaces around them.
		s.scope = append(s.scope, xmlScope{ns: n.NamespaceURI, prefixes: map[string]string{}})
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			s.tree(c)
		}
		return s.b.String(), nil
	}
	s.scope = append(s.scope, xmlScope{prefixes: map[string]string{}})
	s.tree(n)
	return s.b.String(), nil
}

type xmlScope struct {
	ns       string            // the default namespace
	prefixes map[string]string // declared here
}

type xmlWriter struct {
	b     strings.Builder
	scope []xmlScope
	made  int
	names []string // of open elements
}

// tree walks without recursion.
func (s *xmlWriter) tree(top *dom.Node) {
	for n := top; n != nil; {
		var down *dom.Node
		if s.open(n) {
			down = n.FirstChild
			if n.Content != nil {
				down = n.Content.FirstChild
			}
		}
		if down != nil {
			n = down
			continue
		}
		for n != top && n.NextSibling == nil {
			if n = n.Parent; n.Parent == nil && n.Host != nil && n.Type == dom.DocumentFragmentNode && n != top {
				n = n.Host // of a template
			}
			s.close(n)
		}
		if n == top {
			return
		}
		n = n.NextSibling
	}
}

func (s *xmlWriter) close(n *dom.Node) {
	if n.Type == dom.ElementNode {
		k := len(s.names) - 1
		s.b.WriteString("</" + s.names[k] + ">")
		s.names, s.scope = s.names[:k], s.scope[:len(s.scope)-1]
	}
}

func (s *xmlWriter) prefixFor(ns string) (string, bool) {
	hidden := map[string]bool{}
	for i := len(s.scope) - 1; i >= 0; i-- {
		best := ""
		for p, v := range s.scope[i].prefixes {
			if v == ns && !hidden[p] && (best == "" || p < best) {
				best = p
			}
		}
		if best != "" {
			return best, true
		}
		for p := range s.scope[i].prefixes {
			hidden[p] = true
		}
	}
	return "", false
}

func (s *xmlWriter) bound(prefix string) (string, bool) {
	for i := len(s.scope) - 1; i >= 0; i-- {
		if v, ok := s.scope[i].prefixes[prefix]; ok {
			return v, true
		}
	}
	return "", false
}

var xmlText = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
var xmlAttr = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;", "\t", "&#9;", "\n", "&#10;", "\r", "&#13;")

// open writes the start of a node and tells whether an element is open.
func (s *xmlWriter) open(n *dom.Node) bool {
	b := &s.b
	switch n.Type {
	case dom.DocumentNode, dom.DocumentFragmentNode, dom.ShadowRootNode:
		return true
	case dom.TextNode:
		b.WriteString(xmlText.Replace(n.Data))
	case dom.CDATASectionNode:
		b.WriteString("<![CDATA[" + n.Data + "]]>")
	case dom.CommentNode:
		b.WriteString("<!--" + n.Data + "-->")
	case dom.ProcessingInstructionNode:
		b.WriteString("<?" + n.Target + " " + n.Data + "?>")
	case dom.DoctypeNode:
		b.WriteString("<!DOCTYPE " + n.Data)
		public, system := getAttr(n, "public"), getAttr(n, "system")
		if public != "" {
			b.WriteString(` PUBLIC "` + public + `"`)
		} else if system != "" {
			b.WriteString(" SYSTEM")
		}
		if system != "" {
			b.WriteString(` "` + system + `"`)
		}
		b.WriteString(">")
	case dom.ElementNode:
		return s.element(n)
	}
	return false
}

func (s *xmlWriter) element(n *dom.Node) bool {
	b := &s.b
	parent := s.scope[len(s.scope)-1]
	own := xmlScope{ns: parent.ns, prefixes: map[string]string{}}
	declared, hasDefault := "", false
	for _, a := range n.Attributes {
		if a.Namespace == dom.XMLNS {
			if a.Prefix == "" {
				declared, hasDefault = a.Val, true
			} else if a.Val != dom.XML {
				own.prefixes[a.Key] = a.Val
			}
		}
	}
	s.scope = append(s.scope, own)
	top := &s.scope[len(s.scope)-1]
	ns, name, extra := n.NamespaceURI, n.Data, ""
	skipDefault := false
	switch {
	case ns == parent.ns && !(hasDefault && declared != ns) && (n.Prefix == "" || ns == dom.XML):
		if ns == dom.XML {
			name = "xml:" + name
		}
		skipDefault = hasDefault && declared == parent.ns && ns != dom.HTML && false
	case ns == dom.XML:
		name = "xml:" + name
	default:
		prefix := n.Prefix
		v, ok := s.bound(prefix)
		if prefix != "" && ok && v == ns {
			name = prefix + ":" + name
			break
		}
		if p, ok := s.prefixFor(ns); ok && ns != "" && (prefix != "" || hasDefault && declared != ns) {
			name = p + ":" + name
			break
		}
		if prefix != "" && ns != "" {
			if _, taken := top.prefixes[prefix]; taken {
				s.made++
				prefix = "ns" + strconv.Itoa(s.made)
			}
			top.prefixes[prefix] = ns
			name, extra = prefix+":"+name, " xmlns:"+prefix+`="`+xmlAttr.Replace(ns)+`"`
			break
		}
		if !hasDefault || declared != ns {
			skipDefault = hasDefault
			extra = ` xmlns="` + xmlAttr.Replace(ns) + `"`
		}
		top.ns = ns
	}
	if hasDefault && !skipDefault {
		top.ns = declared
	}
	b.WriteString("<" + name + extra)
	for _, a := range n.Attributes {
		key := a.Key
		switch a.Namespace {
		case "":
		case dom.XML:
			key = "xml:" + key
		case dom.XMLNS:
			if a.Prefix == "" {
				if skipDefault {
					continue
				}
				key = "xmlns"
			} else {
				if a.Val == dom.XML {
					continue
				}
				key = "xmlns:" + key
			}
		default:
			p := a.Prefix
			if v, ok := s.bound(p); p == "" || !ok || v != a.Namespace {
				if q, ok := s.prefixFor(a.Namespace); ok {
					p = q
				} else {
					if _, taken := s.bound(p); p == "" || taken {
						s.made++
						p = "ns" + strconv.Itoa(s.made)
					}
					top.prefixes[p] = a.Namespace
					b.WriteString(" xmlns:" + p + `="` + xmlAttr.Replace(a.Namespace) + `"`)
				}
			}
			key = p + ":" + key
		}
		b.WriteString(" " + key + `="` + xmlAttr.Replace(a.Val) + `"`)
	}
	empty := n.FirstChild == nil && (n.Content == nil || n.Content.FirstChild == nil)
	if empty && (ns != dom.HTML || voidElements[n.Data]) {
		if ns == dom.HTML {
			b.WriteString(" ")
		}
		b.WriteString("/>")
		s.scope = s.scope[:len(s.scope)-1]
		return false
	}
	b.WriteString(">")
	s.names = append(s.names, name)
	if empty {
		s.close(n)
		return false
	}
	return true
}

var voidElements = map[string]bool{"area": true, "base": true, "basefont": true, "bgsound": true, "br": true, "col": true, "embed": true, "frame": true,
	"hr": true, "img": true, "input": true, "keygen": true, "link": true, "meta": true, "param": true, "source": true, "track": true, "wbr": true}
