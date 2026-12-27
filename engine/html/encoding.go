package html

import "github.com/AriT93/bobo/engine/encoding"

// ParseBytes sniffs the document and restarts at most once for a late meta
// declaration. The streaming API expects the caller to supply decoded UTF-8.
func ParseBytes(data []byte, sniff encoding.SniffOptions, opts Options) (*Node, *encoding.Encoding, error) {
	info := encoding.Sniff(data, sniff)
	for {
		text, _ := encoding.Decode(data, info.Encoding)
		p := NewParser(opts)
		p.charset = info
		if err := p.resumeAll(p.Feed([]byte(text))); err != nil {
			return nil, nil, err
		}
		if err := p.resumeAll(p.Finish()); err != nil {
			return nil, nil, err
		}
		if p.restart == nil {
			return p.doc, p.charset.Encoding, nil
		}
		info.Encoding = p.restart
		info.Confidence = encoding.Certain
	}
}

func (p *Parser) changeEncoding(t Token) {
	var declared *encoding.Encoding
	var content string
	var pragma, hasCharset bool
	for _, attr := range t.Attr {
		switch attr.Key {
		case "charset":
			declared, _ = encoding.Lookup(attr.Val)
			hasCharset = true
		case "content":
			content = attr.Val
		case "http-equiv":
			pragma = lower(attr.Val) == "content-type"
		}
	}
	if !hasCharset && pragma {
		declared = encoding.MetaCharset(content)
	}
	if declared == nil {
		return
	}
	current := p.charset.Encoding
	p.charset.Confidence = encoding.Certain
	if current == encoding.UTF16BE || current == encoding.UTF16LE {
		return
	}
	switch declared {
	case encoding.UTF16BE, encoding.UTF16LE:
		declared = encoding.UTF8
	case encoding.UserDefined:
		declared = encoding.Windows1252
	}
	if declared != current && (p.change == nil || p.change(declared)) {
		p.restart = declared
	}
}
