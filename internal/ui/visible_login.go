package ui

import (
	"context"
	"net/url"

	tea "charm.land/bubbletea/v2"
)

type visibleLoginMsg struct {
	tabID  uint64
	url    string
	err    error
	report string
}

func (m *Model) startVisibleLogin() tea.Cmd {
	if m.cfg.VisibleLoginError != nil {
		m.setStatus(m.cfg.VisibleLoginError.Error(), true)
		return nil
	}
	signIn := m.cfg.VisibleLogin
	if signIn == nil {
		m.setStatus("visible sign-in is unavailable", true)
		return nil
	}
	if m.authReq != nil {
		m.setStatus("finish or cancel the current sign-in first", true)
		return nil
	}
	if m.cur == nil {
		m.setStatus("open a web page before signing in", true)
		return nil
	}
	target := m.cur.url
	u, err := url.Parse(target)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || m.cur.snapshot.source != "" {
		m.setStatus("visible sign-in needs a live web page", true)
		return nil
	}

	m.cancelPending()
	m.loader, m.rootLoader = nil, nil
	for i := range m.tabs {
		m.tabs[i].loader, m.tabs[i].rootTarget = nil, false
	}
	for i := range m.closedTabs {
		m.closedTabs[i].loader, m.closedTabs[i].rootTarget = nil, false
	}
	m.signingIn = true
	tabID := m.currentTabID()
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	return func() tea.Msg {
		defer cancel()
		report, err := signIn(ctx, target)
		return visibleLoginMsg{tabID: tabID, url: target, err: err, report: report}
	}
}
