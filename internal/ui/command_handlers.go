package ui

import (
	"strconv"

	tea "charm.land/bubbletea/v2"
)

func uiCommandHandlers() map[string]commandHandler {
	return map[string]commandHandler{
		"tab.new":                    simpleCommand(Model.cmdNewTab),
		"tab.close":                  simpleCommand(Model.cmdCloseTab),
		"tab.reopen":                 simpleCommand(Model.cmdReopenTab),
		"tab.next":                   simpleCommand(Model.cmdNextTab),
		"tab.previous":               simpleCommand(Model.cmdPreviousTab),
		"tab.select":                 numberedCommand(Model.cmdSelectTab),
		"tab.background":             Model.cmdOpenBackgroundLink,
		"tab.popup-switch":           simpleCommand(Model.cmdSwitchPopup),
		"nav.open":                   simpleCommand(Model.cmdOpenAddress),
		"nav.open-current":           simpleCommand(Model.cmdEditAddress),
		"nav.home":                   simpleCommand(Model.cmdHome),
		"nav.back":                   simpleCommand(Model.cmdNavigateBack),
		"nav.forward":                simpleCommand(Model.cmdNavigateForward),
		"nav.top":                    Model.cmdTop,
		"nav.bottom":                 Model.cmdBottom,
		"nav.next-page":              Model.cmdNextPage,
		"nav.previous-page":          Model.cmdPreviousPage,
		"view.scroll-down":           Model.cmdScrollViewDown,
		"view.scroll-up":             Model.cmdScrollViewUp,
		"view.page-down":             simpleCommand(Model.cmdPageDown),
		"view.page-up":               simpleCommand(Model.cmdPageUp),
		"view.half-down":             simpleCommand(Model.cmdHalfPageDown),
		"view.half-up":               simpleCommand(Model.cmdHalfPageUp),
		"view.width-more":            simpleCommand(Model.cmdWidenView),
		"view.width-less":            simpleCommand(Model.cmdNarrowView),
		"view.width-reset":           simpleCommand(Model.cmdResetWidth),
		"view.center":                simpleCommand(Model.cmdCenterView),
		"view.toggle":                simpleCommand(Model.cmdTogglePageView),
		"view.source-toggle":         simpleCommand(Model.cmdToggleSourceView),
		"view.source":                simpleCommand(Model.cmdOpenServedSource),
		"view.refresh":               simpleCommand(Model.cmdRefreshPage),
		"view.live":                  simpleCommand(Model.cmdToggleLive),
		"view.cancel":                simpleCommand(Model.cmdCancelView),
		"link.next":                  simpleCommand(Model.cmdSelectNextLink),
		"link.previous":              simpleCommand(Model.cmdSelectPreviousLink),
		"link.open":                  Model.cmdOpenLink,
		"link.follow":                numberedCommand(Model.cmdFollowLink),
		"link.copy":                  simpleCommand(Model.cmdCopyLink),
		"link.external":              simpleCommand(Model.cmdOpenExternal),
		"link.background":            Model.cmdOpenBackgroundLink,
		"find.open":                  simpleCommand(Model.cmdOpenFind),
		"find.next":                  Model.cmdFindNext,
		"find.previous":              Model.cmdFindPrevious,
		"org.export":                 simpleCommand(Model.cmdExportOrg),
		"org.export-open":            simpleCommand(Model.cmdExportOrgAndOpen),
		"org.protocol":               simpleCommand(Model.cmdCaptureOrgProtocol),
		"org.inbox":                  simpleCommand(Model.cmdAppendInbox),
		"tour.queue":                 simpleCommand(Model.cmdQueueTour),
		"tour.next":                  simpleCommand(Model.cmdNextTour),
		"git.history":                simpleCommand(Model.cmdGitHistory),
		"git.changes":                simpleCommand(Model.cmdShowGitChanges),
		"source.definition":          simpleCommand(Model.cmdSourceDefinition),
		"source.references":          simpleCommand(Model.cmdSourceReferences),
		"source.blame":               simpleCommand(Model.cmdSourceBlame),
		"diff.next-file":             simpleCommand(Model.cmdNextDiffFile),
		"diff.previous-file":         simpleCommand(Model.cmdPreviousDiffFile),
		"diff.next-hunk":             simpleCommand(Model.cmdNextDiffHunk),
		"diff.previous-hunk":         simpleCommand(Model.cmdPreviousDiffHunk),
		"diff.filter":                simpleCommand(Model.cmdFilterDiffFiles),
		"diff.layout":                simpleCommand(Model.cmdToggleDiffLayout),
		"diff.whitespace":            simpleCommand(Model.cmdToggleDiffWhitespace),
		"pr.next-commit":             simpleCommand(Model.cmdNextPRCommit),
		"pr.previous-commit":         simpleCommand(Model.cmdPreviousPRCommit),
		"pr.pick":                    simpleCommand(Model.cmdPickPRCommit),
		"pr.review":                  simpleCommand(Model.cmdReviewPR),
		"feed.read":                  simpleCommand(Model.cmdToggleFeedRead),
		"feed.read-all":              simpleCommand(Model.cmdConfirmReadAllFeeds),
		"feed.refresh":               simpleCommand(Model.cmdRefreshPage),
		"feed.raw":                   simpleCommand(Model.cmdTogglePageView),
		"page.info":                  simpleCommand(Model.cmdShowPageInfo),
		"page.feed-subscribe-source": simpleCommand(Model.cmdSubscribeCurrentFeed),
		"page.info-close":            simpleCommand(Model.cmdClosePageInfo),
		"page.feed-copy":             simpleCommand(Model.cmdCopyInfoFeed),
		"page.feed-add":              simpleCommand(Model.cmdAddInfoFeed),
		"page.feed-command":          simpleCommand(Model.cmdRunInfoFeedCommand),
		"visual.cursor":              simpleCommand(Model.cmdVisualCursor),
		"visual.select":              simpleCommand(Model.cmdSelectVisual),
		"visual.select-lines":        simpleCommand(Model.cmdSelectLines),
		"visual.exit":                Model.cmdExitVisualOrFollow,
		"visual.move-left":           simpleCommand(Model.cmdMoveVisualLeft),
		"visual.move-right":          simpleCommand(Model.cmdMoveVisualRight),
		"visual.move-up":             Model.cmdMoveUp,
		"visual.move-down":           Model.cmdMoveDown,
		"visual.word":                Model.cmdMoveWord,
		"visual.edge":                Model.cmdMoveToEdge,
		"visual.copy":                simpleCommand(Model.cmdCopyVisual),
		"visual.copy-org":            simpleCommand(Model.cmdCopyVisualOrg),
		"visual.copy-markdown":       simpleCommand(Model.cmdCopyVisualMarkdown),
		"archive.open":               simpleCommand(Model.cmdOpenArchive),
		"page.open-chrome":           simpleCommand(Model.cmdOpenChrome),
		"page.save-source":           simpleCommand(Model.cmdSavePageSource),
		"page.bookmark":              simpleCommand(Model.cmdBookmarkPage),
		"page.save":                  simpleCommand(Model.cmdSavePage),
		"page.obsidian":              simpleCommand(Model.cmdSaveObsidian),
		"selection.obsidian-inbox":   simpleCommand(Model.cmdAppendObsidianInbox),
		"selection.obsidian-daily":   simpleCommand(Model.cmdAppendObsidianDaily),
		"page.notion":                simpleCommand(Model.cmdSendPageNotion),
		"selection.notion":           simpleCommand(Model.cmdSendSelectionNotion),
		"page.pipe":                  simpleCommand(Model.cmdPipePage),
		"command.slot":               numberedCommand(Model.cmdRunSlot),
		"help.toggle":                Model.cmdToggleHelp,
		"app.quit":                   simpleCommand(Model.cmdQuit),
		"palette.open":               Model.cmdOpenPalette,
		"palette.open-all":           Model.cmdOpenAllPalette,
		"auth.password-manager":      simpleCommand(Model.cmdPasswordManagerLogin),
		"auth.visible-browser":       simpleCommand(Model.cmdVisibleBrowserLogin),
	}
}

