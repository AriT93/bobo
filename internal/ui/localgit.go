package ui

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"git.turetzky.org/ari/bobo/internal/docs"
	"git.turetzky.org/ari/bobo/internal/localgit"
)

func (m *Model) localGitURL(history bool) tea.Cmd {
	if m.cur == nil {
		m.setStatus("not a git repository", true)
		return nil
	}
	u, err := url.Parse(m.cur.url)
	if err != nil || (u.Scheme != "file" && u.Scheme != "git") {
		m.setStatus("not a git repository", true)
		return nil
	}
	if u.Scheme == "git" {
		ref, ok := localgit.ParseURL(m.cur.url)
		if !ok || ref.Path == "" {
			m.setStatus("not a git file section", true)
			return nil
		}
		if history {
			return m.load("git:log/"+url.PathEscape(ref.Path), false)
		}
		return nil
	}
	path, err := filepath.Abs(filepath.FromSlash(u.Path))
	if err != nil {
		m.setStatus("not a git repository", true)
		return nil
	}
	openDir := filepath.Dir(path)
	if st, e := os.Stat(path); e == nil && st.IsDir() {
		openDir = path
	}
	repo, err := localgit.Open(context.Background(), openDir)
	if err != nil {
		m.setStatus("not a git repository", true)
		return nil
	}
	rel, err := filepath.Rel(repo.Root, path)
	if err != nil {
		m.setStatus("not a git repository", true)
		return nil
	}
	if history {
		return m.load("git:log/"+url.PathEscape(filepath.ToSlash(rel)), false)
	}
	if st, e := os.Stat(path); e == nil && st.IsDir() {
		return m.load("git:diff", false)
	}
	changed, _ := repo.WorkDiff(context.Background(), rel)
	if len(changed) > 0 {
		return m.load("git:diff/"+url.PathEscape(filepath.ToSlash(rel))+"?repo="+url.QueryEscape(repo.Root), false)
	}
	commits, e := repo.FileHistory(context.Background(), rel)
	if e != nil || len(commits) == 0 {
		m.setStatus("no file history", true)
		return nil
	}
	return m.load("git:"+commits[0].SHA+"?path="+url.QueryEscape(filepath.ToSlash(rel))+"&repo="+url.QueryEscape(repo.Root), false)
}

func (m *Model) blameCursor() tea.Cmd {
	u, err := url.Parse(m.cur.url)
	if err != nil {
		m.setStatus("gb needs a source line in a repository", true)
		return nil
	}
	var dir, path, rev string
	var line int
	if u.Scheme == "git" {
		ref, ok := localgit.ParseURL(m.cur.url)
		if !ok || ref.Kind != "commit" || ref.Path == "" || ref.Line == 0 {
			m.setStatus("gb needs a blamed source line", true)
			return nil
		}
		dir, path, rev, line = ref.Repo, ref.Path, ref.A, ref.Line
	} else if u.Scheme == "file" && m.cur.res != nil && m.cur.res.DocType == docs.Source {
		rowIndex := m.visual.cursor.line
		if rowIndex < 0 || rowIndex >= len(m.cur.res.SourceRows) || m.cur.res.SourceRows[rowIndex].Line == 0 {
			m.setStatus("cursor is not on a source line", true)
			return nil
		}
		abs, e := filepath.Abs(filepath.FromSlash(u.Path))
		if e != nil {
			m.setStatus("not a git repository", true)
			return nil
		}
		dir, path, rev, line = filepath.Dir(abs), abs, "HEAD", m.cur.res.SourceRows[rowIndex].Line
	} else {
		m.setStatus("gb works on local source lines", true)
		return nil
	}
	repo, err := localgit.Open(context.Background(), dir)
	if err != nil {
		m.setStatus("not a git repository", true)
		return nil
	}
	path = filepath.ToSlash(path)
	if u.Scheme == "file" {
		path, err = filepath.Rel(repo.Root, path)
		if err != nil {
			m.setStatus("not a git repository", true)
			return nil
		}
		path = filepath.ToSlash(path)
	}
	var b localgit.Blame
	if u.Scheme == "git" {
		b, err = repo.BlameParent(context.Background(), localgit.Blame{SHA: rev, Path: path, Line: line})
	} else {
		b, err = repo.BlameLine(context.Background(), rev, path, line)
	}
	if err != nil {
		m.setStatus("blame: "+err.Error(), true)
		return nil
	}
	fragment := strconv.Itoa(b.Line)
	return m.load("git:"+b.SHA+"?path="+url.QueryEscape(filepath.ToSlash(b.Path))+"&line="+fragment+"&repo="+url.QueryEscape(repo.Root)+"#L"+strconv.Itoa(b.Line), false)
}

func (m *Model) localGitStatus() string {
	if m.cur == nil {
		return ""
	}
	u, err := url.Parse(m.cur.url)
	if err != nil || u.Scheme != "file" {
		return ""
	}
	p, _ := filepath.Abs(filepath.FromSlash(u.Path))
	openDir := filepath.Dir(p)
	if st, e := os.Stat(p); e == nil && st.IsDir() {
		openDir = p
	}
	r, err := localgit.Open(context.Background(), openDir)
	if err != nil {
		return ""
	}
	name, branch, err := r.RootStatus(context.Background())
	if err != nil {
		return ""
	}
	var s strings.Builder
	s.WriteString(name + " " + branch)
	if _, e := os.Stat(p); e == nil {
		if diff, e := r.WorkDiff(context.Background(), mustRel(r.Root, p)); e == nil && len(diff) > 0 {
			s.WriteString(" modified")
		}
	}
	return s.String()
}

func mustRel(root, path string) string { p, _ := filepath.Rel(root, path); return p }
