package kitty

// Excluded reports whether the environment rules out Unicode placeholders
// even if a graphics query might succeed: multiplexers that do not pass
// the protocol through, and terminals with graphics but no placeholders.
func Excluded(getenv func(string) string) (bool, string) {
	switch {
	case getenv("TMUX") != "":
		return true, "tmux"
	case getenv("ZELLIJ") != "":
		return true, "zellij"
	case getenv("STY") != "":
		return true, "screen"
	case getenv("TERM_PROGRAM") == "WezTerm":
		return true, "WezTerm has no Unicode placeholders"
	case getenv("KONSOLE_VERSION") != "":
		return true, "Konsole has no Unicode placeholders"
	}
	return false, ""
}