func simpleCommand(run func(Model) (tea.Model, tea.Cmd)) commandHandler {
	return func(m Model, _ commandArgs) (tea.Model, tea.Cmd) { return run(m) }
}

func numberedCommand(run func(Model, int) (tea.Model, tea.Cmd)) commandHandler {
	return func(m Model, args commandArgs) (tea.Model, tea.Cmd) { return run(m, args.value) }
}

func (m Model) cmdCloseTab() (tea.Model, tea.Cmd)   { return m, m.closeTab() }
func (m Model) cmdHome() (tea.Model, tea.Cmd)       { return m, m.load(m.cfg.Home, false) }
func (m Model) cmdPipePage() (tea.Model, tea.Cmd)   { return m, m.startPipe() }
func (m Model) cmdGitHistory() (tea.Model, tea.Cmd) { return m, m.localGitURL(true) }

// page.save is reserved in the command registry and has no existing action.
func (m Model) cmdSavePage() (tea.Model, tea.Cmd) { return m, nil }

func (m Model) cmdOpenPalette(args commandArgs) (tea.Model, tea.Cmd) {
	return m, m.openPalette(args.mode)
}

func (m Model) cmdOpenAllPalette(args commandArgs) (tea.Model, tea.Cmd) {
	return m, m.openAllPalette(args.mode)
}

