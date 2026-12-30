package ui

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/docs"
	"github.com/AriT93/bobo/internal/keymap"
)

const (
	modeReading = "normal"
	modeVisual  = "visual"
	modeFollow  = "follow"
	modeInfo    = "info"
	modeDiff    = "diff"
	modePR      = "pr"
	modeFeeds   = "feeds"
	modeHelp    = "help"
)

type commandArgs struct {
	mode       string
	value      int
	pageOrigin *int // viewport offset before the first bracket selected a link
}

type commandHandler func(Model, commandArgs) (tea.Model, tea.Cmd)
type uiKeymap struct {
	mapping   *keymap.Map
	effective *keymap.Map
	commands  map[string]commandHandler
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
		{ID: "selection.obsidian-inbox", Desc: "append selection to Obsidian inbox", Group: "Visual"},
		{ID: "selection.obsidian-daily", Desc: "append selection to Obsidian daily note", Group: "Visual"},
		{ID: "archive.open", Desc: "open Wayback copy", Group: "Page"}, {ID: "page.open-chrome", Desc: "open page in Chrome tab", Group: "Page"}, {ID: "page.save-source", Desc: "save captured DOM", Group: "Page"}, {ID: "page.bookmark", Desc: "toggle bookmark", Group: "Bookmarks"}, {ID: "page.save", Desc: "save page", Group: "Page"}, {ID: "page.pipe", Desc: "pipe view to command", Group: "Page"}, {ID: "page.obsidian", Desc: "Save page to Obsidian", Group: "Page"}, {ID: "page.notion", Desc: "Send page to Notion", Group: "Page"}, {ID: "selection.notion", Desc: "Send selection to Notion", Group: "Visual"}, {ID: "command.slot", Desc: "run configured command slot", Group: "Commands"}, {ID: "help.toggle", Desc: "toggle key help", Group: "Help"}, {ID: "app.quit", Desc: "quit", Group: "Help"}, {ID: "palette.open", Desc: "open command palette", Group: "Help"}, {ID: "palette.open-all", Desc: "open full palette", Group: "Help"}, {ID: "auth.password-manager", Desc: "sign in with password manager", Group: "Login"}, {ID: "auth.visible-browser", Desc: "sign in in visible browser", Group: "Login"},
	}
}

var keyModes = []string{modeReading, modeVisual, modeFollow, modeInfo, modeDiff, modePR, modeFeeds, modeHelp}

var readingParents = map[string]string{modeDiff: modeReading, modePR: modeReading, modeFeeds: modeReading}

