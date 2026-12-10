package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

// Field describes a control on the live page. Password values are never read.
type Field struct {
	Form         int      `json:"form"`            // index of the owning <form>, -1 when outside any form
	Selector     string   `json:"selector"`        // stable CSS selector, valid until the document is replaced
	Type         string   `json:"type"`            // input type, lower case ("text", "password", ...)
	Name         string   `json:"name"`            // name attribute
	ID           string   `json:"id"`              // id attribute
	Label        string   `json:"label"`           // associated label, aria-label or placeholder
	Autocomplete string   `json:"autocomplete"`    // autocomplete attribute, e.g. "username", "one-time-code"
	Value        string   `json:"value,omitempty"` // Never populated for passwords.
	Options      []Option `json:"options,omitempty"`
	Disabled     bool     `json:"disabled"`
	Visible      bool     `json:"visible"` // rendered with a non-empty box
	Checked      bool     `json:"checked"` // checkbox or radio state
	// Origin and Doc identify the document the scan ran in: its
	// location.origin and a random per-document token. FillField only
	// writes into a document that still has both, so a navigation after
	// the scan cannot redirect a secret into a different page.
	Origin string `json:"origin"`
	Doc    string `json:"doc"`
}

type Option struct {
	Label    string `json:"label"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled"`
	Selected bool   `json:"selected"`
}

// IsPassword reports whether the field is a password input.
func (f Field) IsPassword() bool { return f.Type == "password" }

// listFieldsJS tags every fillable control with a data-bobo-id attribute
// (re-using an existing tag) and returns a description of each one. It
// never reads password values.
const listFieldsJS = `(() => {
  if (!window.__boboDoc) {
    const a = new Uint8Array(16);
    crypto.getRandomValues(a);
    Object.defineProperty(window, "__boboDoc", {value: Array.from(a, x => x.toString(16).padStart(2, "0")).join("")});
  }
  const doc = window.__boboDoc, origin = location.origin;
  const skip = new Set(["hidden","file","range","color"]);
  const forms = Array.from(document.forms);
  let next = (window.__boboNext || 0);
  const out = [];
  for (const el of document.querySelectorAll("input, textarea, select, button")) {
    const type = (["TEXTAREA", "SELECT"].includes(el.tagName) ? el.tagName : (el.getAttribute("type") || (el.tagName === "BUTTON" ? "submit" : "text"))).toLowerCase();
    if (skip.has(type)) continue;
    if (!el.hasAttribute("data-bobo-id")) el.setAttribute("data-bobo-id", String(++next));
    const r = el.getBoundingClientRect();
    const cs = getComputedStyle(el);
    const visible = r.width > 0 && r.height > 0 && cs.visibility !== "hidden" && cs.display !== "none";
    let label = "";
    if (el.labels && el.labels.length) {
      // A wrapping label also holds the control's own text: options or
      // a textarea's value. Leave those out.
      const copy = el.labels[0].cloneNode(true);
      copy.querySelectorAll("select, textarea, datalist, script, style").forEach(c => c.remove());
      label = copy.textContent;
    }
    if (!label) label = el.getAttribute("aria-label") || el.getAttribute("placeholder") || "";
    if (!label && el.getAttribute("aria-labelledby")) label = el.getAttribute("aria-labelledby").split(/\s+/).map(id => { const t = document.getElementById(id); return t ? (t.getAttribute("aria-label") || t.textContent) : ""; }).join(" ");
    if (!label.trim() && ["submit","button","reset","image"].includes(type)) {
      const icon = el.querySelector("[aria-label], img[alt], [title], svg title");
      label = (el.tagName === "BUTTON" ? el.textContent.trim() : "") || el.value || el.getAttribute("alt") || el.getAttribute("title") || (icon ? (icon.getAttribute("aria-label") || icon.getAttribute("alt") || icon.getAttribute("title") || icon.textContent) : "") || "";
    }
    const autocomplete = (el.getAttribute("autocomplete") || "").toLowerCase();
    const credential = type === "password" || /(?:^|\s)(?:username|current-password|new-password|one-time-code)(?:$|\s)/.test(autocomplete) || /pass(?:word|wd)?|otp|totp|token|secret|user(?:name)?|login|auth.?code/i.test(el.name + " " + el.id);
    out.push({
      form: el.form ? forms.indexOf(el.form) : -1,
      selector: '[data-bobo-id="' + el.getAttribute("data-bobo-id") + '"]',
      type: type,
      name: el.getAttribute("name") || "",
      id: el.id || "",
      label: label.replace(/\s+/g, " ").trim().slice(0, 80),
      autocomplete: (el.getAttribute("autocomplete") || "").toLowerCase(),
      visible: visible,
      disabled: el.matches(":disabled"),
      checked: el.checked === true,
      value: credential ? "" : el.value,
      options: !credential && el.tagName === "SELECT" ? Array.from(el.options, o => ({label:o.label, value:o.value, disabled:o.disabled || (o.parentElement.tagName === "OPTGROUP" && o.parentElement.disabled), selected:o.selected})) : [],
      origin: origin,
      doc: doc,
    });
  }
  window.__boboNext = next;
  return JSON.stringify(out);
})()`

