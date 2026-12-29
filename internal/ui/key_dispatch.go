package ui

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/AriT93/bobo/internal/keymap"
)

func (m Model) dispatchMapped(mode string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	km := m.keyMapping()
	leaderPending := len(m.pendingSeq) > 0 && m.pendingSeq[0] == km.Leader()
	if leaderPending && key == "esc" {
		m.pendingSeq = nil
		m.bracketKey = ""
		m.setStatus("", false)
		return m, nil
	}
	if !leaderPending && key == m.bracketKey && mode != modeFollow && m.hasDefaultBracketPair(mode, key) {
		m.pendingSeq = nil
		if time.Now().Before(m.bracketUntil) && !m.showHelp && !m.showInfo && !m.visual.active {
			return m.runBracketPair(mode, key)
		}
		return m.handleUnmatchedKey(mode, msg)
	}

	result := km.Feed(mode, m.pendingSeq, key)
	if result.Kind == keymap.Pending && len(m.pendingSeq) == 0 && key == "!" &&
		(mode == modeReading || mode == modeVisual) && len(m.cfg.Commands) == 0 {
		hints := km.Hints(mode, result.Prefix)
		if len(hints) > 0 && !slices.ContainsFunc(hints, func(hint keymap.Hint) bool {
			return len(hint.Commands) != 1 || hint.Commands[0] != "command.slot"
		}) {
			m.setStatus("no [commands] in the config file", true)
			return m, nil
		}
	}
	switch result.Kind {
	case keymap.NoMatch:
		if leaderPending && (mode == modeHelp || mode == modeInfo) {
			// The overlays bind only their own leader keys. Match a reader
			// sequence as a whole so it never splits and runs its last key;
			// a complete one is consumed, since overlays run no integrations.
			switch reading := km.Feed(modeReading, m.pendingSeq, key); reading.Kind {
			case keymap.Pending:
				m.pendingSeq = reading.Prefix
				m.setStatus(m.sequenceHint(modeReading, m.pendingSeq), false)
				return m, nil
			case keymap.Run:
				m.pendingSeq = nil
				m.setStatus("", false)
				return m, nil
			}
		}
		if leaderPending {
			m.setStatus("unknown sequence: "+strings.Join(m.pendingSeq, " ")+" "+key, false)
			m.pendingSeq = nil
			m.bracketKey = ""
			return m, nil
		}
		if len(m.pendingSeq) > 0 {
			prevPending := m.pendingSeq
			m.pendingSeq = nil
			m.setStatus("", false)
			if retiredGKey(mode, prevPending, key) {
				return m, nil
			}
			// The leader always starts a fresh sequence, even after an
			// armed bracket or the eager g prefix failed to continue.
			if key == km.Leader() {
				return m.dispatchMapped(mode, msg)
			}
		}
		return m.handleUnmatchedKey(mode, msg)
	case keymap.Pending:
		m.pendingSeq = result.Prefix
		m.setStatus(m.sequenceHint(mode, m.pendingSeq), false)
		return m, nil
	}

	m.pendingSeq = nil
	if result.More {
		m.pendingSeq = result.Prefix
	}
	model, cmd := m.runKeyCommand(mode, result, key)
	if result.More {
		if next, ok := model.(Model); ok {
			next.setStatus(next.sequenceHint(mode, next.pendingSeq), false)
			model = next
		}
	}
	return model, cmd
}

// retiredGKey reports whether key completes a g-prefixed sequence whose
// command moved under the leader (gc, gO, gN, gl). Its second stroke is
// consumed so it cannot fall through to an unrelated single-key action.
// The eager g has already run.
func retiredGKey(mode string, pending []string, key string) bool {
	if len(pending) != 1 || pending[0] != "g" {
		return false
	}
	switch {
	case mode == modeVisual:
		return key == "N"
	case mode == modeReading || modeInheritsReading(mode):
		return key == "c" || key == "O" || key == "N" || key == "l"
	}
	return false
}

func modeInheritsReading(mode string) bool {
	return readingParents[mode] == modeReading
}

