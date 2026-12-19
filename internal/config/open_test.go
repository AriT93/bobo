package config

import (
	"slices"
	"testing"
)

func TestFinderArgs(t *testing.T) {
	for _, tc := range []struct {
		command string
		want    []string
	}{
		{"", nil},
		{`fzf --prompt="open here> " --query 'two words' empty=""`, []string{"fzf", "--prompt=open here> ", "--query", "two words", "empty="}},
		{`'/some dir/finder' un\ quoted '' "a\q" '$HOME' ;`, []string{"/some dir/finder", "un quoted", "", `a\q`, "$HOME", ";"}},
		{"fzf \\\n--reverse", []string{"fzf", "--reverse"}},
	} {
		got, err := FinderArgs(tc.command)
		if err != nil || !slices.Equal(got, tc.want) {
			t.Errorf("FinderArgs(%q) = %q, %v, want %q", tc.command, got, err, tc.want)
		}
	}
	for _, invalid := range []string{`"" --arg`, `fzf "--arg`, `fzf 'unterminated`, `fzf \`, "fzf \x00"} {
		if _, err := FinderArgs(invalid); err == nil {
			t.Errorf("accepted invalid command %q", invalid)
		}
	}
}