// FormFields lists the fillable controls on the current page.
func (b *Browser) FormFields(ctx context.Context) ([]Field, error) {
	if a := b.active(); a != b {
		return a.FormFields(ctx)
	}
	runCtx, cancel := b.opCtx(ctx, 10*time.Second)
	defer cancel()
	raw, err := chromedp.Run(runCtx, chromedp.Evaluate[string](listFieldsJS))
	if err != nil {
		return nil, fmt.Errorf("list form fields: %w", err)
	}
	var fields []Field
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return nil, fmt.Errorf("decode form fields: %w", err)
	}
	return fields, nil
}

// fillJS runs inside the page. Origin and document checks, focus, and
// insertion all happen in one JavaScript task, so no navigation can land
// between them: whichever document executes this verifies itself, and a
// replacement document fails the token check. The text arrives as a JSON
// string literal and is never part of a returned value.
const fillJS = `((origin, doc, sel, text) => {
  if (location.origin !== origin) return "origin";
  if (window.__boboDoc !== doc) return "document";
  const el = document.querySelector(sel);
  if (!el || (el.tagName !== "INPUT" && el.tagName !== "TEXTAREA")) return "node";
  if (el.matches(":disabled") || el.readOnly) return "node";
  el.focus();
  if (document.activeElement !== el) return "focus";
  el.select();
  // execCommand fires real beforeinput/input events, so framework
  // listeners (React, Vue, ...) see the edit; it replaces the selection.
  const ok = text === "" ? document.execCommand("delete") : document.execCommand("insertText", false, text);
  if (!ok) {
    const proto = el.tagName === "TEXTAREA" ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value").set.call(el, text);
    el.dispatchEvent(new Event("input", {bubbles: true}));
    el.dispatchEvent(new Event("change", {bubbles: true}));
  }
  return "ok";
})`

// ErrFillAborted is returned when the page changed after the field scan.
// Nothing was written.
var ErrFillAborted = errors.New("page changed since the form was scanned; nothing was filled")

// FillField replaces the content of f with text. It only writes when the
// live document is the one f was scanned in (same document token) and its
// origin is exactly origin (scheme, host, port); otherwise it returns
// ErrFillAborted without touching anything. The check and the insertion run
// in a single page task, so navigation between them cannot redirect the
// text. text is never included in returned errors.
func (b *Browser) FillField(ctx context.Context, origin string, f Field, text string) error {
	if a := b.active(); a != b {
		return a.FillField(ctx, origin, f, text)
	}
	if origin == "" || f.Origin != origin || f.Doc == "" {
		return fmt.Errorf("fill %s: %w", f.Selector, ErrFillAborted)
	}
	runCtx, cancel := b.opCtx(ctx, 10*time.Second)
	defer cancel()
	args := make([]string, 0, 4)
	for _, v := range []string{origin, f.Doc, f.Selector, text} {
		j, err := json.Marshal(v)
		if err != nil {
			return fmt.Errorf("fill %s: encode: %w", f.Selector, err)
		}
		args = append(args, string(j))
	}
	b.private.Store(true)
	res, err := chromedp.Run(runCtx, chromedp.Evaluate[string](fillJS+"("+strings.Join(args, ",")+")"))
	if err != nil {
		return fmt.Errorf("fill %s: %w", f.Selector, redact(err, text))
	}
	switch res {
	case "ok":
		return nil
	case "origin", "document", "node":
		return fmt.Errorf("fill %s: %w (%s)", f.Selector, ErrFillAborted, res)
	}
	return fmt.Errorf("fill %s: could not focus the field", f.Selector)
}

