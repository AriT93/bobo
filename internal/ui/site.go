package ui

import (
	"context"
	"errors"
	"fmt"
	"time"

	"git.turetzky.org/bobo/bobo/internal/browser"
	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/reader"
	"git.turetzky.org/bobo/bobo/internal/siterules"
)

func (l BrowserLoader) loadSite(ctx context.Context, url string, settle *time.Duration, waitFor string) (*browser.Page, error) {
	window := l.Settle
	if settle != nil {
		window = *settle
	}
	return l.B.LoadWaitFor(ctx, url, l.Timeout, window, waitFor)
}

// loadWithSiteRule loads url with the rule's settle and wait_for. fresh
// (R) bypasses Chromium's own caches as well.
func loadWithSiteRule(ctx context.Context, loader Loader, url string, rule siterules.Rule, fresh bool) (*browser.Page, error) {
	if l, ok := loader.(BrowserLoader); ok && fresh {
		window := l.Settle
		if rule.Settle != nil {
			window = *rule.Settle
		}
		page, err := l.B.LoadFresh(ctx, url, l.Timeout, window, rule.WaitFor)
		if errors.Is(err, browser.ErrBadSelector) && rule.WaitFor != "" {
			return nil, fmt.Errorf("site rule %q wait_for: %w", rule.ID, err)
		}
		return page, err
	}
	if rule.Settle != nil || rule.WaitFor != "" {
		if l, ok := loader.(interface {
			loadSite(context.Context, string, *time.Duration, string) (*browser.Page, error)
		}); ok {
			page, err := l.loadSite(ctx, url, rule.Settle, rule.WaitFor)
			if errors.Is(err, browser.ErrBadSelector) {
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
func siteEntry(page *browser.Page, mode reader.Mode, rule siterules.Rule) (*entry, error) {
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

func (s siteSnapshot) entry(page *browser.Page, mode reader.Mode) (*entry, error) {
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
