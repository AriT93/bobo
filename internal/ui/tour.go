package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/ari/bobo/internal/tour"
)

// tourStartMsg opens the head of the tour once the program runs (-tour).
type tourStartMsg struct{}

// parseLinkSpec turns a t prompt answer into link numbers in order, without
// repeats. It accepts numbers, ranges ("3-5") and lists ("3,7", "1 4-6"),
// or "*" for every link. n is the number of links on the page.
func parseLinkSpec(spec string, n int) ([]int, error) {
	spec = strings.TrimSpace(spec)
	if spec == "*" {
		out := make([]int, n)
		for i := range out {
			out[i] = i + 1
		}
		return out, nil
	}
	fields := strings.FieldsFunc(spec, func(r rune) bool { return r == ',' || r == ' ' })
	if len(fields) == 0 {
		return nil, fmt.Errorf("give a link number, a range like 3-5, a list like 3,7, or *")
	}
	num := func(s string) (int, error) {
		v, err := strconv.Atoi(s)
		if err != nil {
			return 0, fmt.Errorf("not a link number: %q", s)
		}
		if v < 1 || v > n {
			return 0, fmt.Errorf("no link %d", v)
		}
		return v, nil
	}
	var out []int
	seen := map[int]bool{}
	for _, f := range fields {
		lo, hi := f, f
		if a, b, ok := strings.Cut(f, "-"); ok {
			lo, hi = a, b
		}
		a, err := num(lo)
		if err != nil {
			return nil, err
		}
		b, err := num(hi)
		if err != nil {
			return nil, err
		}
		if a > b {
			return nil, fmt.Errorf("range %s runs backwards", f)
		}
		for v := a; v <= b; v++ {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out, nil
}

// startTour opens the t prompt.
func (m *Model) startTour() tea.Cmd {
	if m.cfg.Tour == nil {
		m.setStatus("tour is off: no state directory", true)
		return nil
	}
	if m.cur == nil || m.cur.res == nil || len(m.cur.res.Links) == 0 {
		m.setStatus("no links to queue", true)
		return nil
	}
	return m.startInput(inputTour, "tour (N, 3-5, 3,7 or *): ", "")
}

// queueLinks adds the links named by spec to the tour. Form controls have
// no URL to read later and are skipped.
func (m *Model) queueLinks(spec string) {
	links := m.cur.res.Links
	nums, err := parseLinkSpec(spec, len(links))
	if err != nil {
		m.setStatus(err.Error(), true)
		return
	}
	now := time.Now()
	var items []tour.Item
	for _, n := range nums {
		if l := links[n-1]; l.Selector == "" && l.URL != "" {
			items = append(items, tour.Item{Time: now, URL: l.URL, Title: l.Text})
		}
	}
	added, total, err := m.cfg.Tour.Add(items)
	if err != nil {
		m.setStatus(err.Error(), true)
		return
	}
	m.tourLen = total
	m.setStatus(fmt.Sprintf("queued %d (tour: %d)", added, total), false)
}

// tourNext opens the head of the tour and removes it from the queue.
func (m *Model) tourNext() tea.Cmd {
	it, left, ok, err := m.cfg.Tour.Pop()
	switch {
	case err != nil:
		m.setStatus(err.Error(), true)
		return nil
	case !ok:
		m.tourLen = 0
		m.setStatus("tour is empty; t queues links", false)
		return nil
	}
	m.tourLen = left
	return m.load(it.URL, false)
}
