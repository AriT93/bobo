package url

import (
	"errors"
	"strconv"
	"strings"

	"github.com/AriT93/bobo/engine/encoding"
)

type state int

const (
	scheme state = iota
	relative
	authority
	hostname
	port
	path
	query
	fragment
	done
)

type parser struct {
	u      URL
	enc    *encoding.Encoding // the document's, for queries; nil is UTF-8
	issues []string
	err    error
}

func (p *parser) warn(reason string) { p.issues = append(p.issues, reason) }
func (p *parser) fail(reason string) { p.warn(reason); p.err = errors.New(reason) }

func defaultPort(s string) string {
	switch s {
	case "http", "ws":
		return "80"
	case "https", "wss":
		return "443"
	case "ftp":
		return "21"
	}
	return ""
}
func special(s string) bool { return s == "file" || defaultPort(s) != "" }
func letter(c byte) bool    { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func schemeEnd(s string) int {
	if s == "" || !letter(s[0]) {
		return -1
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if c == ':' {
			return i
		}
		if !letter(c) && !digits(s[i:i+1]) && !strings.ContainsRune("+.-", rune(c)) {
			break
		}
	}
	return -1
}

func drive(s string) bool { return len(s) == 2 && letter(s[0]) && (s[1] == ':' || s[1] == '|') }
func startsDrive(s string) bool {
	return len(s) >= 2 && drive(s[:2]) && (len(s) == 2 || strings.IndexByte("/?#", s[2]) >= 0)
}
func driveRoot(s string) string {
	if len(s) >= 3 && s[0] == '/' && drive(s[1:3]) && (len(s) == 3 || s[3] == '/') {
		return s[:3]
	}
	return ""
}
func shorten(s string, file bool) string {
	if file && driveRoot(s) == s {
		return s
	}
	if i := strings.LastIndexByte(s, '/'); i >= 0 {
		return s[:i]
	}
	return ""
}

// Parse resolves input against base. A nil base requires an absolute URL.
func Parse(input string, base *URL) (*URL, error) {
	u, _, err := ParseWithValidation(input, base)
	return u, err
}

// ParseWithEncoding parses a URL found in a document in the encoding enc,
// which percent-encodes the query of a special URL as the URL Standard says.
// ws and wss URLs, other schemes, the rest of the URL, and documents in UTF-16
// or the replacement encoding use UTF-8. A nil enc is UTF-8.
func ParseWithEncoding(input string, base *URL, enc *encoding.Encoding) (*URL, error) {
	p := parser{enc: enc}
	p.run(input, base, scheme, false)
	if p.err != nil {
		return nil, p.err
	}
	return &p.u, nil
}

func CanParse(input string, base *URL) bool {
	_, err := Parse(input, base)
	return err == nil
}

// ParseWithValidation also returns recoverable and fatal validation errors.
func ParseWithValidation(input string, base *URL) (*URL, []string, error) {
	var p parser
	p.run(input, base, scheme, false)
	if p.err != nil {
		return nil, p.issues, p.err
	}
	return &p.u, p.issues, nil
}

func (p *parser) run(s string, base *URL, st state, override bool) {
	u := &p.u
	var input string
	s = scalar(s)
	if !override {
		trimmed := strings.TrimFunc(s, func(r rune) bool { return r <= 32 })
		if trimmed != s {
			p.warn("invalid-URL-unit")
		}
		s = trimmed
	}
	if strings.ContainsAny(s, "\t\r\n") {
		p.warn("invalid-URL-unit")
		s = strings.NewReplacer("\t", "", "\r", "", "\n", "").Replace(s)
	}
	for st != done && p.err == nil {
		file := u.scheme == "file"
		sp := special(u.scheme)
		switch st {
		case scheme:
			if override {
				s += ":"
			}
			i := schemeEnd(s)
			if i < 0 {
				if override {
					p.fail("invalid-scheme")
					return
				}
				st = relative
				continue
			}
			name := strings.ToLower(s[:i])
			if override {
				if special(name) != sp || name == "file" && (u.credentials() || u.port != "") || file && u.host == "" {
					return
				}
				u.scheme = name
				if defaultPort(name) == u.port {
					u.port = ""
				}
				return
			}
			u.scheme = name
			s = s[i+1:]
			if name == "file" || special(name) && base != nil && base.scheme == name {
				st = relative
				continue
			}
			if special(name) {
				if !strings.HasPrefix(s, "//") {
					p.warn("special-scheme-missing-following-solidus")
				}
				s = strings.TrimLeft(p.slashes(s), "/")
				st = authority
			} else if strings.HasPrefix(s, "//") {
				s = s[2:]
				st = authority
			} else {
				u.opaque = !strings.HasPrefix(s, "/")
				st = path
			}
		case relative:
			explicit := u.scheme != ""
			if !explicit {
				if base == nil || base.opaque && !strings.HasPrefix(s, "#") {
					p.fail("missing-scheme-non-relative-URL")
					return
				}
				u.scheme = base.scheme
				file = u.scheme == "file"
				sp = special(u.scheme)
			}
			if sp {
				s = p.slashes(s)
			}
			if strings.HasPrefix(s, "//") {
				s = s[2:]
				if sp && !file {
					s = strings.TrimLeft(s, "/")
				}
				st = authority
				continue
			}
			if explicit {
				p.warn("special-scheme-missing-following-solidus")
			}
			if file {
				u.authority = true
			}
			if base == nil || base.scheme != u.scheme {
				st = path
				continue
			}
			*u = *base
			u.params = nil
			u.fragment = nil
			if s == "" {
				return
			}
			if s[0] == '#' {
				s = s[1:]
				st = fragment
				continue
			}
			u.query = nil
			if s[0] == '?' {
				s = s[1:]
				st = query
				continue
			}
			if s[0] == '/' {
				u.path = ""
				if file && !startsDrive(s[1:]) {
					u.path = driveRoot(base.path)
				}
			} else if file && startsDrive(s) {
				p.warn("file-invalid-Windows-drive-letter")
				u.path = ""
			} else {
				u.path = shorten(u.path, file)
			}
			st = path
		case authority, hostname:
			if sp {
				s = p.slashes(s)
			}
			end := strings.IndexAny(s, "/?#")
			if end < 0 {
				end = len(s)
			}
			part := s[:end]
			s = s[end:]
			if !override {
				u.authority = true
				if file && drive(part) {
					p.warn("file-invalid-Windows-drive-letter-host")
					s = "/" + part + s
					part = ""
				} else if !file {
					if at := strings.LastIndexByte(part, '@'); at >= 0 {
						p.warn("invalid-credentials")
						user, pass, _ := strings.Cut(part[:at], ":")
						u.username = encode(user, userSet)
						u.password = encode(pass, userSet)
						part = part[at+1:]
						if part == "" {
							p.fail("host-missing")
							return
						}
					}
				}
			}
			colon := strings.IndexByte(part, ':')
			if strings.HasPrefix(part, "[") {
				if close := strings.IndexByte(part, ']'); close >= 0 {
					colon = strings.IndexByte(part[close:], ':')
					if colon >= 0 {
						colon += close
					}
				}
			}
			if colon >= 0 && !file {
				if st == hostname {
					return
				}
				s = part[colon+1:] + s
				part = part[:colon]
				if part == "" {
					p.fail("host-missing")
					return
				}
				st = port
			} else {
				st = path
			}
			if part == "" {
				if sp && !file {
					p.fail("host-missing")
					return
				}
				if override && (u.credentials() || u.port != "") {
					return
				}
				u.host = ""
			} else {
				u.host = p.host(part, sp)
			}
			if file && u.host == "localhost" {
				u.host = ""
			}
			u.authority = true
			if override && st != port {
				return
			}
		case port:
			i := 0
			for i < len(s) && s[i] >= '0' && s[i] <= '9' {
				i++
			}
			if i < len(s) && !override && !strings.ContainsRune("/?#", rune(s[i])) {
				p.fail("port-invalid")
				return
			}
			if i > 0 {
				n, err := strconv.ParseUint(s[:i], 10, 16)
				if err != nil {
					p.fail("port-out-of-range")
					return
				}
				u.port = strconv.FormatUint(n, 10)
				if u.port == defaultPort(u.scheme) {
					u.port = ""
				}
			}
			if override {
				return
			}
			s = s[i:]
			st = path
		case path:
			st = done
			if !override {
				if i := strings.IndexAny(s, "?#"); i >= 0 {
					st = fragment
					if s[i] == '?' {
						st = query
					}
					s, input = s[:i], s[i+1:]
				}
			}
			if u.opaque {
				if st != done && strings.HasSuffix(s, " ") {
					u.path = p.encode(s[:len(s)-1], "") + "%20"
				} else {
					u.path = p.encode(s, "")
				}
			} else {
				if sp {
					s = p.slashes(s)
				}
				if s != "" || sp || override && !u.authority {
					p.path(strings.TrimPrefix(s, "/"), file)
				}
			}
			s = input
		case query:
			st = done
			if !override {
				if i := strings.IndexByte(s, '#'); i >= 0 {
					st = fragment
					s, input = s[:i], s[i+1:]
				}
			}
			set := querySet
			if sp {
				set += "'"
			}
			var q string
			if enc := p.enc.OutputEncoding(); enc != encoding.UTF8 && sp && u.scheme != "ws" && u.scheme != "wss" {
				q = p.encodeQuery(s, set, enc)
			} else {
				q = p.encode(s, set)
			}
			u.query = &q
			s = input
		case fragment:
			f := p.encode(s, fragmentSet)
			u.fragment = &f
			return
		}
	}
}

func (p *parser) slashes(s string) string {
	if i := strings.IndexAny(s, "?#"); i >= 0 {
		return p.slashes(s[:i]) + s[i:]
	}
	if strings.Contains(s, "\\") {
		p.warn("invalid-reverse-solidus")
		return strings.ReplaceAll(s, "\\", "/")
	}
	return s
}

func (p *parser) path(s string, file bool) {
	var segments []string
	if p.u.path != "" {
		segments = strings.Split(p.u.path[1:], "/")
	}
	for {
		part, rest, more := strings.Cut(s, "/")
		switch strings.ToLower(part) {
		case ".", "%2e":
			if !more {
				segments = append(segments, "")
			}
		case "..", ".%2e", "%2e.", "%2e%2e":
			n := len(segments)
			if n > 0 && !(file && n == 1 && drive(segments[0])) {
				segments = segments[:n-1]
			}
			if !more {
				segments = append(segments, "")
			}
		default:
			if file && len(segments) == 0 && drive(part) {
				part = part[:1] + ":"
			}
			segments = append(segments, p.encode(part, pathSet))
		}
		if !more {
			break
		}
		s = rest
	}
	p.u.path = "/" + strings.Join(segments, "/")
}
