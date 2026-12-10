package ui

import (
	"net/url"

	tea "charm.land/bubbletea/v2"
)

type visibleLoginMsg struct {
	tabID uint64
	url   string
	err   error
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
	m.loader = nil
	m.signingIn = true
	tabID := m.currentTabID()
	return func() tea.Msg { return visibleLoginMsg{tabID: tabID, url: target, err: signIn(target)} }
}
