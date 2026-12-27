package boboengine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/engine/pagejs"
	"github.com/AriT93/bobo/internal/engineproc"
)

func (s *Session) FormFields(ctx context.Context) ([]engine.Field, error) {
	ctx, end := s.operation(ctx, 10*time.Second)
	defer end()
	if s.page == nil {
		return nil, nil
	}
	return s.fields(ctx, s.page)
}

func (s *Session) fields(ctx context.Context, p *engineproc.Page) ([]engine.Field, error) {
	if s.token == "" {
		var data [16]byte
		if _, err := rand.Read(data[:]); err != nil {
			return nil, err
		}
		s.token = hex.EncodeToString(data[:])
	}
	script := pagejs.FieldsWithToken(s.token)
	v, err := p.Eval(ctx, "bobo", script)
	if err != nil {
		return nil, err
	}
	var fields []engine.Field
	if err = json.Unmarshal([]byte(v.Text), &fields); err != nil {
		return nil, err
	}
	for i := range fields {
		fields[i].Doc = s.token
		fields[i].Origin = p.Origin
		if fields[i].IsPassword() {
			fields[i].Value = ""
		}
	}
	return append(fields, s.frameFields(ctx, p, script)...), nil
}

func (s *Session) frameFields(ctx context.Context, p *engineproc.Page, script string) []engine.Field {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	frames, err := p.Frames(ctx)
	if err != nil {
		return nil
	}
	type result struct {
		frame    ipc.FrameDoc
		controls []engine.Field
	}
	done := make(chan result, len(frames))
	for _, frame := range frames {
		go func() {
			v, err := p.FrameEval(ctx, frame.ID, script)
			var controls []engine.Field
			if err != nil || json.Unmarshal([]byte(v.Text), &controls) != nil {
				controls = nil
			}
			done <- result{frame, controls}
		}()
	}
	var fields []engine.Field
	for range frames {
		select {
		case <-ctx.Done():
			return orderedFrameFields(fields)
		case r := <-done:
			for _, f := range r.controls {
				if f.Type != "file" {
					continue
				}
				f.Frame, f.Origin, f.Doc = r.frame.ID, r.frame.Origin, s.token
				id := strings.TrimSuffix(strings.TrimPrefix(f.Selector, `[data-bobo-id="`), `"]`)
				f.Selector = fmt.Sprintf(`[data-bobo-id="frame-%d-%s"]`, r.frame.ID, id)
				f.Value = ""
				fields = append(fields, f)
			}
		}
	}
	return orderedFrameFields(fields)
}

func orderedFrameFields(fields []engine.Field) []engine.Field {
	sort.SliceStable(fields, func(i, j int) bool { return fields[i].Frame < fields[j].Frame })
	return fields
}

// File types are independent of the host's MIME database.
var uploadTypes = map[string]string{
	".txt": "text/plain", ".html": "text/html", ".htm": "text/html", ".css": "text/css",
	".js": "text/javascript", ".json": "application/json", ".csv": "text/csv",
	".xml": "application/xml", ".pdf": "application/pdf", ".zip": "application/zip",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".svg": "image/svg+xml", ".webp": "image/webp", ".avif": "image/avif",
	".mp3": "audio/mpeg", ".mp4": "video/mp4", ".webm": "video/webm",
}

func (s *Session) SetFiles(ctx context.Context, origin string, f engine.Field, files []*engine.Upload) error {
	ctx, end := s.operation(ctx, 30*time.Second)
	defer end()
	if err := engine.CheckFiles(origin, f, files); err != nil {
		return err
	}
	if s.page == nil || f.Doc != s.token || f.Frame == 0 && origin != s.page.Origin {
		return engine.ErrFillAborted
	}
	selector := f.Selector
	if f.Frame != 0 {
		selector = strings.Replace(selector, fmt.Sprintf("frame-%d-", f.Frame), "", 1)
	}
	a := ipc.Files{Document: f.Frame, Origin: origin, Selector: selector}
	var readers []io.Reader
	for _, u := range files {
		kind := uploadTypes[strings.ToLower(filepath.Ext(u.Name()))]
		a.Files = append(a.Files, ipc.File{Name: u.Name(), Size: u.Size(), Type: kind, Modified: u.Modified()})
		readers = append(readers, u.Reader())
	}
	s.private.Store(true)
	err := s.page.SetFiles(ctx, a, io.MultiReader(readers...))
	var e *ipc.Error
	if errors.As(err, &e) && e.Code == ipc.CodeTooLarge {
		return engine.ErrTooLarge
	}
	if errors.As(err, &e) && e.Code == ipc.CodeUnreadable {
		return engine.ErrUnreadable
	}
	if err != nil {
		return engine.ErrFillAborted
	}
	return nil
}

func (s *Session) FillField(ctx context.Context, origin string, f engine.Field, text string) error {
	return s.control(ctx, origin, f, pagejs.Fill+"(...", text)
}

// Submit sends the form and opens the answer. Capture and Snapshot wait until
// that page has settled.
func (s *Session) Submit(ctx context.Context, origin string, f engine.Field) error {
	if f.Frame != 0 {
		ctx, end := s.operation(ctx, 30*time.Second)
		defer end()
		if s.page == nil || f.Doc != s.token || origin != f.Origin || origin == "" {
			return engine.ErrFillAborted
		}
		sel := strings.Replace(f.Selector, fmt.Sprintf("frame-%d-", f.Frame), "", 1)
		args, _ := json.Marshal([]string{origin, f.Doc, sel})
		v, err := s.page.FrameEval(ctx, f.Frame, pagejs.Submit+string(args)+")")
		if err != nil || v.Text != "ok" {
			return engine.ErrFillAborted
		}
		return nil
	}
	if err := s.control(ctx, origin, f, pagejs.Submit); err != nil {
		return err
	}
	ctx, end := s.operation(ctx, 30*time.Second)
	defer end()
	if s.page == nil || s.token != f.Doc {
		return nil
	}
	n, err := s.page.Pending(ctx)
	if err == nil && n.ID != 0 {
		_, err = s.load(ctx, follow(n), openOnly, "", 0)
	}
	return err
}

func (s *Session) Activate(ctx context.Context, f engine.Field, option *string) error {
	return s.control(ctx, f.Origin, f, pagejs.Activate, option)
}

func (s *Session) control(ctx context.Context, origin string, f engine.Field, script string, extra ...any) error {
	ctx, end := s.operation(ctx, 10*time.Second)
	defer end()
	if s.page == nil || origin == "" || origin != s.page.Origin || origin != f.Origin || f.Doc == "" || f.Doc != s.token {
		return engine.ErrFillAborted
	}
	args, _ := json.Marshal(append([]any{origin, f.Doc, f.Selector}, extra...))
	s.private.Store(true)
	eval := s.page.Act
	if script == pagejs.Fill+"(..." {
		eval = s.page.Eval
	}
	v, err := eval(ctx, "bobo", script+string(args)+")")
	if err != nil || v.Text != "ok" {
		return engine.ErrFillAborted
	}
	return nil
}
