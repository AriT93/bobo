package ui

import (
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"charm.land/lipgloss/v2"

	"git.turetzky.org/bobo/bobo/internal/docs"
	"git.turetzky.org/bobo/bobo/internal/reader"
)

// fragmentContext is how many lines above a target stay visible.
const fragmentContext = 3

var (
	lineFragment = regexp.MustCompile(`^L(\d+)(?:-L?(\d+))?$`)
	styleTarget  = lipgloss.NewStyle().Foreground(lipgloss.Color("#e3b341")).Bold(true)
)

// splitFragment returns rawURL without its fragment, and the fragment.
func splitFragment(rawURL string) (string, string) {
	base, frag, _ := strings.Cut(rawURL, "#")
	if f, err := url.PathUnescape(frag); err == nil {
		frag = f
	}
	return base, frag
}

// fragmentTarget resolves a fragment to document lines. A source line
// target (L42 or L42-L50) marks the lines; another name only scrolls.
func fragmentTarget(res *reader.Result, frag string) (start, end int, mark, ok bool) {
	if res == nil || frag == "" || res.Doc == nil {
		return 0, 0, false, false
	}
	if m := lineFragment.FindStringSubmatch(frag); m != nil && res.DocType == docs.Source {
		first, _ := strconv.Atoi(m[1])
		last := first
		if m[2] != "" {
			last, _ = strconv.Atoi(m[2])
		}
		if last < first {
			first, last = last, first
		}
		start, ok = res.Anchors["L"+strconv.Itoa(first)]
		if !ok {
			return 0, 0, false, false
		}
		end = len(res.Plain) - 1
		if next, found := res.Anchors["L"+strconv.Itoa(last+1)]; found {
			end = next - 1
		}
		return start, end, true, true
	}
	start, ok = res.Anchors[frag]
	return start, start, false, ok
}

// jumpFragment scrolls to the current entry's fragment and reports it.
func (m *Model) jumpFragment() {
	if m.cur == nil || m.cur.fragment == "" {
		return
	}
	start, _, _, ok := fragmentTarget(m.cur.res, m.cur.fragment)
	if !ok {
		m.setStatus("no target #"+m.cur.fragment, true)
		return
	}
	m.vp.SetYOffset(max(start+m.headerLines()-fragmentContext, 0))
	if g := lineFragment.FindStringSubmatch(m.cur.fragment); g != nil {
		if g[2] == "" {
			m.setStatus("line "+g[1], false)
		} else {
			m.setStatus(fmt.Sprintf("lines %s-%s", g[1], g[2]), false)
		}
	}
}

// markedLines returns the line range the current fragment marks, or -1, -1.
func (m *Model) markedLines() (int, int) {
	if m.cur == nil {
		return -1, -1
	}
	start, end, mark, ok := fragmentTarget(m.cur.res, m.cur.fragment)
	if !ok || !mark {
		return -1, -1
	}
	return start, end
}

// markGutter draws the gutter of a targeted source line in the target
// color, keeping the syntax colors of the code.
func markGutter(line string) string {
	for _, bar := range []string{"│", "┆"} {
		if strings.Contains(line, bar) {
			return strings.Replace(line, bar, styleTarget.Render("┃"), 1)
		}
	}
	return line
}

// sameDocument reports whether target names the current page with a
// fragment, so following it needs no load.
func (m *Model) sameDocument(target string) (string, bool) {
	if m.cur == nil || m.cur.res == nil {
		return "", false
	}
	base, frag := splitFragment(target)
	cur, _ := splitFragment(m.cur.url)
	if frag == "" || base != cur {
		return "", false
	}
	return frag, true
}

// jumpWithin moves to a fragment of the current page. The previous
// position goes on the back stack like a navigation.
func (m *Model) jumpWithin(frag string) {
	next := *m.cur
	next.fragment = frag
	m.pushHistory(&next)
	m.selected = 0
	m.refresh()
	m.jumpFragment()
}
