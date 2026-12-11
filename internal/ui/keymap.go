package ui

import (
	"fmt"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/keymap"
)

const (
	modeReading = "reading"
	modeVisual  = "visual"
	modeFollow  = "follow"
	modeInfo    = "info"
	modeDiff    = "diff"
	modePR      = "pr"
	modeFeeds   = "feeds"
	modeHelp    = "help"
)

type commandHandler func(Model, string, string, tea.KeyPressMsg) (tea.Model, tea.Cmd)
type uiKeymap struct {
	mapping  *keymap.Map
	commands map[string]commandHandler
}

var (
	defaultUIKeymap *uiKeymap
	keymapOnce      sync.Once
)

func uiKeyCommands() []keymap.Command {
	return []keymap.Command{
		{ID: "tab.new", Desc: "open a new tab", Group: "Tabs"}, {ID: "tab.close", Desc: "close tab", Group: "Tabs"}, {ID: "tab.reopen", Desc: "reopen closed tab", Group: "Tabs"}, {ID: "tab.next", Desc: "next tab", Group: "Tabs"}, {ID: "tab.previous", Desc: "previous tab", Group: "Tabs"}, {ID: "tab.select", Desc: "select tab by number", Group: "Tabs"}, {ID: "tab.background", Desc: "open selected link in background tab", Group: "Tabs"}, {ID: "tab.popup-switch", Desc: "switch between sign-in popup and page", Group: "Tabs"},
		{ID: "nav.open", Desc: "open URL, file, or search", Group: "Navigation"}, {ID: "nav.open-current", Desc: "open with current URL", Group: "Navigation"}, {ID: "nav.home", Desc: "go to home page", Group: "Navigation"}, {ID: "nav.back", Desc: "go back", Group: "Navigation"}, {ID: "nav.forward", Desc: "go forward", Group: "Navigation"}, {ID: "nav.top", Desc: "go to top", Group: "Navigation"}, {ID: "nav.bottom", Desc: "go to bottom", Group: "Navigation"}, {ID: "nav.next-page", Desc: "follow next page", Group: "Navigation"}, {ID: "nav.previous-page", Desc: "follow previous page", Group: "Navigation"},
		{ID: "view.scroll-down", Desc: "scroll down", Group: "View"}, {ID: "view.scroll-up", Desc: "scroll up", Group: "View"}, {ID: "view.page-down", Desc: "page down", Group: "View"}, {ID: "view.page-up", Desc: "page up", Group: "View"}, {ID: "view.half-down", Desc: "half page down", Group: "View"}, {ID: "view.half-up", Desc: "half page up", Group: "View"}, {ID: "view.width-more", Desc: "widen text", Group: "View"}, {ID: "view.width-less", Desc: "narrow text", Group: "View"}, {ID: "view.width-reset", Desc: "reset text width", Group: "View"}, {ID: "view.center", Desc: "toggle centered text", Group: "View"}, {ID: "view.toggle", Desc: "toggle reader and page view", Group: "View"}, {ID: "view.source-toggle", Desc: "toggle source view", Group: "View"}, {ID: "view.source", Desc: "open served source", Group: "View"}, {ID: "view.refresh", Desc: "fetch fresh page", Group: "View"}, {ID: "view.live", Desc: "toggle live updates", Group: "View"}, {ID: "view.cancel", Desc: "cancel loading or clear selection", Group: "View"},
		{ID: "link.next", Desc: "select next link", Group: "Links"}, {ID: "link.previous", Desc: "select previous link", Group: "Links"}, {ID: "link.open", Desc: "open selected link", Group: "Links"}, {ID: "link.follow", Desc: "follow by number or filter", Group: "Links"}, {ID: "link.copy", Desc: "copy link or page URL", Group: "Links"}, {ID: "link.external", Desc: "open with external opener", Group: "Links"}, {ID: "link.background", Desc: "open in background tab", Group: "Links"},
		{ID: "find.open", Desc: "find on page", Group: "Find"}, {ID: "find.next", Desc: "next match", Group: "Find"}, {ID: "find.previous", Desc: "previous match", Group: "Find"},
		{ID: "org.export", Desc: "export view as Org", Group: "Org"}, {ID: "org.export-open", Desc: "export and open in Emacs", Group: "Org"}, {ID: "org.protocol", Desc: "send to org-protocol", Group: "Org"}, {ID: "org.inbox", Desc: "append to inbox", Group: "Org"}, {ID: "tour.queue", Desc: "queue links for later", Group: "Tour"}, {ID: "tour.next", Desc: "open next tour item", Group: "Tour"}, {ID: "git.history", Desc: "show local file history", Group: "Git"}, {ID: "git.changes", Desc: "show local changes", Group: "Git"}, {ID: "source.definition", Desc: "go to source definition", Group: "Source"}, {ID: "source.references", Desc: "show source references", Group: "Source"}, {ID: "source.blame", Desc: "show line history", Group: "Source"},
		{ID: "diff.next-file", Desc: "next file", Group: "Diff"}, {ID: "diff.previous-file", Desc: "previous file", Group: "Diff"}, {ID: "diff.next-hunk", Desc: "next hunk", Group: "Diff"}, {ID: "diff.previous-hunk", Desc: "previous hunk", Group: "Diff"}, {ID: "diff.filter", Desc: "filter files", Group: "Diff"}, {ID: "diff.layout", Desc: "toggle split layout", Group: "Diff"}, {ID: "diff.whitespace", Desc: "toggle whitespace changes", Group: "Diff"}, {ID: "pr.next-commit", Desc: "next pull request commit", Group: "Pull requests"}, {ID: "pr.previous-commit", Desc: "previous pull request commit", Group: "Pull requests"}, {ID: "pr.pick", Desc: "pick changes or version", Group: "Pull requests"}, {ID: "pr.review", Desc: "hand off pull request review", Group: "Pull requests"},
		{ID: "feed.read", Desc: "toggle entry read state", Group: "Feeds"}, {ID: "feed.read-all", Desc: "mark shown entries read", Group: "Feeds"}, {ID: "feed.refresh", Desc: "refresh subscriptions", Group: "Feeds"}, {ID: "feed.raw", Desc: "toggle raw feed source", Group: "Feeds"}, {ID: "page.info", Desc: "show page information", Group: "Page info"}, {ID: "page.feed-subscribe-source", Desc: "subscribe to the current feed", Group: "Page info"}, {ID: "page.info-close", Desc: "close page information", Group: "Page info"}, {ID: "page.feed-copy", Desc: "copy feed URL", Group: "Page info"}, {ID: "page.feed-add", Desc: "subscribe to feed", Group: "Page info"}, {ID: "page.feed-command", Desc: "run subscribe command", Group: "Page info"},
		{ID: "visual.cursor", Desc: "show visual cursor", Group: "Visual"}, {ID: "visual.select", Desc: "select text", Group: "Visual"}, {ID: "visual.select-lines", Desc: "select whole lines", Group: "Visual"}, {ID: "visual.exit", Desc: "exit visual mode", Group: "Visual"}, {ID: "visual.move-left", Desc: "move cursor left", Group: "Visual"}, {ID: "visual.move-right", Desc: "move cursor right", Group: "Visual"}, {ID: "visual.move-up", Desc: "move cursor up", Group: "Visual"}, {ID: "visual.move-down", Desc: "move cursor down", Group: "Visual"}, {ID: "visual.word", Desc: "move by word", Group: "Visual"}, {ID: "visual.edge", Desc: "move to line edge", Group: "Visual"}, {ID: "visual.copy", Desc: "copy selection", Group: "Visual"}, {ID: "visual.copy-org", Desc: "copy Org quote", Group: "Visual"}, {ID: "visual.copy-markdown", Desc: "copy Markdown quote", Group: "Visual"},
		{ID: "archive.open", Desc: "open Wayback copy", Group: "Page"}, {ID: "page.save-source", Desc: "save captured DOM", Group: "Page"}, {ID: "page.bookmark", Desc: "toggle bookmark", Group: "Bookmarks"}, {ID: "page.save", Desc: "save page", Group: "Page"}, {ID: "page.pipe", Desc: "pipe view to command", Group: "Page"}, {ID: "command.slot", Desc: "run configured command slot", Group: "Commands"}, {ID: "help.toggle", Desc: "toggle key help", Group: "Help"}, {ID: "app.quit", Desc: "quit", Group: "Help"}, {ID: "palette.open", Desc: "open command palette", Group: "Help"}, {ID: "auth.password-manager", Desc: "sign in with password manager", Group: "Login"}, {ID: "auth.visible-browser", Desc: "sign in in visible browser", Group: "Login"},
	}
}

