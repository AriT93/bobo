package ui

import (
	"os"
	"strings"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/export"
	"git.turetzky.org/ari/bobo/internal/forge"
	"git.turetzky.org/ari/bobo/internal/reader"
	resumestore "git.turetzky.org/ari/bobo/internal/resume"
)

func (m Model) cmdToggleLive() (tea.Model, tea.Cmd) {
	return m, m.toggleLive()
}

func (m Model) cmdStepPRCommit(delta int) (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.page != nil {
		nav := m.cur.page.Doc.Meta
		if len(nav.Commits) > 0 {
			idx := nav.CommitIndex
			if idx < 0 {
				if delta > 0 {
					idx = 0
				} else {
					m.setStatus("first page", false)
					return m, nil
				}
			} else {
				idx += delta
			}
			if idx >= len(nav.Commits) {
				m.setStatus("last commit", false)
				return m, nil
			}
			if idx < 0 {
				if nav.OverviewURL != "" {
					return m, m.load(nav.OverviewURL, false)
				}
				m.setStatus("first page", false)
				return m, nil
			}
			return m, m.load(nav.Commits[idx].URL, false)
		}
	}
	return m, nil
}

func (m Model) cmdPickPRCommit() (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.page != nil && len(m.cur.page.Doc.Meta.Commits) > 0 {
		return m, m.startInput(inputFollow, "commit: ", "")
	}
	return m, nil
}

func (m Model) cmdQuit() (tea.Model, tea.Cmd) {
	m.stopStdin()
	if m.cancel != nil {
		m.cancel()
	}
	if m.cmdRun != nil {
		m.cmdRun.cancel()
	}
	m.savePosition()
	m.img.deleteAll()
	if !m.cfg.Private && m.cfg.ResumeDir != "" && m.cfg.ResumeID != "" {
		_ = resumestore.New(m.cfg.ResumeDir).Delete(m.cfg.ResumeID)
	}
	return m, tea.Quit
}

func (m Model) cmdShowPageInfo() (tea.Model, tea.Cmd) {
	m.openInfo()
	return m, nil
}

func (m Model) cmdToggleFeedRead() (tea.Model, tea.Cmd) {
	if m.feedPage {
		idx := m.selected - 1
		if idx < 0 {
			idx = 0
		}
		if idx < len(m.feedItems) {
			err := m.markFeedEntry(idx, !m.feedItems[idx].Read)
			if err != nil {
				m.setStatus("feeds: "+err.Error(), true)
			} else {
				m.renderFeeds("all", false, 0)
			}
		}
	}
	return m, nil
}

func (m Model) cmdConfirmReadAllFeeds() (tea.Model, tea.Cmd) {
	if m.feedPage {
		m.feedConfirm = true
		m.setStatus("mark all shown entries read? y/n", false)
	}
	return m, nil
}

func (m Model) cmdSubscribeCurrentFeed() (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.feedSource != nil {
		err := m.subscribeFeed(*m.cur.feedSource)
		if err != nil {
			m.setStatus("subscribe: "+err.Error(), true)
		} else {
			m.setStatus("subscribed to "+m.cur.feedSource.URL, false)
		}
	}
	return m, nil
}

func (m Model) cmdBookmarkPage() (tea.Model, tea.Cmd) {
	m.toggleBookmark()
	return m, nil
}

func (m Model) cmdShowGitChanges() (tea.Model, tea.Cmd) {
	return m, m.changesView()
}

func (m Model) cmdToggleDiffLayout() (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff {
		if m.textWidth() < 140 {
			m.setStatus("split view needs at least 140 columns", false)
		} else {
			m.diffUnified = !m.diffUnified
			y := m.vp.YOffset()
			m.rerender()
			m.refresh()
			m.vp.SetYOffset(y)
			if m.diffUnified {
				m.setStatus("unified diff view", false)
			} else {
				m.setStatus("split diff view", false)
			}
		}
	}
	return m, nil
}