func (m Model) runKeyCommand(mode string, result keymap.Result, key string) (tea.Model, tea.Cmd) {
	id := result.Command
	args := commandArgs{mode: mode, value: result.Argument}
	if id == "palette.open" || id == "palette.open-all" || id == "help.toggle" && mode != modeHelp {
		if mode == modeFollow && id == "help.toggle" {
			m.closeFollow()
			m.setStatus("", false)
		}
		return m.invokeCommand(id, args)
	}
	if mode == modeInfo && m.infoPrefix != "" {
		return m.pickInfoFeed(inputDigit(key))
	}
	if mode == modeVisual || mode == modeHelp && m.visual.active {
		if id != "command.slot" && !strings.HasPrefix(id, "source.") {
			if command := m.visualPrefixCommand(key); command != "" {
				return m.invokeCommand(command, commandArgs{mode: modeVisual})
			}
		}
		if mode == modeHelp && key == "esc" && !m.keyMapping().Overridden(mode, key) {
			return m.invokeCommand("visual.exit", commandArgs{mode: modeVisual})
		}
	}
	if mode != modeVisual && mode != modeInfo && mode != modeFollow && !directSequenceCommand(id) {
		if m.feedConfirm {
			return m.answerFeedConfirmation(key == "y")
		}
		m.bracketKey = ""
		if !m.showHelp && len(result.Prefix) == 1 && m.hasDefaultBracketPair(mode, key) {
			switch {
			case id == "link.next" && key == "]":
				m.armBracket(nextPage)
			case id == "link.previous" && key == "[":
				m.armBracket(previousPage)
			}
		}
	}
	return m.invokeCommand(id, args)
}

// These sequence commands have always run independently of the reading
// view's single-key confirmation and bracket state.
func directSequenceCommand(id string) bool {
	switch id {
	case "nav.home", "nav.next-page", "nav.previous-page", "git.history",
		"source.definition", "source.references", "source.blame", "org.protocol",
		"diff.next-file", "diff.previous-file", "diff.next-hunk", "diff.previous-hunk",
		"command.slot":
		return true
	}
	return false
}

func (m *Model) armBracket(direction pageDirection) {
	m.bracketKey = "]"
	if direction == previousPage {
		m.bracketKey = "["
	}
	m.bracketUntil = time.Now().Add(bracketWindow)
	m.bracketY = m.vp.YOffset()
}

func inputDigit(key string) int {
	if len(key) == 1 && key[0] >= '1' && key[0] <= '9' {
		return int(key[0] - '0')
	}
	return 0
}

func (m Model) hasDefaultBracketPair(mode, key string) bool {
	if key != "[" && key != "]" {
		return false
	}
	return m.keyMapping().Feed(mode, []string{key}, key).Command == bracketPairCommand(mode, key)
}

func bracketPairCommand(mode, key string) string {
	id := "nav.next-page"
	if key == "[" {
		id = "nav.previous-page"
	}
	if mode == modeDiff {
		id = "diff.next-file"
		if key == "[" {
			id = "diff.previous-file"
		}
	}
	return id
}

func (m Model) runBracketPair(mode, key string) (tea.Model, tea.Cmd) {
	if m.feedConfirm {
		return m.answerFeedConfirmation(false)
	}
	m.bracketKey = ""
	origin := m.bracketY
	return m.invokeCommand(bracketPairCommand(mode, key), commandArgs{mode: mode, pageOrigin: &origin})
}

// These single-key shortcuts predate the displayed registry. Keep them in
// the input layer so they retain their existing scope and help visibility.
var readingInputAliases = map[string]string{
	"esc": "view.cancel",
	"v":   "visual.cursor", "V": "visual.select-lines", "shift+v": "visual.select-lines",
	"ctrl+w":  "tab.popup-switch",
	"a":       "page.feed-subscribe-source",
	"shift+r": "view.refresh", "ctrl+r": "view.refresh",
	"shift+n": "find.previous",
	"J":       "pr.next-commit", "K": "pr.previous-commit", "p": "pr.pick", "X": "pr.review",
	"m": "feed.read", "M": "feed.read-all",
	"s": "diff.layout", "W": "diff.whitespace", "F": "diff.filter",
	"}": "diff.next-hunk", "{": "diff.previous-hunk",
}

var visualInputAliases = map[string]string{
	"ctrl+g": "visual.exit", "shift+y": "visual.copy-org", "shift+m": "visual.copy-markdown",
	"home": "visual.edge", "end": "visual.edge",
}

// aliasOverridden reports whether a user override governs an input alias.
// A shift+letter alias follows its uppercase spelling as well, so
// unbinding "E" also frees "shift+e".
func aliasOverridden(km *keymap.Map, mode, key string) bool {
	spellings := []string{key}
	if r, ok := strings.CutPrefix(key, "shift+"); ok && len(r) == 1 && r[0] >= 'a' && r[0] <= 'z' {
		spellings = append(spellings, strings.ToUpper(r))
	}
	for _, k := range spellings {
		if km.Overridden(mode, k) || modeInheritsReading(mode) && km.Overridden(modeReading, k) {
			return true
		}
	}
	return false
}