func buildUIKeymap() *uiKeymap {
	modes := []string{modeReading, modeVisual, modeFollow, modeInfo, modeDiff, modePR, modeFeeds, modeHelp}
	var bs []keymap.Binding
	add := func(mode, id string, keys ...string) {
		for _, seq := range keys {
			parts := strings.Split(seq, " ")
			if seq == " " {
				parts = []string{" "}
			}
			bs = append(bs, keymap.Binding{Mode: mode, Keys: parts, Command: id})
		}
	}
	add(modeReading, "tab.new", "ctrl+t")
	add(modeReading, "tab.close", "d")
	add(modeReading, "tab.reopen", "u")
	add(modeReading, "tab.next", "z")
	add(modeReading, "tab.previous", "Z")
	for i := 1; i <= 9; i++ {
		add(modeReading, "tab.select", fmt.Sprintf("alt+%d", i))
	}
	add(modeReading, "tab.background", "I", "shift+enter", "alt+enter")
	add(modeReading, "nav.open", "o")
	add(modeReading, "nav.open-current", "O", "shift+o", "ctrl+l")
	add(modeReading, "nav.home", "g h")
	add(modeReading, "nav.next-page", "] ]")
	add(modeReading, "nav.previous-page", "[ [")
	add(modeReading, "nav.back", "H", "shift+h", "backspace", "alt+left")
	add(modeReading, "nav.forward", "L", "shift+l", "alt+right")
	add(modeReading, "nav.top", "g", "g g", "home")
	add(modeReading, "nav.bottom", "G", "shift+g", "end")
	add(modeReading, "view.scroll-down", "j", "down", "ctrl+n", "ctrl+e")
	add(modeReading, "view.scroll-up", "k", "up", "ctrl+p", "ctrl+y")
	add(modeReading, "view.page-down", "space", " ", "pgdown", "ctrl+f", "ctrl+v")
	add(modeReading, "view.page-up", "b", "pgup", "ctrl+b", "alt+v")
	add(modeReading, "view.half-down", "ctrl+d")
	add(modeReading, "view.half-up", "ctrl+u")
	add(modeReading, "view.width-more", "+")
	add(modeReading, "view.width-less", "-")
	add(modeReading, "view.width-reset", "=")
	add(modeReading, "view.center", "c")
	add(modeReading, "view.toggle", "r")
	add(modeReading, "view.refresh", "R")
	add(modeReading, "view.live", "T")
	add(modeReading, "view.source-toggle", "\\")
	add(modeReading, "view.source", "U")
	add(modeReading, "link.next", "tab", "]")
	add(modeReading, "link.previous", "shift+tab", "[")
	add(modeReading, "link.open", "enter")
	add(modeReading, "link.follow", "f")
	add(modeReading, "link.follow", "0", "1", "2", "3", "4", "5", "6", "7", "8", "9")
	add(modeReading, "link.copy", "y")
	add(modeReading, "link.external", "x")
	add(modeReading, "find.open", "/")
	add(modeReading, "find.next", "n")
	add(modeReading, "find.previous", "N")
	add(modeReading, "tour.queue", "t")
	add(modeReading, "tour.next", ".")
	add(modeReading, "git.history", "g l")
	add(modeReading, "org.protocol", "g c")
	add(modeReading, "source.definition", "g d")
	add(modeReading, "source.references", "g r")
	add(modeReading, "git.changes", "D")
	add(modeReading, "archive.open", "A")
	add(modeReading, "org.export", "E")
	add(modeReading, "org.export-open", "C")
	add(modeReading, "page.save-source", "S")
	add(modeReading, "page.info", "i")
	add(modeReading, "page.bookmark", "*")
	add(modeReading, "page.pipe", "|")
	add(modeReading, "command.slot", "! 1", "! 2", "! 3", "! 4", "! 5", "! 6", "! 7", "! 8", "! 9")
	add(modeReading, "auth.password-manager", "P")
	add(modeReading, "auth.visible-browser", "B")
	add(modeReading, "help.toggle", "?")
	add(modeReading, "app.quit", "q")
	add(modeVisual, "visual.cursor", "v")
	add(modeVisual, "visual.select-lines", "V", "shift+v")
	add(modeVisual, "visual.exit", "esc")
	add(modeVisual, "visual.move-left", "h", "left")
	add(modeVisual, "visual.move-right", "l", "right")
	add(modeVisual, "visual.move-up", "k", "up")
	add(modeVisual, "visual.move-down", "j", "down")
	add(modeVisual, "visual.move-down", "ctrl+d", "ctrl+u")
	add(modeVisual, "visual.word", "w", "b", "e")
	add(modeVisual, "visual.edge", "0", "$")
	add(modeVisual, "source.definition", "g d")
	add(modeVisual, "source.references", "g r")
	add(modeVisual, "source.blame", "g b")
	add(modeVisual, "nav.top", "g g")
	add(modeVisual, "nav.bottom", "G", "shift+g")
	add(modeVisual, "visual.copy", "y")
	add(modeVisual, "visual.copy-org", "Y")
	add(modeVisual, "visual.copy-markdown", "M")
	add(modeVisual, "org.inbox", "a")
	add(modeVisual, "org.protocol", "c")
	add(modeVisual, "command.slot", "! 1", "! 2", "! 3", "! 4", "! 5", "! 6", "! 7", "! 8", "! 9")
	add(modeVisual, "find.open", "/")
	add(modeVisual, "find.next", "n")
	add(modeVisual, "find.previous", "N", "shift+n")
	add(modeFollow, "link.open", "enter")
	add(modeFollow, "tab.background", "shift+enter", "alt+enter")
	add(modeFollow, "visual.move-down", "tab", "down")
	add(modeFollow, "visual.move-up", "shift+tab", "up")
	add(modeFollow, "visual.exit", "esc")
	add(modeInfo, "page.info-close", "i", "q", "esc", "enter")
	add(modeInfo, "view.scroll-down", "j", "down")
	add(modeInfo, "view.scroll-up", "k", "up")
	add(modeInfo, "view.page-down", "space", "pgdown")
	add(modeInfo, "view.page-up", "b", "pgup")
	add(modeInfo, "nav.top", "g", "home")
	add(modeInfo, "nav.bottom", "G", "shift+g", "end")
	add(modeInfo, "page.feed-copy", "y")
	add(modeInfo, "page.feed-add", "a")
	add(modeInfo, "page.feed-command", "s")
	add(modeDiff, "link.next", "]")
	add(modeDiff, "link.previous", "[")
	add(modeDiff, "diff.next-file", "] ]")
	add(modeDiff, "diff.previous-file", "[ [")
	add(modeDiff, "diff.next-hunk", "}")
	add(modeDiff, "diff.previous-hunk", "{")
	add(modeDiff, "diff.filter", "F")
	add(modeDiff, "diff.layout", "s")
	add(modeDiff, "diff.whitespace", "W")
	add(modePR, "pr.next-commit", "J")
	add(modePR, "pr.previous-commit", "K")
	add(modePR, "pr.pick", "p")
	add(modePR, "pr.review", "X")
	add(modeFeeds, "feed.read", "m")
	add(modeFeeds, "feed.read-all", "M")
	add(modeFeeds, "feed.refresh", "R")
	add(modeFeeds, "feed.raw", "r")
	add(modeFeeds, "view.scroll-down", "j", "down")
	add(modeFeeds, "view.scroll-up", "k", "up")
	add(modeFeeds, "link.open", "enter")
	add(modeHelp, "help.toggle", "?", "q", "esc", "enter")
	add(modeHelp, "view.scroll-down", "j", "down")
	add(modeHelp, "view.scroll-up", "k", "up")
	for _, mode := range modes {
		add(mode, "help.toggle", "<leader> ?")
		if mode != modeFollow {
			add(mode, "palette.open", ":", "<leader> <leader>")
		}
	}
	mapping, err := keymap.New(uiKeyCommands(), modes, bs, ",")
	if err != nil {
		panic(err)
	}
	commands := make(map[string]commandHandler)
	for _, c := range uiKeyCommands() {
		id := c.ID
		commands[id] = func(m Model, mode, key string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
			legacy := func(mm Model) (tea.Model, tea.Cmd) { return mm.dispatchLegacy(mode, key, msg) }
			return m.runMappedCommand(mode, id, key, msg, legacy)
		}
	}
	return &uiKeymap{mapping: mapping, commands: commands}
}
func currentUIKeymap() *uiKeymap {
	keymapOnce.Do(func() { defaultUIKeymap = buildUIKeymap() })
	return defaultUIKeymap
}

