package cli

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/reader"
	"github.com/AriT93/bobo/internal/render"
	"github.com/AriT93/bobo/internal/siterules"
	"github.com/AriT93/bobo/internal/ui"
)

// dumpControl is one entry of the JSON "controls" array: a numbered link or
// form control, with the number page view shows.
type dumpControl struct {
	N       int           `json:"n"`
	Type    string        `json:"type"`
	Label   string        `json:"label"`
	URL     string        `json:"url,omitempty"`
	Value   string        `json:"value,omitempty"`
	Checked bool          `json:"checked,omitempty"`
	Options []dumpOption  `json:"options,omitempty"`
	Hidden  bool          `json:"hidden,omitempty"`
	field   *engine.Field // nil for links and unknown controls
}

type dumpOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// pageControls lists res's numbered links and controls. Controls take their
// type, value and options from the fields captured with the page.
func pageControls(res *reader.Result, fields []engine.Field) []dumpControl {
	bySel := make(map[string]*engine.Field, len(fields))
	for i := range fields {
		bySel[fields[i].Selector] = &fields[i]
	}
	out := make([]dumpControl, 0, len(res.Links))
	for _, l := range res.Links {
		c := dumpControl{N: l.N, Label: render.Sanitize(l.Text)}
		if l.Selector == "" {
			c.Type, c.URL = "link", dumpLinkTarget(res, l.URL, l.Text)
			out = append(out, c)
			continue
		}
		f := bySel[l.Selector]
		if f == nil {
			c.Type = "control"
			out = append(out, c)
			continue
		}
		c.field = f
		c.Type = render.Sanitize(f.Type)
		if lbl := render.Sanitize(firstNonEmpty(f.Label, f.Name)); lbl != "" {
			c.Label = lbl
		}
		c.Hidden = !f.Visible
		switch f.Type {
		case "checkbox", "radio":
			c.Checked = f.Checked
		case "select":
			for _, o := range f.Options {
				if o.Disabled {
					continue
				}
				c.Options = append(c.Options, dumpOption{Value: render.Sanitize(o.Value), Label: render.Sanitize(o.Label)})
				if o.Selected && c.Value == "" {
					c.Value = render.Sanitize(o.Value)
				}
			}
		default:
			if !isButton(f.Type) {
				c.Value = render.Sanitize(f.Value) // empty for passwords
			}
		}
		out = append(out, c)
	}
	return out
}

func isButton(typ string) bool {
	switch typ {
	case "submit", "button", "reset", "image":
		return true
	}
	return false
}

// controlsDump is the plain -controls body, one line per link or control:
//
//	[3] link "Docs" https://example.com/docs
//	[12] search "Search" value=""
//	[14] select "Lang" value="en" options=en,de
func controlsDump(cs []dumpControl) string {
	var sb strings.Builder
	for _, c := range cs {
		fmt.Fprintf(&sb, "[%d] %s %q", c.N, c.Type, c.Label)
		switch {
		case c.Type == "link":
			sb.WriteString(" ")
			sb.WriteString(c.URL)
		case c.field == nil, isButton(c.Type):
		case c.Type == "checkbox" || c.Type == "radio":
			if c.Checked {
				sb.WriteString(" checked")
			} else {
				sb.WriteString(" unchecked")
			}
		case c.Type == "select":
			vals := make([]string, len(c.Options))
			for i, o := range c.Options {
				vals[i] = quoteIfNeeded(o.Value)
			}
			fmt.Fprintf(&sb, " value=%q options=%s", c.Value, strings.Join(vals, ","))
		case c.Type == "password":
		default:
			fmt.Fprintf(&sb, " value=%q", c.Value)
		}
		if c.Hidden {
			sb.WriteString(" hidden")
		}
		sb.WriteString("\n")
	}
	return sb.String()
}

func quoteIfNeeded(s string) string {
	if s == "" || strings.ContainsAny(s, ", \"\\") || strconv.Quote(s) != `"`+s+`"` {
		return strconv.Quote(s)
	}
	return s
}

// doAction is one step of -do.
type doAction struct {
	src  string // as written, for error messages
	verb string // fill, select, check, uncheck, click, submit, wait, waitnav
	n    int
	arg  string        // text for fill, value for select, CSS for wait
	dur  time.Duration // waitnav: 0 means -wait-login
}

