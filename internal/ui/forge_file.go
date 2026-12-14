package ui

import (
	"context"
	"net/url"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/forge"
	"git.turetzky.org/bobo/bobo/internal/siterules"
)

func (m *Model) changesView() tea.Cmd {
	if m.cur == nil {
		m.setStatus("no changes view for this page", false)
		return nil
	}
	if r, ok := m.currentForgeRef(); ok && r.Kind == forge.KindFile {
		return m.forgeFileHistory(r)
	}
	if u, err := url.Parse(m.cur.url); err == nil && u.Scheme == "file" {
		return m.localGitURL(false)
	}
	m.setStatus("no changes view for this page", false)
	return nil
}

func (m *Model) currentForgeRef() (forge.Ref, bool) {
	if m.cur == nil {
		return forge.Ref{}, false
	}
	if r, ok := forge.ParseURL(m.cur.url); ok {
		return r, true
	}
	if m.cur.requested != "" {
		return forge.ParseURL(m.cur.requested)
	}
	return forge.Ref{}, false
}

func (m *Model) forgeFileHistory(r forge.Ref) tea.Cmd {
	if m.cancel != nil {
		m.cancel()
	}
	m.stopWatch()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.seq++
	seq, tabID := m.seq, m.currentTabID()
	m.loading = true
	m.loadingTo = "file history"
	m.setStatus("loading file history…", false)
	cfg, mode, raw := m.cfg.Forge, m.mode, m.cur.url
	if requested := m.cur.requested; requested != "" {
		if _, ok := forge.ParseURL(raw); !ok {
			raw = requested
		}
	}
	client := m.cfg.ForgeClient
	return func() tea.Msg {
		if client == nil {
			var err error
			client, err = forge.For(ctx, r.Host, cfg)
			if err != nil {
				return loadedMsg{tabID: tabID, seq: seq, err: err, target: raw}
			}
		}
		commits, err := client.FileCommits(ctx, r)
		if err != nil {
			return loadedMsg{tabID: tabID, seq: seq, err: err, target: raw}
		}
		page := forge.FileHistoryDocument(raw+"#bobo-history", r, commits, client)
		entry, err := siteEntry(page, mode, siterules.Rule{})
		return loadedMsg{tabID: tabID, seq: seq, entry: entry, err: err, target: raw}
	}
}
