// Package forge reads pull requests, commits and compares from GitHub,
// GitHub Enterprise and Forgejo (and Gitea). It returns metadata and unified
// diff text. It does not render anything.
package forge

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Kind is what a Ref names.
type Kind int

const (
	KindPR      Kind = iota // a pull request, with its files, or its commit list
	KindCommit              // one commit, alone or inside a pull request
	KindCompare             // the changes from Base to Head
	KindFile                // a repository file, for D: file history
)

// Ref names a pull request, commit or compare on one host.
type Ref struct {
	Host, Owner, Repo string
	Kind              Kind
	Number            int    // PR; also set for a commit inside a PR
	SHA               string // Commit, or a single commit inside a PR (…/pull/N/commits/SHA)
	Base, Head        string // Compare (A...B or A..B, keep which)
	Ref, Path         string // File URL revision and repository path
	ThreeDot          bool   // Compare: true for A...B, false for A..B
	Fragment          string // the URL fragment without "#"
}

var (
	ownerRE  = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)
	shaRE    = regexp.MustCompile(`^[0-9a-fA-F]{7,64}$`)
	shortRE  = regexp.MustCompile(`^gh:([A-Za-z0-9_.-]+)/([A-Za-z0-9_.-]+)#([0-9]+)$`)
	numberRE = regexp.MustCompile(`^[1-9][0-9]*$`)
)

// ParseURL recognises forge web URLs. It accepts https URLs with the
// host in the URL, for both the GitHub form (/pull/N) and the Forgejo form
// (/pulls/N), and the short form gh:OWNER/REPO#N for github.com. It does not
// know which hosts are forges, so a caller must check the host with For.
// A bare path without a host is not accepted.
func ParseURL(raw string) (Ref, bool) {
	raw = strings.TrimSpace(raw)
	if m := shortRE.FindStringSubmatch(raw); m != nil {
		n, err := strconv.Atoi(m[3])
		if err != nil || n < 1 {
			return Ref{}, false
		}
		return Ref{Host: "github.com", Owner: m[1], Repo: m[2], Kind: KindPR, Number: n}, true
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return Ref{}, false
	}
	p := strings.TrimSuffix(u.Path, ".diff")
	parts := strings.Split(strings.Trim(p, "/"), "/")
	if len(parts) < 3 || !ownerRE.MatchString(parts[0]) || !ownerRE.MatchString(parts[1]) {
		return Ref{}, false
	}
	r := Ref{Host: strings.ToLower(u.Host), Owner: parts[0], Repo: parts[1], Fragment: u.Fragment}
	if values, present := u.Query()["path"]; present {
		if len(values) != 1 || values[0] == "" {
			return Ref{}, false
		}
		r.Path = values[0]
	}
	rest := parts[3:]
	switch parts[2] {
	case "pull", "pulls":
		if len(rest) == 0 || !numberRE.MatchString(rest[0]) {
			return Ref{}, false
		}
		r.Number, _ = strconv.Atoi(rest[0])
		r.Kind = KindPR
		switch {
		case len(rest) == 1, len(rest) == 2 && rest[1] == "files", len(rest) == 2 && rest[1] == "commits":
		case len(rest) == 3 && rest[1] == "commits" && shaRE.MatchString(rest[2]):
			r.Kind, r.SHA = KindCommit, strings.ToLower(rest[2])
		case len(rest) == 3 && rest[1] == "files" && strings.Contains(rest[2], ".."):
			r.Base, r.Head, _ = strings.Cut(rest[2], "..")
		default:
			return Ref{}, false
		}
	case "commit":
		if len(rest) != 1 || !shaRE.MatchString(rest[0]) {
			return Ref{}, false
		}
		r.Kind, r.SHA = KindCommit, strings.ToLower(rest[0])
	case "blob":
		if len(rest) < 2 || rest[0] == "" {
			return Ref{}, false
		}
		r.Kind, r.Ref, r.Path = KindFile, rest[0], strings.Join(rest[1:], "/")
	case "src":
		if len(rest) < 3 || (rest[0] != "branch" && rest[0] != "commit" && rest[0] != "tag") || rest[1] == "" {
			return Ref{}, false
		}
		r.Kind, r.Ref, r.Path = KindFile, rest[1], strings.Join(rest[2:], "/")
	case "compare":
		if len(rest) == 0 {
			return Ref{}, false
		}
		spec := strings.Join(rest, "/")
		base, head, three := splitCompare(spec)
		if validateCompareRefs(base, head) != nil {
			return Ref{}, false
		}
		r.Kind, r.Base, r.Head, r.ThreeDot = KindCompare, base, head, three
	default:
		return Ref{}, false
	}
	return r, true
}

// splitCompare splits A...B or A..B. It reports whether the separator had
// three dots.
func splitCompare(spec string) (base, head string, three bool) {
	if a, b, ok := strings.Cut(spec, "..."); ok {
		return a, b, true
	}
	a, b, _ := strings.Cut(spec, "..")
	return a, b, false
}
