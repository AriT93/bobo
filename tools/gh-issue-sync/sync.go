package main

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

const (
	sourceLabel       = "from-github"
	closeIssueMessage = "Closing because this issue was closed on the development tracker."
	closePRMessage    = "Thanks for the contribution. This repository is a read-only mirror. Please open a GitHub issue to discuss your change."
)

type account struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

type issue struct {
	Number  int64     `json:"number"`
	Title   string    `json:"title"`
	Body    string    `json:"body"`
	State   string    `json:"state"`
	URL     string    `json:"html_url"`
	User    account   `json:"user"`
	Created time.Time `json:"created_at"`
	PR      *struct{} `json:"pull_request"`
}

type comment struct {
	ID   int64   `json:"id"`
	Body string  `json:"body"`
	URL  string  `json:"html_url"`
	User account `json:"user"`
}

type label struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

type newIssue struct {
	Title  string  `json:"title"`
	Body   string  `json:"body"`
	Labels []int64 `json:"labels"`
}

type syncer struct {
	gh, fj           *api
	out              io.Writer
	dryRun, closePRs bool
	cutoff           time.Time
	botID            int64
}

func (s *syncer) sync(ctx context.Context) error {
	labelID, copies, err := s.findCopies(ctx)
	if err != nil {
		return err
	}
	issues, err := list[issue](ctx, s.gh, s.gh.repo+"/issues", url.Values{
		"state": {"all"}, "sort": {"created"}, "direction": {"asc"},
	})
	if err != nil {
		return fmt.Errorf("list GitHub issues: %w", err)
	}
	seen := make(map[int64]bool, len(issues))
	for _, gh := range issues {
		if gh.Number <= 0 {
			return fmt.Errorf("GitHub returned an invalid issue number")
		}
		if seen[gh.Number] {
			continue
		}
		seen[gh.Number] = true
		if gh.PR != nil {
			if s.closePRs && gh.State == "open" {
				if err := s.closePullRequest(ctx, gh.Number); err != nil {
					return fmt.Errorf("GitHub pull request #%d: %w", gh.Number, err)
				}
			}
			continue
		}

		fj, exists := copies[gh.Number]
		if !exists && !s.cutoff.IsZero() && gh.Created.Before(s.cutoff) {
			continue
		}
		if err := s.syncIssue(ctx, gh, fj, labelID); err != nil {
			return fmt.Errorf("GitHub issue #%d: %w", gh.Number, err)
		}
	}
	return nil
}

func (s *syncer) findCopies(ctx context.Context) (int64, map[int64]issue, error) {
	labels, err := list[label](ctx, s.fj, s.fj.repo+"/labels", nil)
	if err != nil {
		return 0, nil, fmt.Errorf("list Forgejo labels: %w", err)
	}
	copies := make(map[int64]issue)
	for _, l := range labels {
		if l.Name != sourceLabel {
			continue
		}
		if l.ID <= 0 {
			return 0, nil, fmt.Errorf("invalid sync label ID returned by Forgejo")
		}
		issues, err := list[issue](ctx, s.fj, s.fj.repo+"/issues", url.Values{
			"labels": {sourceLabel}, "state": {"all"}, "type": {"issues"},
		})
		if err != nil {
			return 0, nil, fmt.Errorf("list Forgejo sync issues: %w", err)
		}
		for _, item := range issues {
			if number := markedID(item.Body, "issue"); number > 0 {
				if item.Number <= 0 {
					return 0, nil, fmt.Errorf("invalid Forgejo issue number for GitHub issue #%d", number)
				}
				if previous, ok := copies[number]; ok && previous.Number != item.Number {
					return 0, nil, fmt.Errorf("more than one Forgejo copy of GitHub issue #%d", number)
				}
				copies[number] = item
			}
		}
		return l.ID, copies, nil
	}

	fmt.Fprintln(s.out, "Create Forgejo label from-github")
	if s.dryRun {
		return 0, copies, nil
	}
	var created label
	payload := map[string]string{"name": sourceLabel, "color": "#8250df"}
	_, err = s.fj.request(ctx, http.MethodPost, s.fj.repo+"/labels", nil, payload, &created)
	if err != nil {
		return 0, nil, fmt.Errorf("create Forgejo label: %w", err)
	}
	if created.ID <= 0 {
		return 0, nil, fmt.Errorf("invalid sync label ID returned by Forgejo")
	}
	return created.ID, copies, nil
}

