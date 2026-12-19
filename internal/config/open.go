package config

import (
	"errors"
	"strings"
	"unicode"
)

// Open configures the open prompt.
type Open struct {
	Finder *string `toml:"finder"`
}

// FinderArgs splits an external finder command. Quotes and backslashes group
// literal arguments. Shell operators and variable references stay literal.
func FinderArgs(command string) ([]string, error) {
	if strings.ContainsRune(command, 0) {
		return nil, errors.New("command contains NUL")
	}
	var argv []string
	var arg strings.Builder
	var quote rune
	started := false
	rs := []rune(command)
	for i := 0; i < len(rs); i++ {
		r := rs[i]
		switch {
		case r == quote:
			quote = 0
		case r == '\\' && quote != '\'':
			if i+1 == len(rs) {
				return nil, errors.New("trailing backslash")
			}
			next := rs[i+1]
			if quote == 0 || strings.ContainsRune("$`\"\\\n", next) {
				i++
				if next != '\n' {
					arg.WriteRune(next)
					started = true
				}
			} else {
				arg.WriteRune(r)
			}
		case quote != 0:
			arg.WriteRune(r)
		case r == '\'' || r == '"':
			quote, started = r, true
		case unicode.IsSpace(r):
			if started {
				argv = append(argv, arg.String())
				arg.Reset()
				started = false
			}
		default:
			arg.WriteRune(r)
			started = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if started {
		argv = append(argv, arg.String())
	}
	if len(argv) > 0 && argv[0] == "" {
		return nil, errors.New("empty executable name")
	}
	return argv, nil
}
