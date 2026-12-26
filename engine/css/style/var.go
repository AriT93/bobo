package style

import (
	"strings"

	"github.com/AriT93/bobo/engine/css/syntax"
)

// Limits on var() substitution from hostile input.
const (
	// maxTokens and maxBytes bound one substituted value.
	maxTokens = 1 << 16
	maxBytes  = 1 << 21
	// maxExpansion bounds the tokens substituted for one element.
	maxExpansion = 1 << 20
	// maxChain bounds how many custom properties one value goes through.
	maxChain = 256
)

type budget struct {
	tokens, bytes int
}

func (b *budget) take(v []syntax.Value, depth int) bool {
	if depth > syntax.MaxDepth {
		return false
	}
	for i := range v {
		b.tokens--
		b.bytes -= len(v[i].Raw)
		if b.tokens < 0 || b.bytes < 0 || !b.take(v[i].Args, depth+1) {
			return false
		}
	}
	return true
}

// substitute replaces var() and env() in v. It reports false when the result
// is invalid.
func (p *pass) substitute(v []syntax.Value) ([]syntax.Value, bool) {
	b := budget{maxTokens, maxBytes}
	out, ok := p.expand(nil, v, &b, 0)
	if !ok {
		return nil, false
	}
	return syntax.Trim(out), true
}

func (p *pass) expand(out, v []syntax.Value, b *budget, depth int) ([]syntax.Value, bool) {
	if depth > syntax.MaxDepth {
		return nil, false
	}
	// emit copies replacement tokens, charging the limits.
	emit := func(x []syntax.Value) bool {
		before := b.tokens
		if !b.take(x, depth) {
			return false
		}
		p.expanded += before - b.tokens
		if p.expanded > maxExpansion {
			return false
		}
		out = append(out, x...)
		return true
	}
	for i := range v {
		x := v[i]
		isVar := x.Type == syntax.Function && syntax.EqualFold(x.Text, "var")
		isEnv := x.Type == syntax.Function && syntax.EqualFold(x.Text, "env")
		if !isVar && !isEnv {
			if x.Args != nil {
				args, ok := p.expand(make([]syntax.Value, 0, len(x.Args)), x.Args, b, depth+1)
				if !ok {
					return nil, false
				}
				x.Args = args
			}
			b.tokens--
			b.bytes -= len(x.Raw)
			if b.tokens < 0 || b.bytes < 0 {
				return nil, false
			}
			out = append(out, x)
			continue
		}
		comma := -1
		for j := range x.Args {
			if x.Args[j].Type == syntax.Comma {
				comma = j
				break
			}
		}
		head := x.Args
		if comma >= 0 {
			head = x.Args[:comma]
		}
		head = syntax.Trim(head)
		var repl []syntax.Value
		found := false
		if isVar {
			if len(head) != 1 || head[0].Type != syntax.Ident || !strings.HasPrefix(head[0].Text, "--") {
				return nil, false
			}
			if c := p.variable(head[0].Text); c != nil && !c.invalid {
				repl, found = c.tokens, true
			}
		} else {
			if len(head) == 0 || head[0].Type != syntax.Ident {
				return nil, false
			}
			// A terminal has no unsafe areas.
			if strings.HasPrefix(head[0].Text, "safe-area-inset-") {
				repl, found = zeroPx, true
			}
		}
		switch {
		case found:
			if !emit(repl) {
				return nil, false
			}
		case comma >= 0:
			var ok bool
			if out, ok = p.expand(out, syntax.Trim(x.Args[comma+1:]), b, depth+1); !ok {
				return nil, false
			}
		default:
			return nil, false
		}
	}
	return out, true
}

var zeroPx = syntax.ParseValues("0px")