func (s *syncer) syncIssue(ctx context.Context, gh, fj issue, labelID int64) error {
	if fj.Number == 0 {
		fmt.Fprintf(s.out, "Create Forgejo copy of GitHub issue #%d\n", gh.Number)
		if !s.dryRun {
			payload := newIssue{
				Title:  safeTitle(gh.Title, gh.Number),
				Body:   quotedCopy("issue", gh.Number, "Opened", gh.User.Login, gh.URL, gh.Body),
				Labels: []int64{labelID},
			}
			_, err := s.fj.request(ctx, http.MethodPost, s.fj.repo+"/issues", nil, payload, &fj)
			if err != nil {
				return fmt.Errorf("create Forgejo issue: %w", err)
			}
			if fj.Number <= 0 {
				return fmt.Errorf("invalid issue number returned by Forgejo")
			}
		}
	}

	ghPath := issuePath(s.gh, gh.Number)
	comments, err := list[comment](ctx, s.gh, ghPath+"/comments", nil)
	if err != nil {
		return fmt.Errorf("list GitHub comments: %w", err)
	}
	ack := fmt.Sprintf("Thanks — tracked as bobo #%d on the development tracker.", fj.Number)
	replies, err := s.findReplies(ctx, comments, ack, closeIssueMessage)
	if err != nil {
		return err
	}
	if !replies[ack] {
		if err := s.postReply(ctx, ghPath, gh.Number, ack, "Acknowledge"); err != nil {
			return err
		}
	}

	if err := s.copyComments(ctx, fj.Number, comments, replies); err != nil {
		return err
	}
	if fj.State == "closed" && gh.State == "open" {
		if !replies[closeIssueMessage] {
			if err := s.postReply(ctx, ghPath, gh.Number, closeIssueMessage, "Post closing comment on"); err != nil {
				return err
			}
		}
		return s.closeGitHub(ctx, ghPath, "issue", gh.Number)
	}
	return nil
}

func (s *syncer) copyComments(ctx context.Context, number int64, comments []comment, replies map[string]bool) error {
	path := issuePath(s.fj, number) + "/comments"
	copied := make(map[int64]bool)
	if number != 0 {
		existing, err := list[comment](ctx, s.fj, path, nil)
		if err != nil {
			return fmt.Errorf("list Forgejo comments: %w", err)
		}
		for _, c := range existing {
			copied[markedID(c.Body, "comment")] = true
		}
	}
	for _, c := range comments {
		if c.ID <= 0 {
			return fmt.Errorf("GitHub returned an invalid comment ID")
		}
		if copied[c.ID] || (replies[c.Body] && c.User.ID == s.botID) {
			continue
		}
		fmt.Fprintf(s.out, "Copy GitHub comment %d to Forgejo\n", c.ID)
		if !s.dryRun {
			body := quotedCopy("comment", c.ID, "Commented", c.User.Login, c.URL, c.Body)
			_, err := s.fj.request(ctx, http.MethodPost, path, nil, map[string]string{"body": body}, nil)
			if err != nil {
				return fmt.Errorf("copy GitHub comment %d: %w", c.ID, err)
			}
		}
		copied[c.ID] = true
	}
	return nil
}

func (s *syncer) closePullRequest(ctx context.Context, number int64) error {
	path := issuePath(s.gh, number)
	comments, err := list[comment](ctx, s.gh, path+"/comments", nil)
	if err != nil {
		return fmt.Errorf("list GitHub comments: %w", err)
	}
	replies, err := s.findReplies(ctx, comments, closePRMessage)
	if err != nil {
		return err
	}
	if !replies[closePRMessage] {
		if err := s.postReply(ctx, path, number, closePRMessage, "Post closing comment on"); err != nil {
			return err
		}
	}
	return s.closeGitHub(ctx, s.gh.repo+"/pulls/"+strconv.FormatInt(number, 10), "pull request", number)
}

func (s *syncer) findReplies(ctx context.Context, comments []comment, messages ...string) (map[string]bool, error) {
	found := make(map[string]bool)
	for _, c := range comments {
		for _, body := range messages {
			if c.Body != body {
				continue
			}
			// An unrelated GitHub user can post identical text. Only recognize our own replies.
			if s.botID == 0 {
				var bot account
				_, err := s.gh.request(ctx, http.MethodGet, "/user", nil, nil, &bot)
				if err != nil {
					return nil, fmt.Errorf("identify GitHub token account: %w", err)
				}
				if bot.ID <= 0 {
					return nil, fmt.Errorf("GitHub returned an invalid token account ID")
				}
				s.botID = bot.ID
			}
			if c.User.ID == s.botID {
				found[body] = true
			}
		}
	}
	return found, nil
}

func (s *syncer) postReply(ctx context.Context, issuePath string, number int64, body, action string) error {
	fmt.Fprintf(s.out, "%s GitHub #%d\n", action, number)
	if s.dryRun {
		return nil
	}
	_, err := s.gh.request(ctx, http.MethodPost, issuePath+"/comments", nil, map[string]string{"body": body}, nil)
	if err != nil {
		return fmt.Errorf("post GitHub comment: %w", err)
	}
	return nil
}

func (s *syncer) closeGitHub(ctx context.Context, path, kind string, number int64) error {
	fmt.Fprintf(s.out, "Close GitHub %s #%d\n", kind, number)
	if s.dryRun {
		return nil
	}
	_, err := s.gh.request(ctx, http.MethodPatch, path, nil, map[string]string{"state": "closed"}, nil)
	if err != nil {
		return fmt.Errorf("close GitHub %s: %w", kind, err)
	}
	return nil
}

func issuePath(a *api, number int64) string {
	return a.repo + "/issues/" + strconv.FormatInt(number, 10)
}