// parseActions splits a -do list on ";" (write "\;" for a literal one) and
// checks each action's syntax.
func parseActions(s string) ([]doAction, error) {
	var parts []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == ';':
			cur.WriteByte(';')
			i++
		case s[i] == ';':
			parts = append(parts, cur.String())
			cur.Reset()
		default:
			cur.WriteByte(s[i])
		}
	}
	parts = append(parts, cur.String())
	var out []doAction
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		a, err := parseAction(p)
		if err != nil {
			return nil, cliError{2, fmt.Errorf("-do: %q: %w", p, err)}
		}
		out = append(out, a)
	}
	if len(out) == 0 {
		return nil, cliError{2, errors.New("-do: no actions")}
	}
	return out, nil
}

func parseAction(p string) (doAction, error) {
	verb, rest, _ := strings.Cut(p, " ")
	rest = strings.TrimLeft(rest, " ")
	a := doAction{src: p, verb: verb}
	num := func(s string) (int, error) {
		n, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%q is not a link or control number", s)
		}
		return n, nil
	}
	var err error
	switch verb {
	case "fill", "select":
		ns, text, ok := strings.Cut(rest, "=")
		if !ok {
			return a, fmt.Errorf("want %s N=VALUE", verb)
		}
		a.n, err = num(ns)
		a.arg = text
	case "check", "uncheck", "click", "submit":
		a.n, err = num(rest)
	case "wait":
		if rest == "" {
			return a, errors.New("want wait CSS")
		}
		a.arg = rest
	case "waitnav":
		if rest = strings.TrimSpace(rest); rest != "" {
			d, derr := time.ParseDuration(rest)
			if derr != nil || d <= 0 {
				return a, errors.New("want waitnav or waitnav DURATION, such as 2m")
			}
			a.dur = d
		}
	default:
		return a, errors.New("unknown action; use fill, select, check, uncheck, click, submit, wait or waitnav")
	}
	return a, err
}

// actionErr names the failing action. code 2 is a bad action or number.
func actionErr(code int, a doAction, format string, args ...any) error {
	return cliError{code, fmt.Errorf("-do: %q: %s", a.src, fmt.Sprintf(format, args...))}
}

// runActions applies acts to the live page p, which b loaded, and returns
// the page after the last one. Numbers refer to page view of the page as it
// is when each action runs, the same numbers -controls prints.
func withoutFragment(url string) string {
	url, _, _ = strings.Cut(url, "#")
	return url
}

