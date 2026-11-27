package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
)

// Field describes one fillable control on the live page. It never carries
// the control's current value, so listing fields cannot leak a secret.
type Field struct {
	Form         int    `json:"form"`         // index of the owning <form>, -1 when outside any form
	Selector     string `json:"selector"`     // stable CSS selector, valid until the document is replaced
	Type         string `json:"type"`         // input type, lower case ("text", "password", ...)
	Name         string `json:"name"`         // name attribute
	ID           string `json:"id"`           // id attribute
	Label        string `json:"label"`        // associated label, aria-label or placeholder
	Autocomplete string `json:"autocomplete"` // autocomplete attribute, e.g. "username", "one-time-code"
	Visible      bool   `json:"visible"`      // rendered with a non-empty box
}

// IsPassword reports whether the field is a password input.
func (f Field) IsPassword() bool { return f.Type == "password" }

// listFieldsJS tags every fillable control with a data-bobo-id attribute
// (re-using an existing tag) and returns a description of each one. It
// deliberately never reads .value.
const listFieldsJS = `(() => {
  const skip = new Set(["hidden","submit","button","reset","image","file","checkbox","radio","range","color"]);
  const forms = Array.from(document.forms);
  let next = (window.__boboNext || 0);
  const out = [];
  for (const el of document.querySelectorAll("input, textarea")) {
    const type = (el.tagName === "TEXTAREA" ? "textarea" : (el.getAttribute("type") || "text")).toLowerCase();
    if (skip.has(type)) continue;
    if (!el.hasAttribute("data-bobo-id")) el.setAttribute("data-bobo-id", String(++next));
    const r = el.getBoundingClientRect();
    const cs = getComputedStyle(el);
    const visible = r.width > 0 && r.height > 0 && cs.visibility !== "hidden" && cs.display !== "none";
    let label = "";
    if (el.labels && el.labels.length) label = el.labels[0].textContent;
    if (!label) label = el.getAttribute("aria-label") || el.getAttribute("placeholder") || "";
    out.push({
      form: el.form ? forms.indexOf(el.form) : -1,
      selector: '[data-bobo-id="' + el.getAttribute("data-bobo-id") + '"]',
      type: type,
      name: el.getAttribute("name") || "",
      id: el.id || "",
      label: label.replace(/\s+/g, " ").trim().slice(0, 80),
      autocomplete: (el.getAttribute("autocomplete") || "").toLowerCase(),
      visible: visible,
    });
  }
  window.__boboNext = next;
  return JSON.stringify(out);
})()`

// FormFields lists the fillable controls on the current page.
func (b *Browser) FormFields(ctx context.Context) ([]Field, error) {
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

// FillField focuses the control, replaces its content, and types text with
// CDP Input.insertText so framework listeners (React, Vue, ...) see a real
// input event. text is never included in returned errors.
func (b *Browser) FillField(ctx context.Context, selector, text string) error {
	runCtx, cancel := b.opCtx(ctx, 10*time.Second)
	defer cancel()
	err := chromedp.Do(runCtx,
		chromedp.Focus(selector),
		// Select any existing content so insertText replaces it.
		chromedp.Evaluate[chromedp.Void](`(() => { const e = document.activeElement; if (e && e.select) e.select(); })()`),
		chromedp.Func(func(ctx context.Context, t *chromedp.Target) error {
			if text == "" {
				_, err := cdp.Call(ctx, t, input.DispatchKeyEvent, input.DispatchKeyEventParams{Type: input.DispatchKeyEventTypeKeyDown, Key: "Delete", Code: "Delete"})
				return err
			}
			_, err := cdp.Call(ctx, t, input.InsertText, input.InsertTextParams{Text: text})
			return err
		}),
	)
	if err != nil {
		return fmt.Errorf("fill %s: %w", selector, redact(err, text))
	}
	return nil
}

// Submit submits the form that owns the control selected by selector. It
// clicks the form's submit button when there is one, otherwise it presses
// Enter in the control. A control outside any form gets Enter as well.
func (b *Browser) Submit(ctx context.Context, selector string) error {
	runCtx, cancel := b.opCtx(ctx, 10*time.Second)
	defer cancel()
	// Tag the submit button, if any, so the click is a real mouse event.
	tagged, err := chromedp.Run(runCtx, chromedp.Evaluate[bool](fmt.Sprintf(`(() => {
	  const el = document.querySelector(%q);
	  if (!el || !el.form) return false;
	  const btn = el.form.querySelector('button[type=submit], input[type=submit], button:not([type])');
	  if (!btn) return false;
	  btn.setAttribute("data-bobo-submit", "1");
	  return true;
	})()`, selector)))
	if err != nil {
		return fmt.Errorf("submit: %w", err)
	}
	if tagged {
		defer chromedp.Do(b.tab, chromedp.Evaluate[chromedp.Void](`document.querySelectorAll("[data-bobo-submit]").forEach(e => e.removeAttribute("data-bobo-submit"))`))
		if err := chromedp.Do(runCtx, chromedp.Click(`[data-bobo-submit]`)); err != nil {
			return fmt.Errorf("submit: click: %w", err)
		}
		return nil
	}
	err = chromedp.Do(runCtx,
		chromedp.Focus(selector),
		chromedp.KeyEvent("\r"),
	)
	if err != nil {
		return fmt.Errorf("submit: %w", err)
	}
	return nil
}

// CurrentURL returns the live tab's URL. It can differ from the last
// captured Page after a script redirect or when the UI shows a cached page.
func (b *Browser) CurrentURL(ctx context.Context) (string, error) {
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
