package html

import (
	"errors"
	"io"
	"slices"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/encoding"
)

// errStuck reports a token that no insertion mode consumed. It is a bug.
var errStuck = errors.New("html: parser made no progress")

type Options struct {
	Scripting              bool
	DeclarativeShadowRoots bool
}
type Status uint8

const (
	NeedInput Status = iota
	Paused
	Done
)

// Parser accepts UTF-8. Feed and Finish run until a script, a need for
// input, or EOF. While paused, Write inserts bytes before the unread input.
type Parser struct {
	parser
	pending   [][]byte
	writes    Tokenizer
	eof, done bool
	charset   encoding.Sniffed
	restart   *encoding.Encoding
}

func NewParser(opts Options) *Parser {
	return &Parser{parser: parser{
		tokenizer: &Tokenizer{}, doc: dom.NewDocument(), scripting: opts.Scripting,
		declarative: opts.DeclarativeShadowRoots, framesetOK: true, im: initialIM,
		formatting: make(map[*Node][]Attribute),
	}}
}
func NewFragmentParser(context *dom.Element, opts Options) (*Parser, error) {
	if context == nil || context.Type != dom.ElementNode {
		return nil, dom.InvalidNodeTypeError
	}
	p := NewParser(opts)
	p.fragment = true
	p.context = context
	if doc := context.Document(); doc != nil {
		p.doc.Mode = doc.Mode
		p.quirks = doc.Mode == dom.Quirks
	}
	root, _ := p.doc.CreateElement("html")
	p.doc.AppendChild(root)
	p.oe = nodeStack{root}
	if context.NamespaceURI == dom.HTML {
		p.rawState(context.Data)
		p.tokenizer.endTag = ""
		if context.Data == "template" {
			p.templateStack = append(p.templateStack, inTemplateIM)
		}
	}
	p.resetInsertionMode()
	for n := context; n != nil; n = n.Parent {
		if n.NamespaceURI == dom.HTML && n.Data == "form" {
			p.form = n
			break
		}
	}
	return p, nil
}
func (p *parser) rawState(name string) {
	switch name {
	case "title", "textarea":
		p.tokenizer.SetState(RCDATA, name)
	case "script":
		p.tokenizer.SetState(ScriptData, name)
	case "plaintext":
		p.tokenizer.SetState(Plaintext, name)
	case "noscript":
		if p.scripting {
			p.tokenizer.SetState(RawText, name)
		}
	case "style", "xmp", "iframe", "noembed", "noframes":
		p.tokenizer.SetState(RawText, name)
	}
}
func (p *parser) comment() *Node {
	n := p.doc.CreateComment(p.tok.Data)
	if p.tok.Type == ProcessingInstructionToken {
		n.Type = dom.ProcessingInstructionNode
		n.Target = p.tok.Target
	}
	return n
}
func (p *parser) cloneFormatting(n *Node) *Node {
	attrs := p.formatting[n]
	if p.rebuilt += 1 + len(attrs); p.overBudget() {
		attrs = nil
	}
	v := &Node{OwnerDocument: p.doc, Type: ElementNode, NamespaceURI: dom.HTML, Data: n.Data, DataAtom: n.DataAtom, Attributes: slices.Clone(attrs)}
	p.formatting[v] = attrs
	return v
}
func (p *Parser) Document() *dom.Document { return p.doc }
func (p *Parser) Script() *dom.Element    { return p.script }
func (p *Parser) Feed(chunk []byte) (Status, error) {
	if p.eof || p.done {
		return Done, dom.InvalidStateError
	}
	p.tokenizer.Feed(chunk)
	if p.script != nil {
		return Paused, nil
	}
	return p.run()
}
func (p *Parser) Finish() (Status, error) {
	p.eof = true
	if p.script != nil {
		return Paused, nil
	}
	return p.run()
}
func (p *Parser) Write(chunk []byte) error {
	if p.script == nil {
		return dom.InvalidStateError
	}
	p.writes.Feed(chunk)
	return nil
}
func (p *Parser) Resume() (Status, error) {
	if p.script == nil {
		return Done, dom.InvalidStateError
	}
	p.script = nil
	if len(p.writes.buf) > 0 {
		z := p.tokenizer
		if len(z.buf) > 0 {
			p.pending = append(p.pending, z.buf)
		}
		z.buf = p.writes.buf
		z.final = false
		p.writes = Tokenizer{}
	}
	return p.run()
}
func (p *Parser) run() (Status, error) {
	z := p.tokenizer
	for !p.done && p.err == nil {
		current := p.adjustedCurrentNode()
		z.AllowCDATA(current != nil && current.NamespaceURI != dom.HTML)
		tok, ok := z.Next()
		if !ok {
			if n := len(p.pending); n > 0 {
				z.buf = append(z.buf, p.pending[n-1]...)
				p.pending[n-1] = nil
				p.pending = p.pending[:n-1]
				continue
			}
			if p.eof && !z.final {
				z.Finish()
				continue
			}
			return NeedInput, nil
		}
		p.tok = tok
		p.meta = false
		p.parseCurrentToken()
		if p.err != nil {
			break
		}
		if tok.Type == ErrorToken {
			p.done = true
			break
		}
		if p.script != nil {
			if p.scripting && !p.fragment && len(p.templateStack) == 0 {
				p.flushText()
				return Paused, nil
			}
			p.script = nil
		}
		if p.meta && p.charset.Encoding != nil && p.charset.Confidence == encoding.Tentative {
			p.changeEncoding(tok)
			if p.restart != nil {
				break
			}
		}
	}
	p.flushText()
	if p.err == nil {
		p.fillSelections()
	}
	p.done = true
	p.oe = nil
	p.afe = nil
	p.formatting = nil
	p.pending = nil
	return Done, p.err
}
func (p *parser) flushText() {
	for n, b := range p.textNodes {
		n.Data = string(b)
	}
	p.textNodes = nil
}

// Parse consumes UTF-8, resuming scripts without executing them.
func Parse(r io.Reader, opts Options) (*dom.Document, error) {
	p := NewParser(opts)
	if err := p.read(r); err != nil {
		return nil, err
	}
	return p.doc, nil
}
func ParseFragment(r io.Reader, context *dom.Element, opts Options) (*dom.DocumentFragment, error) {
	p, err := NewFragmentParser(context, opts)
	if err != nil {
		return nil, err
	}
	if err = p.read(r); err != nil {
		return nil, err
	}
	return p.Fragment(), nil
}
func (p *Parser) Fragment() *dom.DocumentFragment {
	if !p.fragment || !p.done {
		return nil
	}
	f := p.context.CreateDocumentFragment()
	if root := p.doc.FirstChild; root != nil {
		reparentChildren(f, root)
	}
	return f
}
func (p *Parser) read(r io.Reader) error {
	buf := make([]byte, 32768)
	for {
		n, err := r.Read(buf)
		if n > 0 {
			if e := p.resumeAll(p.Feed(buf[:n])); e != nil {
				return e
			}
		}
		if err == io.EOF {
			return p.resumeAll(p.Finish())
		}
		if err != nil {
			return err
		}
	}
}
func (p *Parser) resumeAll(status Status, err error) error {
	for status == Paused && err == nil {
		status, err = p.Resume()
	}
	return err
}