func runActions(ctx context.Context, b engine.Session, p *engine.Page, acts []doAction, width int, timeout, settle, waitLogin time.Duration, rule siterules.Rule, da *dumpAuth) (*engine.Page, error) {
	fresh := true // p reflects the live page
	var controls []dumpControl
	view := func() error {
		if !fresh {
			np, err := b.Capture(ctx, settle)
			if err != nil {
				return err
			}
			p, fresh = np, true
		}
		parsed, err := reader.ParsePage(p.HTML, p.URL, p.Title, p.Doc, rule.Extraction)
		if err != nil {
			return err
		}
		controls = pageControls(parsed.Render(reader.Page, width, false), p.Fields)
		return nil
	}
	if err := view(); err != nil {
		return nil, err
	}
	forms, hasForms := b.(engine.Forms)
	waiter, hasWaiter := b.(engine.Waiter)
	for i, a := range acts {
		if (a.verb == "wait" || a.verb == "waitnav") && !hasWaiter {
			return nil, actionErr(2, a, "this engine cannot wait for page changes")
		}
		if a.verb == "wait" {
			if err := waiter.WaitFor(ctx, a.arg, timeout); err != nil {
				if errors.Is(err, engine.ErrBadSelector) {
					return nil, actionErr(2, a, "%v", err)
				}
				return nil, actionErr(3, a, "%v", err)
			}
			fresh = false
			continue
		}
		if a.verb == "waitnav" {
			// Wait for a sign-in page to go on by itself, such as an Okta
			// push page after approval, or for a popup to open or close.
			d := cmp.Or(a.dur, waitLogin, defaultWaitLogin)
			// The page may have gone on since p was captured.
			moved := false
			if fresh {
				live, err := b.CurrentURL(ctx)
				moved = err == nil && withoutFragment(live) != withoutFragment(p.URL)
			}
			change := engine.Navigated
			if !moved {
				var err error
				if change, err = waiter.WaitNavigation(ctx, d); err != nil {
					return nil, actionErr(3, a, "%v", err)
				}
			}
			var np *engine.Page
			var err error
			if moved || change == engine.TabChanged {
				np, err = b.Snapshot(ctx, timeout, settle)
			} else {
				np, err = b.Capture(ctx, settle)
			}
			if aerr := da.err(); aerr != nil {
				return nil, aerr
			}
			if err != nil {
				return nil, actionErr(3, a, "%v", err)
			}
			p, fresh = np, true
			if err := view(); err != nil {
				return nil, actionErr(3, a, "%v", err)
			}
			continue
		}
		if !fresh {
			if err := view(); err != nil {
				return nil, actionErr(3, a, "%v", err)
			}
		}
		var c *dumpControl
		for i := range controls {
			if controls[i].N == a.n {
				c = &controls[i]
				break
			}
		}
		if c == nil {
			return nil, actionErr(2, a, "no link or control %d on %s", a.n, p.URL)
		}
		if c.Type == "link" {
			if a.verb != "click" {
				return nil, actionErr(2, a, "%d is a link; only click works on links", a.n)
			}
			np, err := b.LoadWaitFor(ctx, c.URL, timeout, settle, "")
			if aerr := da.err(); aerr != nil {
				return nil, aerr
			}
			if err != nil {
				return nil, actionErr(3, a, "%v", err)
			}
			if np.Doc.Kind != docs.HTML {
				if i != len(acts)-1 {
					return nil, actionErr(2, a, "the link opened a document; it has no controls")
				}
				return np, nil
			}
			p, fresh = np, true
			if err := view(); err != nil {
				return nil, actionErr(3, a, "%v", err)
			}
			continue
		}
		if !hasForms {
			return nil, actionErr(2, a, "this engine does not support form controls")
		}
		if c.field == nil {
			return nil, actionErr(3, a, "control %d was not captured; try again", a.n)
		}
		if c.Hidden {
			return nil, actionErr(2, a, "control %d is hidden", a.n)
		}
		f := c.field
		var value string
		var option *string
		activate, submit := false, false
		switch a.verb {
		case "fill":
			switch {
			case f.IsPassword():
				return nil, actionErr(2, a, "password fields cannot be filled from -do")
			case f.Type == "select" || f.Type == "checkbox" || f.Type == "radio" || isButton(f.Type):
				return nil, actionErr(2, a, "%d is a %s, not a text field", a.n, c.Type)
			}
			value = a.arg
		case "select":
			if f.Type != "select" {
				return nil, actionErr(2, a, "%d is a %s, not a select", a.n, c.Type)
			}
			v, ok := pickOption(f.Options, a.arg)
			if !ok {
				return nil, actionErr(2, a, "%d has no option %q", a.n, a.arg)
			}
			option, activate = &v, true
		case "check", "uncheck":
			if f.Type != "checkbox" && f.Type != "radio" {
				return nil, actionErr(2, a, "%d is a %s, not a checkbox or radio", a.n, c.Type)
			}
			want := a.verb == "check"
			if f.Type == "radio" && !want {
				return nil, actionErr(2, a, "a radio button cannot be unchecked; check another one")
			}
			if f.Checked == want {
				continue
			}
			activate = true
		case "click":
			activate = true
		case "submit":
			submit = true
		}
		// Rescan, like page view, so the action uses current values.
		live, err := ui.LiveControl(ctx, forms, *f)
		if err != nil {
			return nil, actionErr(3, a, "%v", err)
		}
		if submit {
			err = forms.Submit(ctx, live.Origin, live)
		} else {
			err = ui.ApplyControl(ctx, forms, live, value, false, activate, option)
		}
		if err != nil {
			// Do not relay page errors: they may quote typed text.
			return nil, actionErr(3, a, "the page changed or the control is gone")
		}
		if a.verb == "fill" {
			// Typing does not navigate. Capture again before the next lookup.
			fresh = false
			continue
		}
		np, err := b.Snapshot(ctx, timeout, settle)
		if aerr := da.err(); aerr != nil {
			return nil, aerr
		}
		if err != nil {
			return nil, actionErr(3, a, "%v", err)
		}
		p, fresh = np, true
		if err := view(); err != nil {
			return nil, actionErr(3, a, "%v", err)
		}
	}
	if !fresh {
		np, err := b.Capture(ctx, settle)
		if err != nil {
			return nil, err
		}
		p = np
	}
	return p, nil
}

// pickOption finds an enabled option by value, else by label.
func pickOption(opts []engine.Option, want string) (string, bool) {
	for _, byLabel := range []bool{false, true} {
		for _, o := range opts {
			if o.Disabled {
				continue
			}
			if (!byLabel && o.Value == want) || (byLabel && strings.TrimSpace(o.Label) == want) {
				return o.Value, true
			}
		}
	}
	return "", false
}
