package ui

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"git.turetzky.org/bobo/bobo/internal/render"
	"git.turetzky.org/bobo/bobo/internal/tour"
)

// tourStartMsg opens the head of the tour once the program runs (-tour).
type tourStartMsg struct{}

// parseLinkSpec selects links by their displayed numbers and skips any
// gaps within a range. It also accepts lists and "*" for every link.
func parseLinkSpec(spec string, links []render.Link) ([]render.Link, error) {
	spec = strings.TrimSpace(spec)
	if spec == "*" {
		return links, nil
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
		i := linkIndex(links, v)
		if i < 0 {
			return 0, fmt.Errorf("no link %d", v)
		}
		return i, nil
	}
	var out []render.Link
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
		for _, link := range links[a : b+1] {
			if !seen[link.N] {
				seen[link.N] = true
				out = append(out, link)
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
	links, err := parseLinkSpec(spec, m.cur.res.Links)
	if err != nil {
		m.setStatus(err.Error(), true)
		return
	}
	now := time.Now()
	var items []tour.Item
	for _, l := range links {
		if l.Selector == "" && l.URL != "" {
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