func (m Model) cmdToggleDiffWhitespace() (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff {
		m.diffHideWhitespace = !m.diffHideWhitespace
		y := m.vp.YOffset()
		m.rerender()
		m.refresh()
		m.vp.SetYOffset(y)
		if m.diffHideWhitespace {
			m.setStatus("whitespace-only changes hidden", false)
		} else {
			m.setStatus("whitespace-only changes shown", false)
		}
	}
	return m, nil
}

func (m Model) cmdShowKeyHelp() (tea.Model, tea.Cmd) {
	m.saveOverlayY()
	m.showHelp = true
	m.refresh()
	m.vp.GotoTop()
	return m, nil
}

func (m Model) cmdCancelView() (tea.Model, tea.Cmd) {
	if len(m.tabs) > 1 && m.cur == nil && !m.loading {
		return m, m.closeTab()
	} else if m.loading {
		m.cancelPending()
		m.setStatus("cancelled", false)
	} else if m.watch != nil {
		wasLive := m.watch.live
		m.stopWatch()
		if wasLive {
			m.setStatus("live stopped", false)
		} else {
			m.setStatus("stopped waiting for sign-in", false)
		}
	}
	m.selected = 0
	m.refresh()
	return m, nil
}

func (m Model) cmdScrollDown() (tea.Model, tea.Cmd) {
	m.vp.ScrollDown(1)
	return m, nil
}

func (m Model) cmdScrollUp() (tea.Model, tea.Cmd) {
	m.vp.ScrollUp(1)
	return m, nil
}

func (m Model) cmdPageDown() (tea.Model, tea.Cmd) {
	m.vp.PageDown()
	return m, nil
}

func (m Model) cmdPageUp() (tea.Model, tea.Cmd) {
	m.vp.PageUp()
	return m, nil
}

func (m Model) cmdHalfPageDown() (tea.Model, tea.Cmd) {
	m.vp.HalfPageDown()
	return m, nil
}

func (m Model) cmdHalfPageUp() (tea.Model, tea.Cmd) {
	m.vp.HalfPageUp()
	return m, nil
}

func (m Model) cmdViewportTop() (tea.Model, tea.Cmd) {
	m.vp.GotoTop()
	return m, nil
}

func (m Model) cmdViewportBottom() (tea.Model, tea.Cmd) {
	m.vp.GotoBottom()
	return m, nil
}

func (m Model) cmdOpenAddress() (tea.Model, tea.Cmd) {
	m.compl = m.newCompletion()
	return m, m.startInput(inputOpen, "open: ", "")
}

func (m Model) cmdEditAddress() (tea.Model, tea.Cmd) {
	cur := ""
	if m.cur != nil {
		cur = m.cur.url
	}
	m.compl = m.newCompletion()
	return m, m.startInput(inputOpen, "open: ", cur)
}

func (m Model) cmdNavigateBack() (tea.Model, tea.Cmd) {
	if m.refsPage != nil {
		m.refsPage = nil
		m.rerender()
		m.setStatus("references closed", false)
		return m, nil
	}
	m.goBack()
	return m, nil
}

func (m Model) cmdNavigateForward() (tea.Model, tea.Cmd) {
	m.goForward()
	return m, nil
}

func (m Model) cmdVisibleBrowserLogin() (tea.Model, tea.Cmd) {
	return m, m.startVisibleLogin()
}

func (m Model) cmdRefreshPage() (tea.Model, tea.Cmd) {
	if m.feedPage || (m.cur != nil && strings.HasPrefix(m.cur.url, "feeds:")) {
		filter := ""
		if m.cur != nil && strings.HasPrefix(m.cur.url, "feeds:") {
			filter = strings.TrimPrefix(m.cur.url, "feeds:")
		}
		return m, m.loadFeeds(filter, true, false, m.vp.YOffset())
	}
	if m.cfg.Cache.Offline {
		m.setStatus("reload unavailable in offline mode", true)
		return m, nil
	}
	if m.cur != nil {
		return m, m.load(m.cur.url, true)
	}
	return m, nil
}

func (m Model) cmdOpenArchive() (tea.Model, tea.Cmd) {
	return m, m.openArchive()
}

