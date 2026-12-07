package forge

import "testing"

func TestParseURL(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	gh := func(r Ref) Ref { r.Host, r.Owner, r.Repo = "github.com", "octo", "repo"; return r }
	for _, tt := range []struct {
		name string
		raw  string
		want Ref
		ok   bool
	}{
		{"gh pr", "https://github.com/octo/repo/pull/12", gh(Ref{Kind: KindPR, Number: 12}), true},
		{"gh pr trailing slash", "https://github.com/octo/repo/pull/12/", gh(Ref{Kind: KindPR, Number: 12}), true},
		{"gh pr diff suffix", "https://github.com/octo/repo/pull/12.diff", gh(Ref{Kind: KindPR, Number: 12}), true},
		{"gh pr files", "https://github.com/octo/repo/pull/12/files", gh(Ref{Kind: KindPR, Number: 12}), true},
		{"gh version range", "https://github.com/octo/repo/pull/12/files/abc..HEAD", gh(Ref{Kind: KindPR, Number: 12, Base: "abc", Head: "HEAD"}), true},
		{"gh pr files fragment", "https://github.com/octo/repo/pull/12/files#diff-abc", gh(Ref{Kind: KindPR, Number: 12, Fragment: "diff-abc"}), true},
		{"gh pr commits", "https://github.com/octo/repo/pull/12/commits", gh(Ref{Kind: KindPR, Number: 12}), true},
		{"gh pr commit", "https://github.com/octo/repo/pull/12/commits/" + sha, gh(Ref{Kind: KindCommit, Number: 12, SHA: sha}), true},
		{"gh pr commit upper", "https://github.com/octo/repo/pull/12/commits/" + "ABCDEF1", gh(Ref{Kind: KindCommit, Number: 12, SHA: "abcdef1"}), true},
		{"gh commit", "https://github.com/octo/repo/commit/" + sha, gh(Ref{Kind: KindCommit, SHA: sha}), true},
		{"gh blob", "https://github.com/octo/repo/blob/main/src/file.go", gh(Ref{Kind: KindFile, Ref: "main", Path: "src/file.go"}), true},
		{"ghe blob query path commit", "https://ghe.example.com/octo/repo/commit/" + sha + "?path=src%2Ffile.go", Ref{Host: "ghe.example.com", Owner: "octo", Repo: "repo", Kind: KindCommit, SHA: sha, Path: "src/file.go"}, true},
		{"gh commit diff", "https://github.com/octo/repo/commit/" + sha + ".diff", gh(Ref{Kind: KindCommit, SHA: sha}), true},
		{"gh compare", "https://github.com/octo/repo/compare/main...feature", gh(Ref{Kind: KindCompare, Base: "main", Head: "feature", ThreeDot: true}), true},
		{"gh compare two dots", "https://github.com/octo/repo/compare/v1.0..v1.1", gh(Ref{Kind: KindCompare, Base: "v1.0", Head: "v1.1"}), true},
		{"gh compare slash branch", "https://github.com/octo/repo/compare/main...feat/x.diff", gh(Ref{Kind: KindCompare, Base: "main", Head: "feat/x", ThreeDot: true}), true},
		{"gh compare escaped slash branch", "https://github.com/octo/repo/compare/main...feat%2Fx", gh(Ref{Kind: KindCompare, Base: "main", Head: "feat/x", ThreeDot: true}), true},
		{"gh compare fragment", "https://github.com/octo/repo/compare/a...b#x", gh(Ref{Kind: KindCompare, Base: "a", Head: "b", ThreeDot: true, Fragment: "x"}), true},
		{"ghe pr", "https://ghe.example.com/octo/repo/pull/3", Ref{Host: "ghe.example.com", Owner: "octo", Repo: "repo", Kind: KindPR, Number: 3}, true},
		{"ghe host case", "https://GHE.example.com/octo/repo/pull/3", Ref{Host: "ghe.example.com", Owner: "octo", Repo: "repo", Kind: KindPR, Number: 3}, true},
		{"forgejo pr", "https://git.example.org/octo/repo/pulls/7", Ref{Host: "git.example.org", Owner: "octo", Repo: "repo", Kind: KindPR, Number: 7}, true},
		{"forgejo pr files diff", "https://git.example.org/octo/repo/pulls/7/files.diff", Ref{Host: "git.example.org", Owner: "octo", Repo: "repo", Kind: KindPR, Number: 7}, true},
		{"forgejo pr commit", "https://git.example.org/octo/repo/pulls/7/commits/" + sha, Ref{Host: "git.example.org", Owner: "octo", Repo: "repo", Kind: KindCommit, Number: 7, SHA: sha}, true},
		{"forgejo commit", "https://git.example.org/octo/repo/commit/" + sha, Ref{Host: "git.example.org", Owner: "octo", Repo: "repo", Kind: KindCommit, SHA: sha}, true},
		{"forgejo branch source", "https://git.example.org/octo/repo/src/branch/feature/main/src/file.go", Ref{Host: "git.example.org", Owner: "octo", Repo: "repo", Kind: KindFile, Ref: "feature", Path: "main/src/file.go"}, true},
		{"forgejo commit source", "https://git.example.org/octo/repo/src/commit/" + sha + "/src/file.go", Ref{Host: "git.example.org", Owner: "octo", Repo: "repo", Kind: KindFile, Ref: sha, Path: "src/file.go"}, true},
		{"forgejo tag source", "https://git.example.org/octo/repo/src/tag/v1.2/src/file.go", Ref{Host: "git.example.org", Owner: "octo", Repo: "repo", Kind: KindFile, Ref: "v1.2", Path: "src/file.go"}, true},
		{"forgejo compare", "https://git.example.org/octo/repo/compare/a..b", Ref{Host: "git.example.org", Owner: "octo", Repo: "repo", Kind: KindCompare, Base: "a", Head: "b"}, true},
		{"gh short", "gh:octo/repo#42", Ref{Host: "github.com", Owner: "octo", Repo: "repo", Kind: KindPR, Number: 42}, true},
		{"gh short zero", "gh:octo/repo#0", Ref{}, false},
		{"gh short no number", "gh:octo/repo", Ref{}, false},
		{"blob no path", "https://github.com/octo/repo/blob/main", Ref{}, false},
		{"tree", "https://github.com/octo/repo/tree/main", Ref{}, false},
		{"repo root", "https://github.com/octo/repo", Ref{}, false},
		{"issue", "https://github.com/octo/repo/issues/5", Ref{}, false},
		{"pr not a number", "https://github.com/octo/repo/pull/abc", Ref{}, false},
		{"pr zero", "https://github.com/octo/repo/pull/0", Ref{}, false},
		{"pr extra segment", "https://github.com/octo/repo/pull/1/checks", Ref{}, false},
		{"pr commit bad sha", "https://github.com/octo/repo/pull/1/commits/zzzzzzz", Ref{}, false},
		{"commit short sha", "https://github.com/octo/repo/commit/abc", Ref{}, false},
		{"commit extra", "https://github.com/octo/repo/commit/" + sha + "/x", Ref{}, false},
		{"compare no base", "https://github.com/octo/repo/compare/...main", Ref{}, false},
		{"compare no head", "https://github.com/octo/repo/compare/main...", Ref{}, false},
		{"compare no dots", "https://github.com/octo/repo/compare/main", Ref{}, false},
		{"compare traversal", "https://github.com/octo/repo/compare/main...../../user", Ref{}, false},
		{"compare dot segment", "https://github.com/octo/repo/compare/main...feature/../user", Ref{}, false},
		{"compare empty", "https://github.com/octo/repo/compare/", Ref{}, false},
		{"http", "http://github.com/octo/repo/pull/1", Ref{}, false},
		{"no host", "/octo/repo/pull/1", Ref{}, false},
		{"bare path", "octo/repo/pull/1", Ref{}, false},
		{"userinfo", "https://user@github.com/octo/repo/pull/1", Ref{}, false},
		{"not a url", "not a url", Ref{}, false},
		{"empty", "", Ref{}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := ParseURL(tt.raw)
			if ok != tt.ok || got != tt.want {
				t.Errorf("ParseURL(%q) = %+v, %v; want %+v, %v", tt.raw, got, ok, tt.want, tt.ok)
			}
		})
	}
}
