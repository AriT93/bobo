package main

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const maxCopiedRunes = 8000

var actionKeyword = regexp.MustCompile(`(?i)\b(clos(?:e[sd]?)|fix(?:es|ed)?|resolv(?:e[sd]?)|reopen(?:s|ed)?)\b`)

func safeTitle(title string, number int64) string {
	title = strings.Join(strings.Fields(safeText(title, 255)), " ")
	if title == "" {
		return fmt.Sprintf("GitHub issue #%d", number)
	}
	return title
}

func safeText(text string, limit int) string {
	text = literalText(text, limit)
	text = actionKeyword.ReplaceAllStringFunc(text, func(word string) string {
		return word[:1] + "\u2060" + word[1:]
	})
	return truncateRunes(text, limit)
}

func literalText(text string, limit int) string {
	// Forgejo can inspect raw text for mentions and actionable references.
	return strings.Map(func(r rune) rune {
		switch r {
		case '@':
			return '＠'
		case '\n', '\t':
			return r
		}
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, truncateRunes(text, limit))
}

func truncateRunes(text string, limit int) string {
	count := 0
	for index := range text {
		count++
		if count > limit {
			return text[:index]
		}
	}
	return text
}

func quotedCopy(kind string, id int64, verb, login, sourceURL, body string) string {
	login = strings.Join(strings.Fields(safeText(login, 128)), " ")
	sourceURL = strings.Join(strings.Fields(literalText(sourceURL, 1024)), "")
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	var b strings.Builder
	fmt.Fprintf(&b, "<!-- gh-%s: %d -->\n\n>     %s on GitHub by ＠%s: %s\n", kind, id, verb, login, sourceURL)
	for line := range strings.SplitSeq(safeText(body, maxCopiedRunes), "\n") {
		b.WriteString(">     ")
		b.WriteString(line)
		b.WriteByte('\n')
	}
	return b.String()
}

func markedID(body, kind string) int64 {
	line, _, _ := strings.Cut(body, "\n")
	id, ok := strings.CutPrefix(line, "<!-- gh-"+kind+": ")
	if !ok {
		return 0
	}
	id, ok = strings.CutSuffix(id, " -->")
	if !ok {
		return 0
	}
	number, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		return 0
	}
	return number
}
