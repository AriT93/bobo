package csp

import (
	"slices"
	"strings"

	"github.com/AriT93/bobo/engine/url"
)

// Sandbox is a set of restrictions of a document, as the sandbox attribute of a
// frame and the directive of that name give them. A set bit forbids.
type Sandbox uint16

const (
	SandboxNavigation  Sandbox = 1 << iota // of frames other than its own
	SandboxPopups                          // new windows
	SandboxTop                             // navigation of the top without a user action
	SandboxTopByUser                       // and with one
	SandboxOrigin                          // the origin is opaque
	SandboxForms                           // submitting them
	SandboxScripts                         // all scripts
	SandboxModals                          // alert and the like
	SandboxPropagates                      // popups get the same restrictions
	SandboxCustomLinks                     // links to other programs
	SandboxAll         Sandbox = 1<<iota - 1
)

var sandboxWords = map[string]Sandbox{
	"allow-popups": SandboxPopups | SandboxCustomLinks, "allow-top-navigation": SandboxTop | SandboxTopByUser | SandboxCustomLinks,
	"allow-top-navigation-by-user-activation": SandboxTopByUser, "allow-same-origin": SandboxOrigin, "allow-forms": SandboxForms,
	"allow-scripts": SandboxScripts, "allow-modals": SandboxModals, "allow-popups-to-escape-sandbox": SandboxPropagates,
	"allow-top-navigation-to-custom-protocols": SandboxCustomLinks,
}

// ParseSandbox reads the value of a sandbox attribute.
func ParseSandbox(words string) Sandbox { return sandbox(strings.Fields(words)) }

func sandbox(words []string) Sandbox {
	s := SandboxAll
	for _, w := range words {
		s &^= sandboxWords[strings.ToLower(w)]
	}
	return s
}

// Sandbox joins the restrictions of all policies.
func (l List) Sandbox() (s Sandbox) {
	for _, p := range l {
		if words, ok := p["sandbox"]; ok {
			s |= sandbox(words)
		}
	}
	return s
}

// MayFrame tells whether a response may be shown in a frame. header has the
// values of X-Frame-Options, u is the URL of the response, and ancestors are the
// origins of the documents around it. The policies count alone if one of them has
// frame-ancestors.
func (l List) MayFrame(header []string, u *url.URL, ancestors []string) bool {
	judged := false
	for _, p := range l {
		list, ok := p["frame-ancestors"]
		if !ok {
			continue
		}
		judged = true
		for _, a := range ancestors {
			from, err := url.Parse(a, nil) // fails for an opaque origin
			if err != nil || !slices.ContainsFunc(list, func(s string) bool { return match(s, Request{URL: from, Self: u, Redirected: true}) }) {
				return false
			}
		}
	}
	if judged {
		return true
	}
	seen := map[string]bool{}
	for _, v := range header {
		for w := range strings.SplitSeq(v, ",") {
			seen[strings.ToLower(strings.TrimSpace(w))] = true
		}
	}
	switch {
	case len(seen) > 1:
		return !seen["deny"] && !seen["sameorigin"] && !seen["allowall"]
	case seen["deny"]:
		return false
	case seen["sameorigin"]:
		return !slices.ContainsFunc(ancestors, func(a string) bool { return a == "null" || a != u.Origin() })
	}
	return true
}
