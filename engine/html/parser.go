package html

import (
	"errors"
	"io"
	"slices"

	a "golang.org/x/net/html/atom"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/encoding"
)

// errStuck reports a token that no insertion mode consumed. It is a bug.
var errStuck = errors.New("html: parser made no progress")

type Options struct {
	Scripting              bool
	DeclarativeShadowRoots bool
	// Document is an empty document to fill. The default is a new one.
	Document *dom.Document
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
	pending   [][]byte // input for later, the next last
	barriers  []int    // sizes of pending at the insertion points of scripts
	writes    Tokenizer
	eof, done bool
	charset   encoding.Sniffed
	restart   *encoding.Encoding
	change    func(*encoding.Encoding) bool
}

// SetCharset tells how the input was decoded. While that is tentative, a meta
// element can name another encoding. change hears of it, and parsing stops if
// it returns true, to start again. See Restart.
func (p *Parser) SetCharset(is encoding.Sniffed, change func(*encoding.Encoding) bool) {
	p.charset, p.change = is, change
}

// Restart is the encoding to start again with, or nil.
func (p *Parser) Restart() *encoding.Encoding { return p.restart }

func NewParser(opts Options) *Parser {
	if opts.Document == nil {
		opts.Document = dom.NewDocument()
	}
	return &Parser{parser: parser{
		tokenizer: &Tokenizer{}, doc: opts.Document, scripting: opts.Scripting,
		declarative: opts.DeclarativeShadowRoots, framesetOK: true, im: initialIM,
		formatting: make(map[*Node][]Attribute),
	}}
}
func NewFragmentParser(context *dom.Element, opts Options) (*Parser, error) {
	if context == nil || context.Type != dom.ElementNode {
		return nil, dom.InvalidNodeTypeError
	}
	p := NewParser(opts)
	if doc := context.Document(); doc != nil {
		p.doc.Info.TemplateDocument = doc.TemplateContentsOwner()
	}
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
	n := p.currentDocument().CreateComment(p.tok.Data)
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
	v := &Node{OwnerDocument: p.currentDocument(), Type: ElementNode, NamespaceURI: dom.HTML, Data: n.Data, DataAtom: n.DataAtom, Attributes: slices.Clone(attrs)}
	p.formatting[v] = attrs
	v.Create()
	return v
}
func (p *Parser) Document() *dom.Document { return p.doc }
func (p *Parser) Script() *dom.Element    { return p.script }

// Current is the element that the parser is in. Its content is not complete.
func (p *Parser) Current() *dom.Node { return p.oe.top() }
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

// Begin tells that a script starts to run. Until the matching End, Insert puts
// text at the insertion point, which is just after the script. Scripts nest:
// one that Process stops at may begin before the outer one has ended.
func (p *Parser) Begin() {
	p.pending = append(p.pending, p.tokenizer.buf)
	p.tokenizer.buf = nil
	p.barriers = append(p.barriers, len(p.pending))
}

// Insert is document.write without the parsing.
func (p *Parser) Insert(text string) { p.tokenizer.Feed([]byte(text)) }

// Process parses up to the insertion point. While a script is not done, it does
// nothing and returns Paused.
func (p *Parser) Process() (Status, error) {
	if p.script != nil {
		return Paused, nil
	}
	return p.run()
}

// Done tells that the script that parsing stopped at has run, or never will.
func (p *Parser) Done() { p.script = nil }

// End undoes Begin.
func (p *Parser) End() {
	n := len(p.pending) - 1
	p.tokenizer.buf = append(p.tokenizer.buf, p.pending[n]...)
	p.pending = p.pending[:n]
	p.barriers = p.barriers[:len(p.barriers)-1]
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
			if n := len(p.barriers); n > 0 && len(p.pending) == p.barriers[n-1] {
				return NeedInput, nil
			}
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
		// The text of a script starts where its start tag ends.
		if tok.Type == StartTagToken && tok.Data == "script" && len(p.oe) > 0 && p.oe.top().DataAtom == a.Script {
			p.oe.top().Line = int32(z.lines + 1)
		}
		if tok.Type == ErrorToken {
			p.done = true
			break
		}
		if p.script != nil {
			if p.scripting && !p.fragment && len(p.templateStack) == 0 {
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
	p.textNodes = nil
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
	owner := p.context.Document()
	if p.context.Content != nil {
		owner = p.context.Content.Document()
	}
	f := owner.CreateDocumentFragment()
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