func (m Model) cmdToggleSourceView() (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.served {
		m.cur.servedView = !m.cur.servedView
		m.cur.source = true
		m.rerender()
		m.refresh()
		m.vp.GotoTop()
	} else {
		m.toggleSource()
	}
	return m, nil
}

func (m Model) cmdOpenServedSource() (tea.Model, tea.Cmd) {
	if m.cur != nil {
		return m, m.load("view-source:"+m.cur.url, false)
	}
	return m, nil
}

func (m Model) cmdSavePageSource() (tea.Model, tea.Cmd) {
	return m, m.startSaveSource()
}

func (m Model) cmdTogglePageView() (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.feedSource != nil {
		m.toggleFeedRaw()
		return m, nil
	}
	if m.cur != nil && m.cur.page != nil && m.cur.page.Doc.Kind == docs.PDF && m.cur.snapshot.source == "" {
		return m, m.togglePDFLayout()
	}
	if m.cur != nil {
		forgeURL := m.cur.url
		if _, ok := forge.ParseURL(forgeURL); !ok && m.cur.requested != "" {
			forgeURL = m.cur.requested
		}
		if target, ok := toggleForgeURL(forgeURL); ok {
			return m, m.load(target, false)
		}
		if m.cur.rule.Extraction.Select != nil {
			m.setStatus("showing the site rule’s selection", false)
			return m, nil
		}
		if m.cur.mode == reader.Reader {
			m.cur.mode = reader.Page
		} else {
			m.cur.mode = reader.Reader
		}
		if m.cur.page == nil || m.cur.page.Doc.Kind == docs.HTML {
			m.mode = m.cur.mode // the source view of a document is not a page-view preference
		}
		m.selected = 0
		m.rerender()
		m.vp.GotoTop()
		if m.cur.res.DocType != docs.HTML {
			if m.cur.res.Mode == reader.Page {
				m.setStatus("source view", false)
			} else {
				m.setStatus("formatted view", false)
			}
		} else if m.cur.res.Mode != m.cur.mode {
			m.setStatus("no article found; showing page view", false)
		} else {
			m.setStatus(m.cur.mode.String()+" view", false)
		}
	}
	return m, nil
}

func (m Model) cmdExportOrg() (tea.Model, tea.Cmd) {
	if m.cur == nil {
		m.setStatus("no page to export", true)
		return m, nil
	}
	content := m.orgContent()
	dir := firstSet(m.cfg.ExportDir, os.Getenv("BOBO_EXPORT_DIR"))
	tabID := m.currentTabID()
	return m, func() tea.Msg { path, err := export.SaveOrg(dir, content); return exportedMsg{tabID, path, err} }
}

func (m Model) cmdExportOrgAndOpen() (tea.Model, tea.Cmd) {
	client := ClientArgv(firstSet(m.cfg.EmacsClient, os.Getenv("BOBO_EMACSCLIENT")))
	if len(client) == 0 {
		m.setStatus("set BOBO_EMACSCLIENT to your emacsclient command, e.g. emacsclient, then press C", true)
		return m, nil
	}
	if m.cur == nil {
		m.setStatus("no page to export", true)
		return m, nil
	}
	content := m.orgContent()
	dir := firstSet(m.cfg.ExportDir, os.Getenv("BOBO_EXPORT_DIR"))
	run := m.cfg.RunClient
	tabID := m.currentTabID()
	return m, func() tea.Msg {
		path, err := export.SaveOrg(dir, content)
		if err != nil {
			return exportedMsg{tabID, path, err}
		}
		return capturedMsg{tabID, path, Capture(run, client, path)}
	}
}

func (m Model) cmdSelectNextLink() (tea.Model, tea.Cmd) {
	m.selectLink(1)
	return m, nil
}

func (m Model) cmdSelectPreviousLink() (tea.Model, tea.Cmd) {
	m.selectLink(-1)
	return m, nil
}

func (m Model) cmdOpenSelectedLink() (tea.Model, tea.Cmd) {
	if m.selected > 0 {
		return m, m.openLink(m.cur.res.Links[m.selected-1])
	}
	return m, nil
}