func (m *Model) visualPrefixCommand(key string) string {
	if !m.visual.pendingG || key == "g" {
		return ""
	}
	m.visual.pendingG = false
	switch key {
	case "d", "b", "r":
		if result := m.keyMapping().Feed(modeVisual, []string{"g"}, key); strings.HasPrefix(result.Command, "source.") {
			return result.Command
		}
	}
	return ""
}

func (m Model) handleUnmatchedKey(mode string, msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	km := m.keyMapping()
	local := km.Feed(mode, nil, key)
	overridden := km.Overridden(mode, key)

	if mode == modeFollow {
		if !overridden && (key == "ctrl+g" || key == "ctrl+c") {
			return m.invokeCommand("visual.exit", commandArgs{mode: mode})
		}
		if local.Kind == keymap.Run {
			return m.runKeyCommand(mode, local, key)
		}
		return m, m.editInput(msg)
	}
	if m.feedConfirm {
		return m.answerFeedConfirmation(key == "y")
	}
	m.bracketKey = ""
	if overridden && local.Kind == keymap.NoMatch {
		return m, nil
	}

	if !overridden && key == "ctrl+c" {
		if m.cancelCommand() {
			return m, nil
		}
		if !m.visual.active {
			return m.invokeCommand("app.quit", commandArgs{mode: mode})
		}
	}

	reading := km.Feed(modeReading, nil, key)
	if overridden || modeInheritsReading(mode) {
		reading = keymap.Result{}
	}
	switch reading.Command {
	case "tab.new", "tab.next", "tab.previous", "tab.reopen", "tab.select", "tab.background":
		return m.runKeyCommand(modeReading, reading, key)
	case "tab.close":
		if !m.visual.active {
			return m.runKeyCommand(modeReading, reading, key)
		}
	}

	if m.showInfo && key != "ctrl+c" {
		if m.infoPrefix != "" {
			return m.pickInfoFeed(inputDigit(key))
		}
		if !overridden && key == " " {
			return m.invokeCommand("view.page-down", commandArgs{mode: modeInfo})
		}
		if local.Kind == keymap.Run && local.Command != "palette.open" {
			return m.runKeyCommand(modeInfo, local, key)
		}
		return m, nil
	}

	if !m.showHelp {
		switch reading.Command {
		case "page.pipe", "view.width-more", "view.width-less", "view.width-reset":
			return m.runKeyCommand(modeReading, reading, key)
		case "view.center":
			if !m.visual.active {
				return m.runKeyCommand(modeReading, reading, key)
			}
		}
	}

	if m.visual.active {
		if command := m.visualPrefixCommand(key); command != "" {
			return m.invokeCommand(command, commandArgs{mode: modeVisual})
		}
		visual := km.Feed(modeVisual, nil, key)
		if key == "g" && !m.keyMapping().Overridden(modeVisual, "g", "g") {
			if m.visual.pendingG {
				m.visual.cursor = textPoint{}
			}
			m.visual.pendingG = !m.visual.pendingG
		} else if command := visualInputAliases[key]; command != "" && !aliasOverridden(km, modeVisual, key) {
			return m.invokeCommand(command, commandArgs{mode: modeVisual, value: visualEdgeArgument(key)})
		} else if visual.Kind == keymap.Run && visual.Command != "palette.open" {
			return m.runKeyCommand(modeVisual, visual, key)
		}
		return m.finishVisualMotion()
	}

	if local.Kind == keymap.Run && local.Command != "palette.open" {
		return m.runKeyCommand(mode, local, key)
	}
	if reading.Kind == keymap.Run && reading.Command != "palette.open" {
		switch reading.Command {
		case "page.pipe", "view.width-more", "view.width-less", "view.width-reset", "view.center", "auth.visible-browser":
			if m.showHelp {
				return m, nil
			}
		}
		return m.runKeyCommand(modeReading, reading, key)
	}
	if id := readingInputAliases[key]; id != "" && !overridden && !aliasOverridden(km, mode, key) && !aliasOverridden(km, modeReading, key) {
		if m.showHelp && (id == "visual.cursor" || id == "visual.select-lines" || id == "auth.visible-browser") {
			return m, nil
		}
		return m.invokeCommand(id, commandArgs{mode: modeReading})
	}
	return m, nil
}

func visualEdgeArgument(key string) int {
	if key == "end" {
		return 1
	}
	return 0
}
