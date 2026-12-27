package boboengine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"time"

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
	return fields, nil
}

func (s *Session) FillField(ctx context.Context, origin string, f engine.Field, text string) error {
	return s.control(ctx, origin, f, pagejs.Fill+"(...", text)
}

// Submit sends the form and opens the answer. Capture and Snapshot wait until
// that page has settled.
func (s *Session) Submit(ctx context.Context, origin string, f engine.Field) error {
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