func (m Model) cmdToggleHelp(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeHelp && m.visual.active {
		return m.finishVisualMotion()
	}
	if m.showHelp {
		m.showHelp = false
		m.refresh()
		m.vp.SetYOffset(m.overlayY)
		return m, nil
	}
	return m.cmdShowKeyHelp()
}

func (m Model) cmdTop(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeVisual {
		m.visual.cursor = textPoint{}
		m.visual.pendingG = false
		m.refresh()
		return m, nil
	}
	return m.cmdViewportTop()
}

func (m Model) cmdBottom(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeVisual {
		return m.cmdVisualBottom()
	}
	return m.cmdViewportBottom()
}

func (m Model) cmdNextPage(args commandArgs) (tea.Model, tea.Cmd) {
	return m, m.followPage(nextPage, m.paginationOrigin(args))
}

func (m Model) cmdPreviousPage(args commandArgs) (tea.Model, tea.Cmd) {
	return m, m.followPage(previousPage, m.paginationOrigin(args))
}

func (m Model) paginationOrigin(args commandArgs) int {
	if args.pageOrigin != nil {
		return *args.pageOrigin
	}
	return m.vp.YOffset()
}

func (m Model) cmdNextDiffFile() (tea.Model, tea.Cmd) {
	return m.jumpToDiff(nextPage, diffFile)
}

func (m Model) cmdPreviousDiffFile() (tea.Model, tea.Cmd) {
	return m.jumpToDiff(previousPage, diffFile)
}

func (m Model) cmdNextPRCommit() (tea.Model, tea.Cmd)     { return m.cmdStepPRCommit(1) }
func (m Model) cmdPreviousPRCommit() (tea.Model, tea.Cmd) { return m.cmdStepPRCommit(-1) }

func (m Model) cmdSourceDefinition() (tea.Model, tea.Cmd) {
	m.ensureSourceCursor()
	return m, m.gotoDefinition()
}

func (m Model) cmdSourceReferences() (tea.Model, tea.Cmd) {
	m.ensureSourceCursor()
	return m, m.gotoReferences()
}

func (m Model) cmdSourceBlame() (tea.Model, tea.Cmd) { return m, m.blameCursor() }

func (m Model) cmdRunSlot(slot int) (tea.Model, tea.Cmd) {
	if slot == 0 {
		slot = 1
	}
	return m, m.runSlot(slot)
}

func (m Model) cmdOpenLink(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeFollow {
		return m.cmdOpenFollowMatch()
	}
	return m.cmdOpenSelectedLink()
}

func (m Model) cmdOpenBackgroundLink(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeFollow {
		return m.cmdFollowBackground()
	}
	return m.cmdBackgroundTab()
}

func (m Model) cmdScrollViewDown(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeHelp && m.visual.active {
		return m.cmdMoveVisualDown(0)
	}
	return m.cmdScrollDown()
}

func (m Model) cmdScrollViewUp(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeHelp && m.visual.active {
		return m.cmdMoveVisualUp()
	}
	return m.cmdScrollUp()
}

func (m Model) cmdFindNext(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeVisual {
		m.findNext(1, false)
		return m.finishVisualMotion()
	}
	return m.cmdNextMatch()
}

func (m Model) cmdFindPrevious(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeVisual {
		m.findNext(-1, false)
		return m.finishVisualMotion()
	}
	return m.cmdPreviousMatch()
}

func (m Model) cmdMoveUp(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeFollow {
		return m.cmdMoveFollowCursor(-1)
	}
	return m.cmdMoveVisualUp()
}

func (m Model) cmdMoveDown(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeFollow {
		return m.cmdMoveFollowCursor(1)
	}
	return m.cmdMoveVisualDown(args.value)
}

func (m Model) cmdMoveToEdge(args commandArgs) (tea.Model, tea.Cmd) {
	return m.cmdVisualEdge(args.value != 0)
}

func (m Model) cmdMoveWord(args commandArgs) (tea.Model, tea.Cmd) {
	return m.cmdVisualWord(wordMotion(args.value))
}

func (m Model) cmdExitVisualOrFollow(args commandArgs) (tea.Model, tea.Cmd) {
	if args.mode == modeFollow {
		return m.cmdCloseFollow()
	}
	return m.cmdExitVisual()
}

// The reserved zero-link binding has always been a no-op.
const disabledFollow = -1

func (m Model) cmdFollowLink(number int) (tea.Model, tea.Cmd) {
	if number < 0 {
		return m, nil
	}
	initial := ""
	if number > 0 {
		initial = strconv.Itoa(number)
	}
	return m, m.startInput(inputFollow, "follow: ", initial)
}
