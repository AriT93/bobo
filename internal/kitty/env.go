package kitty

import "strings"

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
	case IsLinuxConsole(getenv("TERM")):
		return true, "Linux console (kmscon or the kernel VT) has no graphics"
	}
	return false, ""
}

// IsLinuxConsole reports whether term is the Linux console's TERM value, as
// kmscon and the kernel VT set it. The prefix also matches variants such as
// linux-16color.
func IsLinuxConsole(term string) bool {
	return strings.HasPrefix(term, "linux")
}
