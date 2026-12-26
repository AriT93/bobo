package ui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/reader"
	"github.com/AriT93/bobo/internal/siterules"
)

// loadWithSiteRule loads url with the rule's settle and wait_for. fresh
// (R) bypasses the engine's own caches as well.
func loadWithSiteRule(ctx context.Context, loader Loader, url string, rule siterules.Rule, fresh bool) (*engine.Page, error) {
	if l, ok := loader.(SessionLoader); ok && fresh {
		page, err := l.loadFresh(ctx, url, rule.Settle, rule.WaitFor)
		if errors.Is(err, engine.ErrBadSelector) && rule.WaitFor != "" {
			return nil, fmt.Errorf("site rule %q wait_for: %w", rule.ID, err)
		}
		return page, err
	}
	if rule.Settle != nil || rule.WaitFor != "" {
		if l, ok := loader.(interface {
			loadSite(context.Context, string, *time.Duration, string) (*engine.Page, error)
		}); ok {
			page, err := l.loadSite(ctx, url, rule.Settle, rule.WaitFor)
			if errors.Is(err, engine.ErrBadSelector) {
				return nil, fmt.Errorf("site rule %q wait_for: %w", rule.ID, err)
			}
			return page, err
		}
	}
	return loader.Load(ctx, url)
}

// siteEntry parses a loaded page with its site rule. Site rules apply to
// web pages only: a Markdown or Org document ignores the rule and opens
// formatted (r shows the source).
func siteEntry(page *engine.Page, mode reader.Mode, rule siterules.Rule) (*entry, error) {
	if page.Doc.Kind != docs.HTML {
		rule, mode = siterules.Rule{}, reader.Reader
	}
	parsed, err := reader.ParsePage(page.HTML, page.URL, page.Title, page.Doc, rule.Extraction)
	if err != nil {
		return nil, err
	}
	return &entry{url: page.URL, page: page, parsed: parsed, mode: rule.Mode(mode), rule: rule}, nil
}

// A form action or login captures the live document. Keep the current
// rule on the same URL, or match the resulting URL for extraction.
type siteSnapshot struct {
	current   *entry
	rules     siterules.Rules
	overrides siterules.Overrides
}

func (m *Model) siteSnapshot() siteSnapshot {
	s := siteSnapshot{rules: m.cfg.SiteRules, overrides: m.cfg.SiteOverrides}
	if m.cur != nil && m.cur.rule.ID != "" {
		current := *m.cur
		s.current = &current
	}
	return s
}

func (s siteSnapshot) entry(page *engine.Page, mode reader.Mode) (*entry, error) {
	if s.current != nil && page.URL == s.current.url {
		rule := s.current.rule
		rule.View = nil // keep the current view, including a manual toggle
		e, err := siteEntry(page, s.current.mode, rule)
		if err == nil {
			e.requested, e.snapshot = s.current.requested, s.current.snapshot
		}
		return e, err
	}
	return siteEntry(page, mode, s.rules.Match(page.URL).WithOverrides(s.overrides))
}
