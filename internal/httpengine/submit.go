package httpengine

import (
	"errors"
	"fmt"
	"net"
	"strings"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
	"golang.org/x/net/html/charset"
	"golang.org/x/text/encoding"

	"github.com/AriT93/bobo/engine/url"
)

// entry is one name and value of a form's data set.
type entry struct {
	name, value string
	file        bool // an empty file input
}

// submission builds the load that submitting form starts, or nil when
// nothing would happen: a dialog form, a missing required value, or a
// target that is not http or https.
func (d *document) submission(form, button *html.Node) (*navigation, error) {
	// The submit button's form attributes win over the form's.
	setting := func(name string) string {
		if button != nil {
			if v, ok := lookup(button, "form"+name); ok {
				return v
			}
		}
		return attr(form, name)
	}
	method := strings.ToLower(setting("method"))
	if method == "dialog" {
		return nil, nil
	}
	if !has(form, "novalidate") && (button == nil || !has(button, "formnovalidate")) && d.missingRequired(form) {
		return nil, nil
	}
	target := d.url
	if action := setting("action"); action != "" {
		u, err := url.Parse(action, d.base)
		if err != nil {
			return nil, errors.New("submit: invalid form action")
		}
		target = u
	}
	if target == nil || !isHTTP(target) {
		return nil, nil
	}
	u, err := url.Parse(target.Href(), nil)
	if err != nil {
		return nil, errors.New("submit: invalid form action")
	}
	u.SetUsername("")
	u.SetPassword("")
	if d.url.Protocol() == "https:" && u.Protocol() == "http:" && !isLoopback(u.Hostname()) {
		return nil, errors.New("blocked: a secure page tried to send a form over plain HTTP")
	}
	label, enc := d.formEncoding(form)
	entries := d.entries(form, button, label)
	encode := func(s string) string {
		if enc == nil {
			return s
		}
		out, err := encoding.HTMLEscapeUnsupported(enc.NewEncoder()).String(s)
		if err != nil {
			return s
		}
		return out
	}
	for i := range entries {
		entries[i].name, entries[i].value = encode(crlf(entries[i].name)), encode(crlf(entries[i].value))
	}
	nav := &navigation{url: u, method: "GET", from: d}
	if method != "post" {
		u.SetSearch("?" + urlencoded(entries))
		return nav, nil
	}
	nav.method = "POST"
	switch strings.ToLower(setting("enctype")) {
	case "multipart/form-data":
		boundary := "----boboFormBoundary" + token()
		nav.contentType = "multipart/form-data; boundary=" + boundary
		nav.body = multipartBody(entries, boundary)
	case "text/plain":
		nav.contentType = "text/plain"
		var b strings.Builder
		for _, e := range entries {
			fmt.Fprintf(&b, "%s=%s\r\n", e.name, e.value)
		}
		nav.body = []byte(b.String())
	default:
		nav.contentType = "application/x-www-form-urlencoded"
		nav.body = []byte(urlencoded(entries))
	}
	if nav.body == nil {
		nav.body = []byte{}
	}
	return nav, nil
}

func isLoopback(host string) bool {
	host = strings.TrimSuffix(host, ".")
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return host == "localhost" || strings.HasSuffix(host, ".localhost") || ip != nil && ip.IsLoopback()
}

// formEncoding is the charset the form is sent in. enc is nil for UTF-8.
func (d *document) formEncoding(form *html.Node) (string, encoding.Encoding) {
	name := d.encoding
	for _, label := range strings.Fields(attr(form, "accept-charset")) {
		if e, _ := charset.Lookup(label); e != nil {
			name = label
			break
		}
	}
	e, canonical := charset.Lookup(name)
	if e == nil || canonical == "utf-8" || strings.HasPrefix(canonical, "utf-16") {
		return "UTF-8", nil
	}
	return canonical, e
}