func (m Model) cmdFollowLink(initial string) (tea.Model, tea.Cmd) {
	return m, m.startInput(inputFollow, "follow: ", initial)
}

func (m Model) cmdFilterDiffFiles() (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff {
		return m, m.startInput(inputDiffFiles, "file: ", "")
	}
	return m, nil
}

func (m Model) cmdPasswordManagerLogin() (tea.Model, tea.Cmd) {
	return m, m.startLogin()
}

func (m Model) cmdSwitchPopup() (tea.Model, tea.Cmd) {
	return m, m.togglePopup()
}

func (m Model) cmdQueueTour() (tea.Model, tea.Cmd) {
	return m, m.startTour()
}

func (m Model) cmdNextTour() (tea.Model, tea.Cmd) {
	return m, m.tourNext()
}

func (m Model) cmdOpenExternal() (tea.Model, tea.Cmd) {
	return m, m.openTarget()
}

func (m Model) cmdReviewPR() (tea.Model, tea.Cmd) {
	return m, m.reviewHandoff()
}

func (m Model) cmdCopyLink() (tea.Model, tea.Cmd) {
	if u := m.yankTarget(); u != "" {
		m.setStatus(m.copyStatus(u))
		return m, tea.SetClipboard(u)
	}
	return m, nil
}

func (m Model) cmdOpenFind() (tea.Model, tea.Cmd) {
	return m, m.startInput(inputFind, "/", "")
}

func (m Model) cmdNextMatch() (tea.Model, tea.Cmd) {
	m.findNext(1, false)
	return m, nil
}

func (m Model) cmdPreviousMatch() (tea.Model, tea.Cmd) {
	m.findNext(-1, false)
	return m, nil
}

func (m Model) cmdNewTab() (tea.Model, tea.Cmd) {
	return m, m.newTab("")
}

func (m Model) cmdNextTab() (tea.Model, tea.Cmd) {
	if len(m.tabs) > 1 {
		return m, m.switchTab((m.activeTab + 1) % len(m.tabs))
	}
	return m, nil
}

func (m Model) cmdPreviousTab() (tea.Model, tea.Cmd) {
	if len(m.tabs) > 1 {
		return m, m.switchTab((m.activeTab + len(m.tabs) - 1) % len(m.tabs))
	}
	return m, nil
}

func (m Model) cmdReopenTab() (tea.Model, tea.Cmd) {
	if len(m.closedTabs) > 0 {
		t := m.closedTabs[len(m.closedTabs)-1]
		m.closedTabs = m.closedTabs[:len(m.closedTabs)-1]
		m.saveTab()
		m.tabs = append(m.tabs, t)
		i := len(m.tabs) - 1
		m.restoreTab(i)
		m.saveResume(0, nil)
		if m.tabs[i].loader == nil && m.cur != nil && m.rootLoader != nil {
			return m, m.navigate(m.cur.url, true, false)
		}
		return m, nil
	}
	return m, nil
}

func (m Model) cmdBackgroundTab() (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.res != nil && m.selected > 0 && m.selected <= len(m.cur.res.Links) {
		return m, m.newBackgroundTab(m.cur.res.Links[m.selected-1].URL)
	}
	return m, nil
}

func (m Model) cmdSelectTab(index int) (tea.Model, tea.Cmd) {
	if index >= 1 && index <= len(m.tabs) {
		return m, m.switchTab(index - 1)
	}
	return m, nil
}

func (m Model) cmdNextDiffHunk() (tea.Model, tea.Cmd) {
	return m.jumpToDiff(nextPage, diffHunk)
}

func (m Model) cmdPreviousDiffHunk() (tea.Model, tea.Cmd) {
	return m.jumpToDiff(previousPage, diffHunk)
}

func (m Model) jumpToDiff(direction pageDirection, target diffTarget) (tea.Model, tea.Cmd) {
	if m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff {
		m.jumpDiff(direction, target)
	}
	return m, nil
}
