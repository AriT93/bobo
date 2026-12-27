package ui

import (
	"context"
	"strings"
	"testing"
)

func TestVisibleLoginReloadsCurrentPage(t *testing.T) {
	m := newNavModel(t)
	m = visit(m, "https://login.test/")
	m.cfg.StartLoader = func() (Loader, error) { return urlLoader{}, nil }
	m.cfg.VisibleLogin = func(_ context.Context, target string) (string, error) {
		if target != "https://login.test/" {
			t.Fatalf("login target = %q", target)
		}
		return "", nil
	}
	mm, signIn := updateSeq(m, ",", "a", "b")
	m = mm.(Model)
	if signIn == nil || !strings.Contains(m.View().Content, "signing in in Chrome window…") {
		t.Fatal("no sign-in command or status")
	}
	_, open := m.Update(key("o"))
	if open != nil {
		t.Fatal("navigation available while signing in")
	}
	mm, reload := m.Update(signIn())
	m = mm.(Model)
	if reload == nil || m.loader != nil || !m.loading {
		t.Fatal("sign-in did not queue a reload with a new browser")
	}
	mm, _ = m.Update(reload())
	m = mm.(Model)
	if m.cur.url != "https://login.test/" || len(m.back) != 0 || m.loader == nil {
		t.Fatal("reload did not replace the current page")
	}
}

func TestVisibleLoginCancel(t *testing.T) {
	m := newNavModel(t)
	m = visit(m, "https://login.test/")
	m.cfg.VisibleLogin = func(ctx context.Context, _ string) (string, error) {
		return "", ctx.Err()
	}
	mm, cmd := updateSeq(m, ",", "a", "b")
	m = mm.(Model)
	mm, _ = m.Update(key("esc"))
	mm, _ = mm.Update(cmd())
	if mm.(Model).status != "sign-in cancelled" {
		t.Fatal(mm.(Model).status)
	}
}
