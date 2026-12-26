package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/AriT93/bobo/internal/engine/pagejs"
)

// FormFields lists the fillable controls on the current page.
func (b *Browser) FormFields(ctx context.Context) ([]Field, error) {
	if a := b.active(); a != b {
		return a.FormFields(ctx)
	}
	runCtx, cancel := b.opCtx(ctx, 10*time.Second)
	defer cancel()
	raw, err := chromedp.Run(runCtx, chromedp.Evaluate[string](pagejs.ListFields))
	if err != nil {
		return nil, fmt.Errorf("list form fields: %w", err)
	}
	var fields []Field
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return nil, fmt.Errorf("decode form fields: %w", err)
	}
	return fields, nil
}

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
	res, err := chromedp.Run(runCtx, chromedp.Evaluate[string](pagejs.Fill+"("+strings.Join(args, ",")+")"))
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
	result, err := chromedp.Run(runCtx, chromedp.Evaluate[string](pagejs.Submit+string(args)+")"))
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
	result, err := chromedp.Run(runCtx, chromedp.Evaluate[string](pagejs.Activate+string(args)+")"))
	if err != nil {
		return errors.New("control action failed")
	}
	if result != "ok" {
		return ErrFillAborted
	}
	return nil
}
