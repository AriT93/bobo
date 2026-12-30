// Package botcheck detects bot-challenge and human-verification pages. The
// TUI shows a hint for them, and -dump exits 5. bobo never tries to get past
// a challenge.
package botcheck

import (
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"
)

// phrases are matched case-insensitively against a page's title and first
// lines. They mark a page that asks for a human check.
var phrases = []string{
	"unusual traffic", "are you a robot", "are you human", "verify you are human", "not a robot", "captcha",
	"prove your humanity", "just a moment",
}

// maxLines is how many rendered lines after the title are checked.
const maxLines = 5

// Looks reports whether a loaded page looks like a bot or captcha check. It
// reads the title and the first few rendered lines only, so an article that
// mentions a captcha deeper in the text does not match.
func Looks(title string, lines []string) bool {
	var sb strings.Builder
	sb.WriteString(title)
	for i, l := range lines {
		if i == maxLines {
			break
		}
		sb.WriteString("\n")
		sb.WriteString(l)
	}
	text := strings.ToLower(sb.String())
	for _, p := range phrases {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}

// maxChallengeRunes bounds how much text a challenge page has. Real bot
// checks are short; an article that merely mentions "captcha" or opens with
// "just a moment" is long.
const maxChallengeRunes = 3000

// Blocked reports whether a page is a bot or human-verification check:
// Looks matches and the page has little text. -dump uses it for exit 5, so
// a long article that happens to use a challenge phrase is not refused.
func Blocked(title string, lines []string) bool {
	if !Looks(title, lines) {
		return false
	}
	n := 0
	for _, l := range lines {
		n += utf8.RuneCountInString(l)
		if n > maxChallengeRunes {
			return false
		}
	}
	return true
}

// BlockedHTML also recognizes challenge bootstraps whose CAPTCHA frame has
// no readable text in the captured page. The DataDome combination below is
// specific to the full-page bootstrap; an embedded CAPTCHA widget alone is
// not enough. Keep the visible-text bound so article content is not refused.
func BlockedHTML(title string, lines []string, source string) bool {
	if Blocked(title, lines) {
		return true
	}
	if visibleRunes(title, lines) > maxChallengeRunes {
		return false
	}
	source = strings.ToLower(source)
	return strings.Contains(source, "ct.captcha-delivery.com/") &&
		strings.Contains(source, "geo.captcha-delivery.com/") &&
		(strings.Contains(source, `title="datadome captcha"`) || strings.Contains(source, `title="datadome device check"`))
}

// HTTPRefusal reports a refusal status only when the response has no readable
// text. This keeps ordinary error pages visible to the reader.
func HTTPRefusal(status int, pageURL, title string, lines []string, source string) string {
	if status != 401 && status != 403 && status != 429 && status != 451 {
		return ""
	}
	if strings.TrimSpace(strings.Join(lines, "\n")) != "" {
		return ""
	}
	host := ""
	if u, err := url.Parse(pageURL); err == nil {
		host = u.Hostname()
	}
	if host == "" {
		host = "the request"
	} else {
		host = "the request to " + host
	}
	if BlockedHTML(title, lines, source) || strings.Contains(strings.ToLower(source), "captcha-delivery.com") {
		return fmt.Sprintf("the site refused %s (HTTP %d, bot check)", host, status)
	}
	return fmt.Sprintf("the site refused %s (HTTP %d)", host, status)
}

func visibleRunes(title string, lines []string) int {
	n := utf8.RuneCountInString(title)
	for _, line := range lines {
		n += utf8.RuneCountInString(line)
		if n > maxChallengeRunes {
			return n
		}
	}
	return n
}
