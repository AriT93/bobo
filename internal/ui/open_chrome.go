package ui

import (
	"errors"
	"net/url"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

type openChromeMsg struct {
	id     uint64
	url    string
	loader Loader
	err    error
}

func (m Model) cmdOpenChrome() (tea.Model, tea.Cmd) {
	if m.cfg.EngineName == "chrome" || m.currentEngineName() == "chrome" {
		m.setStatus("this page is in Chrome already", false)
		return m, nil
	}
	if m.cfg.Cache.Offline {
		m.setStatus("cannot open in Chrome while offline", true)
		return m, nil
	}
	if m.cur == nil {
		m.setStatus("no page to open in Chrome", true)
		return m, nil
	}
	u, err := url.Parse(m.cur.url)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		m.setStatus("only HTTP and HTTPS pages can open in Chrome", true)
		return m, nil
	}
	if m.cfg.OpenChrome == nil {
		m.setStatus("Chrome is unavailable", true)
		return m, nil
	}
	m.nextTabID++
	id, target, open := m.nextTabID, m.cur.url, m.cfg.OpenChrome
	m.setStatus("opening in Chrome…", false)
	return m, func() tea.Msg {
		loader, err := open(id)
		if err == nil && loader == nil {
			err = errors.New("Chrome returned no session")
		}
		return openChromeMsg{id: id, url: target, loader: loader, err: err}
	}
}

func (m *Model) receiveOpenChrome(msg openChromeMsg) tea.Cmd {
	if msg.err != nil {
		m.setStatus("Chrome: "+msg.err.Error(), true)
		return nil
	}
	m.saveTab()
	input := textinput.New()
	input.Prompt = ""
	m.tabs = append(m.tabs, tabState{id: msg.id, engine: "chrome", chromeNotice: m.cfg.ChromeProfileNotice, directChrome: true, loader: msg.loader, mode: m.cfg.Mode, input: input})
	m.tabClock++
	m.tabs[len(m.tabs)-1].used = m.tabClock
	m.restoreTab(len(m.tabs) - 1)
	return m.load(msg.url, false)
}

func (m Model) currentEngineName() string {
	if m.activeTab >= 0 && m.activeTab < len(m.tabs) && m.tabs[m.activeTab].engine != "" {
		return m.tabs[m.activeTab].engine
	}
	return m.cfg.EngineName
}

func (m Model) chromeKeyHint() string {
	for _, b := range m.keyMapping().DisplayBindings(modeReading) {
		if b.Command == "page.open-chrome" {
			return strings.Join(b.Keys, " ")
		}
	}
	return "page.open-chrome"
}
