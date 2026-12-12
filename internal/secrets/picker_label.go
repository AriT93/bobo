package secrets

import (
	"strings"
	"unicode"

	"github.com/charmbracelet/x/ansi"
)

func pickerLabel(label string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(label))
}