func (m Model) dispatchLegacy(mode, key string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch mode {
	case modeVisual:
		return m.updateVisualLegacy(key)
	case modeInfo:
		return m.updateInfoLegacy(key)
	case modeFollow:
		return m.updateFollowLegacy(msg)
	default:
		return m.updateKeyString(key, msg)
	}
}

func (m Model) keyMode() string {
	switch {
	case m.showHelp:
		return modeHelp
	case m.showInfo:
		return modeInfo
	case m.visual.active:
		return modeVisual
	case m.feedPage:
		return modeFeeds
	case m.cur != nil && m.cur.res != nil && m.cur.res.DocType == docs.Diff:
		return modeDiff
	case m.cur != nil && m.cur.page != nil && m.cur.page.Doc.Meta.PR != nil:
		return modePR
	default:
		return modeReading
	}
}

func (m Model) dispatchMapped(mode, key string, msg tea.KeyPressMsg, legacy func(Model) (tea.Model, tea.Cmd)) (tea.Model, tea.Cmd) {
	km := currentUIKeymap()
	if len(m.pendingSeq) > 0 && key == "esc" {
		m.pendingSeq = nil
		m.setStatus("", false)
		return legacy(m)
	}
	if (mode == modeReading || mode == modeVisual) && key == "!" && len(m.cfg.Commands) == 0 {
		m.pendingSeq = nil
		m.setStatus("no [commands] in the config file", true)
		return m, nil
	}
	if m.bracketKey != "" && key == m.bracketKey {
		m.pendingSeq = nil
		return legacy(m)
	}
	effectiveMode := mode
	result := km.mapping.Feed(effectiveMode, m.pendingSeq, key)
	if result.Kind == keymap.NoMatch && (mode == modeDiff || mode == modePR || mode == modeFeeds) {
		effectiveMode = modeReading
		result = km.mapping.Feed(effectiveMode, m.pendingSeq, key)
	}
	if result.Kind == keymap.NoMatch {
		if len(m.pendingSeq) > 0 {
			m.pendingSeq = nil
			m.setStatus("", false)
		}
		return legacy(m)
	}
	if result.Kind == keymap.Pending {
		m.pendingSeq = result.Prefix
		m.setStatus(m.sequenceHint(effectiveMode, m.pendingSeq), false)
		return m, nil
	}
	m.pendingSeq = nil
	if result.More {
		m.pendingSeq = result.Prefix
	}
	var model tea.Model
	var cmd tea.Cmd
	h := km.commands[result.Command]
	if h == nil {
		model, cmd = legacy(m)
	} else {
		model, cmd = h(m, effectiveMode, key, msg)
	}
	if result.More {
		if mm, ok := model.(Model); ok {
			mm.setStatus(mm.sequenceHint(effectiveMode, mm.pendingSeq), false)
			model = mm
		}
	}
	return model, cmd
}