func uiKeyBindings() []keymap.Binding {
	var bs []keymap.Binding
	addArg := func(mode, id string, arg int, keys ...string) {
		for _, seq := range keys {
			parts := strings.Split(seq, " ")
			if seq == " " {
				parts = []string{" "}
			}
			bs = append(bs, keymap.Binding{Mode: mode, Keys: parts, Command: id, Argument: arg})
		}
	}
	add := func(mode, id string, keys ...string) { addArg(mode, id, 0, keys...) }
	add(modeReading, "tab.new", "ctrl+t")
	add(modeReading, "tab.close", "d")
	add(modeReading, "tab.reopen", "u")
	add(modeReading, "tab.next", "z")
	add(modeReading, "tab.previous", "Z")
	for i := 1; i <= 9; i++ {
		addArg(modeReading, "tab.select", i, fmt.Sprintf("alt+%d", i))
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
	add(modeReading, "view.live", "<leader> p t")
	add(modeReading, "view.source-toggle", "\\")
	add(modeReading, "view.source", "<leader> p u")
	add(modeReading, "link.next", "tab", "]")
	add(modeReading, "link.previous", "shift+tab", "[")
	add(modeReading, "link.open", "enter")
	add(modeReading, "link.follow", "f")
	addArg(modeReading, "link.follow", disabledFollow, "0")
	for i := 1; i <= 9; i++ {
		addArg(modeReading, "link.follow", i, fmt.Sprint(i))
	}
	add(modeReading, "link.copy", "y")
	add(modeReading, "link.external", "x")
	add(modeReading, "find.open", "/")
	add(modeReading, "find.next", "n")
	add(modeReading, "find.previous", "N")
	add(modeReading, "tour.queue", "t")
	add(modeReading, "tour.next", ".")
	add(modeReading, "git.history", "<leader> g l")
	add(modeReading, "org.protocol", "<leader> o c")
	add(modeReading, "source.definition", "g d")
	add(modeReading, "source.references", "g r")
	add(modeReading, "git.changes", "<leader> g d")
	add(modeReading, "archive.open", "<leader> p a")
	add(modeReading, "page.open-chrome", "<leader> p c")
	add(modeReading, "org.export", "<leader> o e")
	add(modeReading, "org.export-open", "<leader> o o")
	add(modeReading, "page.save-source", "<leader> p s")
	add(modeReading, "page.info", "i")
	add(modeReading, "page.bookmark", "*")
	add(modeReading, "page.pipe", "|")
	add(modeReading, "page.obsidian", "<leader> e o")
	add(modeReading, "page.notion", "<leader> e n")
	for i := 1; i <= 9; i++ {
		addArg(modeReading, "command.slot", i, fmt.Sprintf("! %d", i))
	}
	add(modeReading, "auth.password-manager", "<leader> a p")
	add(modeReading, "auth.visible-browser", "<leader> a b")
	add(modeReading, "help.toggle", "?")
	add(modeReading, "app.quit", "q")
	add(modeVisual, "visual.cursor", "v")
	add(modeVisual, "visual.select-lines", "V", "shift+v")
	add(modeVisual, "visual.exit", "esc")
	add(modeVisual, "visual.move-left", "h", "left")
	add(modeVisual, "visual.move-right", "l", "right")
	add(modeVisual, "visual.move-up", "k", "up")
	add(modeVisual, "visual.move-down", "j", "down")
	addArg(modeVisual, "visual.move-down", 1, "ctrl+d")
	addArg(modeVisual, "visual.move-down", -1, "ctrl+u")
	addArg(modeVisual, "visual.word", int(nextWord), "w")
	addArg(modeVisual, "visual.word", int(previousWord), "b")
	addArg(modeVisual, "visual.word", int(endWord), "e")
	add(modeVisual, "visual.edge", "0")
	addArg(modeVisual, "visual.edge", 1, "$")
	add(modeVisual, "source.definition", "g d")
	add(modeVisual, "source.references", "g r")
	add(modeVisual, "source.blame", "g b")
	add(modeVisual, "nav.top", "g g")
	add(modeVisual, "nav.bottom", "G", "shift+g")
	add(modeVisual, "visual.copy", "y")
	add(modeVisual, "visual.copy-org", "Y")
	add(modeVisual, "visual.copy-markdown", "M")
	add(modeVisual, "selection.notion", "<leader> e n")
	add(modeVisual, "org.inbox", "<leader> o i")
	add(modeVisual, "selection.obsidian-inbox", "<leader> e i")
	add(modeVisual, "selection.obsidian-daily", "<leader> e d")
	add(modeVisual, "org.protocol", "<leader> o c")
	for i := 1; i <= 9; i++ {
		addArg(modeVisual, "command.slot", i, fmt.Sprintf("! %d", i))
	}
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
	for _, mode := range keyModes {
		add(mode, "help.toggle", "<leader> ?")
		if mode != modeFollow {
			add(mode, "palette.open", ":", "<leader> <leader>")
			add(mode, "palette.open-all", "ctrl+k")
		}
	}
	return bs
}

func buildUIKeymap() *uiKeymap {
	mapping, err := keymap.New(uiKeyCommands(), keyModes, uiKeyBindings(), keymap.DefaultLeader)
	if err != nil {
		panic(err)
	}
	commands := uiCommandHandlers()
	for _, c := range uiKeyCommands() {
		if commands[c.ID] == nil {
			panic("missing command handler: " + c.ID)
		}
	}
	effective, err := configuredKeymap(nil, nil)
	if err != nil {
		panic(err)
	}
	return &uiKeymap{mapping: mapping, effective: effective, commands: commands}
}

func currentUIKeymap() *uiKeymap {
	keymapOnce.Do(func() { defaultUIKeymap = buildUIKeymap() })
	return defaultUIKeymap
}

// ConfiguredKeymap compiles the effective bindings for a reader.
func ConfiguredKeymap(leader *string, modes map[string]map[string]string) (*keymap.Map, error) {
	if leader == nil && len(modes) == 0 {
		return currentUIKeymap().effective, nil
	}
	return configuredKeymap(leader, modes)
}

func configuredKeymap(leader *string, modes map[string]map[string]string) (*keymap.Map, error) {
	mapping, err := keymap.Configure(uiKeyCommands(), keyModes, uiKeyBindings(), readingParents, leader, modes)
	if err != nil {
		return nil, err
	}
	// Check the single-key aliases that are handled outside the registry.
	for _, mode := range keyModes {
		var aliases map[string]string
		switch {
		case mode == modeReading || modeInheritsReading(mode):
			aliases = readingInputAliases
		case mode == modeVisual:
			aliases = visualInputAliases
		}
		for _, key := range slices.Sorted(maps.Keys(aliases)) {
			// A mode override can replace the alias or free it for use as a prefix.
			if aliasOverridden(mapping, mode, key) {
				continue
			}
			if key == mapping.Leader() {
				return nil, fmt.Errorf("leader %q conflicts with single-key binding %s.%q (%s)", key, mode, key, aliases[key])
			}
			if mapping.Feed(mode, nil, key).Kind == keymap.Pending {
				for _, binding := range mapping.Bindings(mode) {
					if binding.Keys[0] == key {
						return nil, fmt.Errorf("%s: binding %q is a prefix of %q", mode, key, strings.Join(binding.Keys, " "))
					}
				}
			}
		}
	}
	return mapping, nil
}

func (m Model) keyMapping() *keymap.Map {
	if m.cfg.Keymap != nil {
		return m.cfg.Keymap
	}
	return currentUIKeymap().effective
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

// leaderSequence spells a default leader sequence such as "p a" with the
// configured leader for status messages.
func (m Model) leaderSequence(rest string) string {
	return m.keyMapping().Leader() + " " + rest
}

func (m Model) sequenceHint(mode string, pending []string) string {
	hints := m.keyMapping().Hints(mode, pending)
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

func (m Model) invokeCommand(id string, args commandArgs) (tea.Model, tea.Cmd) {
	if handler := currentUIKeymap().commands[id]; handler != nil {
		if args.mode == "" {
			args.mode = m.keyMode()
			if m.inputKind == inputFollow || m.inputKind == inputDiffFiles {
				args.mode = modeFollow
			}
		}
		// These commands need a visual cursor, except for motion in the follow prompt.
		switch id {
		case "visual.move-left", "visual.move-right", "visual.edge", "visual.word":
			if !m.visual.active {
				return m, nil
			}
		case "visual.move-up", "visual.move-down":
			if !m.visual.active && args.mode != modeFollow {
				return m, nil
			}
		}
		return handler(m, args)
	}
	return m, nil
}

func (m Model) runtimeHelp() string {
	km := m.keyMapping()
	groupOrder := make([]string, 0)
	for _, command := range uiKeyCommands() {
		if !containsString(groupOrder, command.Group) {
			groupOrder = append(groupOrder, command.Group)
		}
	}
	byCommand := make(map[string][]string)
	normalBindings := km.DisplayBindings(modeReading)
	for _, mode := range km.Modes() {
		for _, binding := range km.DisplayBindings(mode) {
			if modeInheritsReading(mode) && slices.ContainsFunc(normalBindings, func(normal keymap.Binding) bool {
				return binding.Command == normal.Command && binding.Argument == normal.Argument && slices.Equal(binding.Keys, normal.Keys)
			}) {
				continue
			}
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
EPUBs have linked contents. Use ]] and [[ to jump between chapters.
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
	// Preserve the generated documentation's mode names and ordering.
	docMode := func(mode string) string {
		if mode == modeReading {
			return "reading"
		}
		return mode
	}
	modes := km.Modes()
	slices.SortFunc(modes, func(a, b string) int { return strings.Compare(docMode(a), docMode(b)) })
	for _, mode := range modes {
		for _, b := range km.DisplayBindings(mode) {
			c := commands[b.Command]
			out = append(out, KeymapEntry{ID: c.ID, Desc: c.Desc, Group: c.Group, Mode: docMode(b.Mode), Keys: append([]string(nil), b.Keys...)})
		}
	}
	return out
}