// Submit submits the form owning f only in the scanned document. The
// identity check and click/requestSubmit run in one JavaScript task, so a
// navigation cannot redirect the action after validation. For controls
// outside forms, dispatch Enter to the validated element.
func (b *Browser) Submit(ctx context.Context, origin string, f Field) error {
	if a := b.active(); a != b {
		return a.Submit(ctx, origin, f)
	}
	if origin == "" || f.Origin != origin || f.Doc == "" {
		return ErrFillAborted
	}
	runCtx, cancel := b.opCtx(ctx, 10*time.Second)
	defer cancel()
	args, _ := json.Marshal([]string{origin, f.Doc, f.Selector})
	b.private.Store(true)
	priorURL, _ := chromedp.Run(runCtx, chromedp.Location())
	b.nav.markActionURL(priorURL)
	b.noteAction()
	result, err := chromedp.Run(runCtx, chromedp.Evaluate[string](`((args) => {
 const [origin, doc, sel] = args;
 if (location.origin !== origin || window.__boboDoc !== doc) return "stale";
 const el = document.querySelector(sel);
 if (!el || el.matches(":disabled")) return "stale";
 if (el.form) {
   // form.elements also includes submitters associated by a form attribute.
   const btn = Array.from(el.form.elements).find(e =>
     (e.tagName === "BUTTON" || e.tagName === "INPUT") && e.type === "submit" && !e.matches(":disabled"));
   if (btn) btn.click();
   else HTMLFormElement.prototype.requestSubmit.call(el.form);
 } else {
   el.focus();
   for (const type of ["keydown", "keypress", "keyup"]) {
     el.dispatchEvent(new KeyboardEvent(type, {key:"Enter", code:"Enter", keyCode:13, which:13, bubbles:true, cancelable:true}));
   }
 }
 return "ok";
})(`+string(args)+`)`))
	if err != nil {
		return errors.New("submit failed")
	}
	if result != "ok" {
		return ErrFillAborted
	}
	return nil
}

// CurrentURL returns the live tab's URL. It can differ from the last
// captured Page after a script redirect or when the UI shows a cached page.
func (b *Browser) CurrentURL(ctx context.Context) (string, error) {
	if a := b.active(); a != b {
		return a.CurrentURL(ctx)
	}
	runCtx, cancel := b.opCtx(ctx, 5*time.Second)
	defer cancel()
	return chromedp.Run(runCtx, chromedp.Location())
}

// opCtx derives a context bound to the tab that also honors ctx.
func (b *Browser) opCtx(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc) {
	runCtx, cancel := context.WithTimeout(b.tab, timeout)
	stop := context.AfterFunc(ctx, cancel)
	return runCtx, func() { stop(); cancel() }
}

// redact makes sure a secret cannot leak through an error message.
func redact(err error, secret string) error {
	if err == nil || secret == "" {
		return err
	}
	msg := err.Error()
	out := strings.ReplaceAll(msg, secret, "***")
	if out == msg {
		return err
	}
	return fmt.Errorf("%s", out)
}

// Activate clicks a control or selects an option in the scanned document.
func (b *Browser) Activate(ctx context.Context, f Field, option *string) error {
	if a := b.active(); a != b {
		return a.Activate(ctx, f, option)
	}
	runCtx, cancel := b.opCtx(ctx, 10*time.Second)
	defer cancel()
	args, _ := json.Marshal([]any{f.Origin, f.Doc, f.Selector, option})
	b.private.Store(true)
	priorURL, _ := chromedp.Run(runCtx, chromedp.Location())
	b.nav.markActionURL(priorURL)
	b.noteAction()
	result, err := chromedp.Run(runCtx, chromedp.Evaluate[string](`((a) => {
 const [origin, doc, sel, value] = a;
 if (!doc || location.origin !== origin || window.__boboDoc !== doc) return "stale";
 const el = document.querySelector(sel);
 if (!el || el.matches(":disabled")) return "stale";
 if (value !== null) {
   if (el.tagName !== "SELECT") return "stale";
   const opt = Array.from(el.options).find(o => o.value === value && !o.disabled && !(o.parentElement.tagName === "OPTGROUP" && o.parentElement.disabled));
   if (!opt) return "stale";
   if (el.multiple) opt.selected = !opt.selected; else el.value = value;
   el.dispatchEvent(new Event("input", {bubbles:true}));
   el.dispatchEvent(new Event("change", {bubbles:true}));
 } else { el.click(); }
 return "ok";
})(`+string(args)+`)`))
	if err != nil {
		return errors.New("control action failed")
	}
	if result != "ok" {
		return ErrFillAborted
	}
	return nil
}