func (m Model) sequenceHint(mode string, pending []string) string {
	hints := currentUIKeymap().mapping.Hints(mode, pending)
	filtered := hints[:0]
	for _, hint := range hints {
		if len(hint.Commands) == 0 {
			filtered = append(filtered, hint)
			continue
		}
		for _, id := range hint.Commands {
			if m.commandAvailable(id) {
				filtered = append(filtered, hint)
				break
			}
		}
	}
	hints = filtered
	if len(hints) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(strings.Join(pending, " "))
	b.WriteString(":")
	for _, h := range hints {
		b.WriteString("  ")
		b.WriteString(h.Key)
		if h.Desc != "" {
			b.WriteString(" ")
			b.WriteString(h.Desc)
		}
	}
	return b.String()
}

func (m Model) runMappedCommand(mode, id, key string, msg tea.KeyPressMsg, legacy func(Model) (tea.Model, tea.Cmd)) (tea.Model, tea.Cmd) {
	switch id {
	case "palette.open":
		cmd := m.openPalette(mode)
		return m, cmd
	case "nav.home":
		return m, m.load(m.cfg.Home, false)
	case "nav.next-page":
		return m, m.followPage("]")
	case "nav.previous-page":
		return m, m.followPage("[")
	case "git.history":
		return m, m.localGitURL(true)
	case "source.definition":
		if m.visual.active {
			return m, m.gotoDefinition()
		}
		m.ensureSourceCursor()
		return m, m.gotoDefinition()
	case "source.references":
		if m.visual.active {
			return m, m.gotoReferences()
		}
		m.ensureSourceCursor()
		return m, m.gotoReferences()
	case "source.blame":
		return m, m.blameCursor()
	case "diff.next-file":
		m.jumpDiff("]", "file")
		return m, nil
	case "diff.previous-file":
		m.jumpDiff("[", "file")
		return m, nil
	case "diff.next-hunk":
		m.jumpDiff("}", "hunk")
		return m, nil
	case "diff.previous-hunk":
		m.jumpDiff("{", "hunk")
		return m, nil
	case "org.protocol":
		if m.visual.active {
			return m.updateVisualLegacy(key)
		}
		return m, m.orgProtocolCapture("", false)
	case "command.slot":
		if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
			return m, m.runSlot(int(key[0] - '0'))
		}
	case "help.toggle":
		if mode == modeHelp {
			return legacy(m)
		}
		m.saveOverlayY()
		m.showHelp = true
		m.refresh()
		m.vp.GotoTop()
		return m, nil
	case "nav.top":
		if mode == modeVisual {
			m.visual.cursor = textPoint{}
			m.visual.pendingG = false
			m.refresh()
			return m, nil
		}
	}
	return legacy(m)
}