// elementsOf lists the controls of form in document order.
func (d *document) elementsOf(form *html.Node) []*html.Node {
	var out []*html.Node
	elements(d.root, func(n *html.Node) bool {
		if isControl(n) && d.formOwner(n) == form {
			out = append(out, n)
		}
		return true
	})
	return out
}

func inDatalist(n *html.Node) bool {
	for p := n.Parent; p != nil; p = p.Parent {
		if p.DataAtom == atom.Datalist {
			return true
		}
	}
	return false
}

// entries is the form data set: the successful controls.
func (d *document) entries(form, button *html.Node, encodingName string) []entry {
	var out []entry
	// Hidden inputs are part of the set though they are not listed fields.
	for _, n := range d.elementsOf(form) {
		if disabled(n) || inDatalist(n) {
			continue
		}
		typ, name := controlType(n), attr(n, "name")
		switch typ {
		case "submit", "button", "reset", "image":
			if n != button {
				continue
			}
			if typ == "image" {
				prefix := ""
				if name != "" {
					prefix = name + "."
				}
				out = append(out, entry{name: prefix + "x", value: "0"}, entry{name: prefix + "y", value: "0"})
				continue
			}
		case "checkbox", "radio":
			if !d.checked(n) {
				continue
			}
		}
		if name == "" {
			continue
		}
		switch {
		case typ == "select":
			for _, o := range d.options(n) {
				if o.Selected && !o.Disabled {
					out = append(out, entry{name: name, value: o.Value})
				}
			}
		case typ == "file":
			out = append(out, entry{name: name, file: true})
		case typ == "hidden" && strings.EqualFold(name, "_charset_"):
			out = append(out, entry{name: name, value: encodingName})
		default:
			out = append(out, entry{name: name, value: d.value(n)})
		}
	}
	return out
}

func (d *document) missingRequired(form *html.Node) bool {
	radios := map[string]bool{} // name -> one is checked
	required := map[string]bool{}
	for _, n := range d.elementsOf(form) {
		if disabled(n) {
			continue
		}
		typ := controlType(n)
		if typ == "radio" {
			name := attr(n, "name")
			radios[name] = radios[name] || d.checked(n)
			required[name] = required[name] || has(n, "required")
			continue
		}
		if !has(n, "required") || has(n, "readonly") {
			continue
		}
		switch typ {
		case "checkbox":
			if !d.checked(n) {
				return true
			}
		case "select":
			empty := true
			for _, o := range d.options(n) {
				empty = empty && (!o.Selected || o.Value == "")
			}
			if empty {
				return true
			}
		case "hidden", "range", "color", "submit", "button", "reset", "image":
		default:
			if d.value(n) == "" {
				return true
			}
		}
	}
	for name, needed := range required {
		if needed && !radios[name] {
			return true
		}
	}
	return false
}

func crlf(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.ReplaceAll(s, "\n", "\r\n")
}

// formEscape is the application/x-www-form-urlencoded byte serializer.
func formEscape(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == ' ':
			b.WriteByte('+')
		case c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '*' || c == '-' || c == '.' || c == '_':
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func urlencoded(entries []entry) string {
	pairs := make([]string, len(entries))
	for i, e := range entries {
		pairs[i] = formEscape(e.name) + "=" + formEscape(e.value)
	}
	return strings.Join(pairs, "&")
}

var quoted = strings.NewReplacer("\r", "%0D", "\n", "%0A", `"`, "%22")

func multipartBody(entries []entry, boundary string) []byte {
	var b strings.Builder
	for _, e := range entries {
		b.WriteString("--" + boundary + "\r\nContent-Disposition: form-data; name=\"" + quoted.Replace(e.name) + "\"")
		if e.file {
			b.WriteString("; filename=\"\"\r\nContent-Type: application/octet-stream")
		}
		b.WriteString("\r\n\r\n" + e.value + "\r\n")
	}
	b.WriteString("--" + boundary + "--\r\n")
	return []byte(b.String())
}
