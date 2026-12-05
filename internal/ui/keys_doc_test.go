package ui

import (
	"os"
	"regexp"
	"strings"
	"testing"
)

// helpKeys returns the keys named in the key column of helpText, plus the
// keys of the second column on lines such as "H  backspace     back    L   forward".
func helpKeys() []string {
	const keyCol = 19 // two spaces of indent, then a 17-column key field
	skip := map[string]bool{"/": true, "or": true, "then": true, "digit": true}
	body, _, _ := strings.Cut(helpText, "\n\nInput that is not")
	var keys []string
	add := func(field string) {
		for tok := range strings.FieldsSeq(field) {
			if !skip[tok] {
				keys = append(keys, tok)
			}
		}
	}
	for line := range strings.SplitSeq(body, "\n") {
		if len(line) <= keyCol || !strings.HasPrefix(line, "  ") || line[2] == ' ' {
			continue // heading, blank or continuation line
		}
		add(line[2:keyCol])
		// Later columns alternate description, key, description,
		// separated by three or more spaces.
		parts := regexp.MustCompile(` {3,}`).Split(strings.TrimSpace(line[keyCol:]), -1)
		for i := 1; i < len(parts); i += 2 {
			add(parts[i])
		}
	}
	return keys
}

// TestKeysDocCoversHelp fails when a key in the ? help screen is missing
// from docs/keys.md. A key counts when it appears in a code span there.
func TestKeysDocCoversHelp(t *testing.T) {
	raw, err := os.ReadFile("../../docs/keys.md")
	if err != nil {
		t.Fatal(err)
	}
	documented := map[string]bool{}
	for _, m := range regexp.MustCompile("`([^`]+)`").FindAllStringSubmatch(string(raw), -1) {
		span := strings.ReplaceAll(m[1], `\|`, "|")
		for tok := range strings.FieldsSeq(span) {
			documented[tok] = true
		}
	}
	keys := helpKeys()
	if len(keys) < 40 {
		t.Fatalf("parsed only %d keys from helpText; the parser no longer matches its layout: %q", len(keys), keys)
	}
	for _, k := range keys {
		if !documented[k] {
			t.Errorf("key %q from the help screen is missing from docs/keys.md", k)
		}
	}
}
