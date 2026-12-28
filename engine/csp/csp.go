// Package csp reads content security policies and answers whether they allow a
// request, an inline script or eval. It has what a page without a renderer
// needs: no reports and no hashes for external scripts.
package csp

import (
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/url"
)

// Policy has the sources of each directive.
type Policy map[string][]string

// List is all policies of a document. Each has to allow.
type List []Policy

// Limits, since a header or a meta element can have any size.
const (
	maxPolicies = 32
	maxSources  = 1000
)

// Parse adds the policies of a header value or a meta element.
func Parse(text string) (list List) {
	for part := range strings.SplitSeq(text, ",") {
		p := Policy{}
		for d := range strings.SplitSeq(part, ";") {
			f := strings.Fields(d)
			if len(f) == 0 {
				continue
			}
			name := strings.ToLower(f[0])
			if _, ok := p[name]; !ok {
				p[name] = f[1:min(len(f), maxSources)]
			}
		}
		if len(p) > 0 && len(list) < maxPolicies {
			list = append(list, p)
		}
	}
	return list
}

// WithoutMeta drops what a policy in a meta element may not say.
func (l List) WithoutMeta() List {
	for _, p := range l {
		delete(p, "report-uri")
		delete(p, "frame-ancestors")
		delete(p, "sandbox")
	}
	return l
}

var fallbacks = map[string][]string{
	"script-src-elem": {"script-src", "default-src"}, "script-src-attr": {"script-src", "default-src"}, "script-src": {"default-src"},
	"style-src-elem": {"style-src", "default-src"}, "style-src-attr": {"style-src", "default-src"},
	"worker-src": {"child-src", "script-src", "default-src"}, "frame-src": {"child-src", "default-src"},
	"base-uri": nil, "form-action": nil,
}

// sources finds the list that applies to a directive.
func (p Policy) sources(name string) ([]string, bool) {
	if s, ok := p[name]; ok {
		return s, true
	}
	next, known := fallbacks[name]
	if !known {
		next = []string{"default-src"}
	}
	for _, n := range next {
		if s, ok := p[n]; ok {
			return s, true
		}
	}
	return nil, false
}

var directives = map[string]string{
	"": "connect-src", "worker-script": "script-src", "script": "script-src-elem", "json": "script-src-elem", "style": "style-src-elem", "image": "img-src",
	"font": "font-src", "audio": "media-src", "video": "media-src", "track": "media-src", "object": "object-src", "embed": "object-src",
	"iframe": "frame-src", "frame": "frame-src", "worker": "worker-src", "sharedworker": "worker-src", "serviceworker": "worker-src",
	"manifest": "manifest-src", "base": "base-uri", "form": "form-action",
}

// Request is a request that a policy judges.
type Request struct {
	URL, Self *url.URL // Self is the document
	// Destination is that of Fetch, or "base" and "form".
	Destination    string
	Nonce          string
	ParserInserted bool
	Redirected     bool // then paths do not count
}

// Allows tells whether all policies allow the request.
func (l List) Allows(r Request) bool {
	return !slices.ContainsFunc(l, func(p Policy) bool { return !p.allows(r) })
}

func (p Policy) allows(r Request) bool {
	name, ok := directives[r.Destination]
	if !ok {
		name = "default-src"
	}
	list, ok := p.sources(name)
	if !ok {
		return true
	}
	if name == "script-src-elem" || name == "style-src-elem" {
		if nonce(list, r.Nonce) {
			return true
		}
		if name == "script-src-elem" && has(list, "'strict-dynamic'") {
			return !r.ParserInserted
		}
	}
	return slices.ContainsFunc(list, func(s string) bool { return match(s, r) })
}

func has(list []string, word string) bool {
	return slices.ContainsFunc(list, func(s string) bool { return strings.EqualFold(s, word) })
}

func nonce(list []string, v string) bool {
	return v != "" && slices.ContainsFunc(list, func(s string) bool {
		return len(s) > 8 && strings.EqualFold(s[:7], "'nonce-") && s[len(s)-1] == '\'' && subtle.ConstantTimeCompare([]byte(s[7:len(s)-1]), []byte(v)) == 1
	})
}