func (m Model) runtimeHelp() string {
	km := currentUIKeymap().mapping
	groupOrder := make([]string, 0)
	for _, command := range uiKeyCommands() {
		if !containsString(groupOrder, command.Group) {
			groupOrder = append(groupOrder, command.Group)
		}
	}
	byCommand := make(map[string][]string)
	for _, mode := range km.Modes() {
		for _, binding := range km.DisplayBindings(mode) {
			label := strings.Join(binding.Keys, " ")
			if binding.Mode != modeReading {
				label = "[" + binding.Mode + "] " + label
			}
			if !containsString(byCommand[binding.Command], label) {
				byCommand[binding.Command] = append(byCommand[binding.Command], label)
			}
		}
	}
	var b strings.Builder
	b.WriteString("Keys\n\n")
	for _, group := range groupOrder {
		b.WriteString(group + "\n")
		for _, command := range uiKeyCommands() {
			if command.Group != group {
				continue
			}
			keys := byCommand[command.ID]
			if len(keys) == 0 {
				continue
			}
			b.WriteString("  " + strings.Join(keys, ", ") + "  " + command.Desc + "  [" + command.ID + "]\n")
		}
		b.WriteString("\n")
	}
	b.WriteString(helpFooter)
	return b.String()
}

func containsString(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

const helpFooter = `Input that is not a URL or file opens a web search.
"wk: typewriter" searches with a keyword (ddg wk gh go, or your config).
Markdown and Org format headings, tables and code. -colors controls highlighting.
PDFs need Poppler. Use -pdf-layout to keep columns.
Reopened pages resume where you stopped; -private turns history off.
Supporting terminals show page loading and can reopen the last page after restart.
Set [general] terminal_status = false to turn terminal reports off.
A [rule: …] label shows the matching [[site]] rule from config.toml.

CLI dumps
  -dump -format md    unwrapped Markdown with numbered link references
  -dump -format html  the captured DOM after scripts; -select limits it
  -dump -json         Markdown, plain text, links, and page metadata
  -max-chars N        cap each dump body at a line boundary
  -offset K           resume at a character offset`

// KeymapEntry describes one command binding for documentation generation.
type KeymapEntry struct {
	ID, Desc, Group, Mode string
	Keys                  []string
}

// DefaultKeymapEntries returns the default registry and bindings in stable order.
func DefaultKeymapEntries() []KeymapEntry {
	km := currentUIKeymap().mapping
	commands := make(map[string]keymap.Command)
	for _, c := range km.Commands() {
		commands[c.ID] = c
	}
	var out []KeymapEntry
	for _, mode := range km.Modes() {
		for _, b := range km.DisplayBindings(mode) {
			c := commands[b.Command]
			out = append(out, KeymapEntry{ID: c.ID, Desc: c.Desc, Group: c.Group, Mode: b.Mode, Keys: append([]string(nil), b.Keys...)})
		}
	}
	return out
}
