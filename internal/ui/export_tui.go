package ui

import (
	"context"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/bobo/bobo/internal/export"
	"git.turetzky.org/bobo/bobo/internal/notion"
	"git.turetzky.org/bobo/bobo/internal/reader"
	"git.turetzky.org/bobo/bobo/internal/render"
)

func (m Model) cmdSaveObsidian() (tea.Model, tea.Cmd) {
	if m.cur == nil || m.cur.res == nil {
		m.setStatus("no page to save", true)
		return m, nil
	}
	if m.cfg.ObsidianVault == "" {
		m.setStatus("configure [obsidian] vault", true)
		return m, nil
	}
	folder := m.cfg.ObsidianFolder
	if folder == "" {
		folder = "Clippings"
	}
	folder = filepath.Clean(folder)
	if filepath.IsAbs(folder) || folder == ".." || strings.HasPrefix(folder, ".."+string(filepath.Separator)) {
		m.setStatus("folder must stay inside the Obsidian vault", true)
		return m, nil
	}
	tags := strings.FieldsFunc(m.cfg.ObsidianTags, func(r rune) bool { return r == ',' })
	content := export.Obsidian(m.cur.res, m.cur.url, time.Now(), export.ObsidianOptions{Tags: tags})
	path, err := export.SaveObsidian(filepath.Join(m.cfg.ObsidianVault, folder), export.ObsidianName(m.cur.res.Title, m.cur.url), content)
	if err != nil {
		m.setStatus("Obsidian: "+cleanText(err.Error(), 300), true)
		return m, nil
	}
	m.setStatus("saved "+cleanText(path, 300), false)
	switch m.cfg.ObsidianOpen {
	case "cli":
		vault, tabID := m.cfg.ObsidianVault, m.currentTabID()
		return m, func() tea.Msg {
			return obsidianMsg{tabID: tabID, action: "opened", path: path, err: OpenObsidianCLI(vault, path)}
		}
	case "uri":
		vaultName := filepath.Base(filepath.Clean(m.cfg.ObsidianVault))
		rel, _ := filepath.Rel(m.cfg.ObsidianVault, path)
		uri := "obsidian://open?" + strings.ReplaceAll(url.Values{"vault": {vaultName}, "file": {strings.TrimSuffix(filepath.ToSlash(rel), ".md")}}.Encode(), "+", "%20")
		return m, m.runOpener(uri)
	}
	return m, nil
}

func (m Model) cmdSendPageNotion() (tea.Model, tea.Cmd) {
	if m.cur == nil || m.cur.res == nil {
		m.setStatus("no page to send", true)
		return m, nil
	}
	return m.askNotion(m.cur.res.Title, m.cur.url, strings.Join(m.cur.res.MarkdownLines(), "\n"))
}
func (m Model) cmdSendSelectionNotion() (tea.Model, tea.Cmd) {
	if !m.requireSelection() {
		return m, nil
	}
	quote := m.selectionText()
	return m.askNotion(m.cur.res.Title, m.cur.url, quote)
}
func (m Model) askNotion(title, source, body string) (tea.Model, tea.Cmd) {
	if m.cfg.Private {
		m.setStatus("Notion sending unavailable in private mode", true)
		return m, nil
	}
	if m.cfg.NotionToken.Reveal() == "" {
		m.setStatus("set BOBO_NOTION_TOKEN to send to Notion", true)
		return m, nil
	}
	if m.cfg.NotionDataSource == "" {
		m.setStatus("set BOBO_NOTION_DATA_SOURCE to send to Notion", true)
		return m, nil
	}
	m.notionPending = true
	m.notionTitle, m.notionURL, m.notionBody = title, source, body
	m.startInput(inputConfirm, "send to Notion data source "+cleanText(m.cfg.NotionDataSource, 80)+"? y/n ", "")
	return m, nil
}

func (m *Model) sendNotion() tea.Cmd {
	res := &reader.Result{Title: m.notionTitle, Doc: &render.Doc{Plain: strings.Split(m.notionBody, "\n")}}
	request := export.Notion(res, m.notionURL, m.cfg.NotionDataSource, m.cfg.NotionTitleProp, m.cfg.NotionURLProp, 400000)
	body, err := request.JSON()
	if err != nil {
		return func() tea.Msg { return notionSendMsg{err: err} }
	}
	client := m.cfg.NotionClient
	if client == nil {
		client = notion.New(m.cfg.NotionToken)
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.notionCancel = cancel
	return func() tea.Msg {
		defer cancel()
		pageURL, err := client.Create(ctx, body)
		return notionSendMsg{url: pageURL, err: err}
	}
}