// match is "does url match expression in origin".
func match(s string, r Request) bool {
	scheme, port := strings.TrimSuffix(r.URL.Protocol(), ":"), r.URL.Port()
	self := strings.TrimSuffix(r.Self.Protocol(), ":")
	host := strings.ToLower(r.URL.Hostname())
	if port == "" {
		port = defaultPort(scheme)
	}
	network := func(s string) bool { return defaultPort(s) != "" }
	upgrade := func(from, to string) bool {
		return from == to || from == "http" && to == "https" || from == "ws" && (to == "wss" || to == "http" || to == "https") || from == "wss" && to == "https"
	}
	s = strings.TrimSpace(s)
	switch {
	case s == "*":
		return network(scheme) || scheme == self
	case strings.EqualFold(s, "'self'"):
		if r.Self.Origin() == "null" {
			return false
		}
		if r.Self.Origin() == r.URL.Origin() {
			return true
		}
		p := r.Self.Port()
		if p == "" {
			p = defaultPort(self)
		}
		return host == strings.ToLower(r.Self.Hostname()) && upgrade(self, scheme) &&
			(p == port || p == defaultPort(self) && port == defaultPort(scheme))
	case strings.HasPrefix(s, "'"):
		return false
	case strings.HasSuffix(s, ":") && !strings.Contains(s, "/"):
		return upgrade(strings.ToLower(s[:len(s)-1]), scheme)
	}
	want := self
	if a, b, ok := strings.Cut(s, "://"); ok {
		want, s = strings.ToLower(a), b
	}
	if !upgrade(want, scheme) {
		return false
	}
	s, path, hasPath := strings.Cut(s, "/")
	h, p := s, ""
	if i := strings.LastIndexByte(s, ':'); i >= 0 && !strings.HasSuffix(s, "]") {
		h, p = s[:i], s[i+1:]
	}
	h = strings.ToLower(h)
	if rest, ok := strings.CutPrefix(h, "*"); ok {
		if rest != "" && (rest[0] != '.' || !strings.HasSuffix(host, rest)) {
			return false
		}
	} else if h != host || h == "" {
		return false
	}
	switch p {
	case "*":
	case "":
		if port != defaultPort(scheme) {
			return false
		}
	default:
		if p != port && !(p == "80" && port == "443" && scheme == "https") {
			return false
		}
	}
	if !hasPath || r.Redirected {
		return true
	}
	path = "/" + path
	if strings.HasSuffix(path, "/") {
		return strings.HasPrefix(r.URL.Pathname(), path)
	}
	return r.URL.Pathname() == path
}

func defaultPort(scheme string) string {
	return map[string]string{"http": "80", "https": "443", "ws": "80", "wss": "443", "ftp": "21"}[scheme]
}

// Inline tells whether an inline script may run or an inline style sheet may
// apply. The directive is script-src-elem, script-src-attr or style-src-elem.
func (l List) Inline(directive, nonceValue, source string) bool {
	for _, p := range l {
		list, ok := p.sources(directive)
		if !ok {
			continue
		}
		elem := directive == "script-src-elem" || directive == "style-src-elem"
		hashes := elem || has(list, "'unsafe-hashes'")
		strict, allowed := false, has(list, "'unsafe-inline'")
		ok = elem && nonce(list, nonceValue)
		for _, s := range list {
			switch v := strings.ToLower(s); {
			case v == "'strict-dynamic'" || strings.HasPrefix(v, "'nonce-"):
				strict = true
			case strings.HasPrefix(v, "'sha"):
				strict = true
				ok = ok || hashes && hash(s, source)
			}
		}
		if ok || allowed && !strict {
			continue
		}
		return false
	}
	return true
}

func hash(s, source string) bool {
	kind, want, _ := strings.Cut(strings.Trim(s, "'"), "-")
	var sum []byte
	switch strings.ToLower(kind) {
	case "sha256":
		v := sha256.Sum256([]byte(source))
		sum = v[:]
	case "sha384":
		v := sha512.Sum384([]byte(source))
		sum = v[:]
	case "sha512":
		v := sha512.Sum512([]byte(source))
		sum = v[:]
	}
	want = strings.NewReplacer("-", "+", "_", "/").Replace(want)
	return sum != nil && want == base64.StdEncoding.EncodeToString(sum)
}

// Eval tells whether eval() and new Function() may be used.
func (l List) Eval() bool { return l.word("'unsafe-eval'") }

// Wasm tells whether WebAssembly may be compiled.
func (l List) Wasm() bool { return l.word("'unsafe-eval'", "'wasm-unsafe-eval'") }

func (l List) word(words ...string) bool {
	for _, p := range l {
		if list, ok := p.sources("script-src"); ok && !slices.ContainsFunc(words, func(w string) bool { return has(list, w) }) {
			return false
		}
	}
	return true
}
