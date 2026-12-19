package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"time"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "gh-issue-sync:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	flags := flag.NewFlagSet("gh-issue-sync", flag.ContinueOnError)
	// Flag errors can include the original arguments. Report a fixed message instead.
	flags.SetOutput(io.Discard)
	ghHost := flags.String("github-host", "api.github.com", "GitHub API host")
	ghRepo := flags.String("github-repo", "AriT93/bobo", "GitHub owner/repo")
	fjHost := flags.String("forgejo-host", "git.turetzky.org", "Forgejo API host")
	fjRepo := flags.String("forgejo-repo", "bobo/bobo", "Forgejo owner/repo")
	dryRun := flags.Bool("dry-run", false, "print planned actions without writing")
	closePRs := flags.Bool("close-prs", false, "comment on and close open GitHub pull requests")
	since := flags.Duration("since", 0, "maximum age of an issue at its first import (0 imports all ages)")
	switch err := flags.Parse(args); {
	case errors.Is(err, flag.ErrHelp):
		flags.SetOutput(out)
		flags.Usage()
		return nil
	case err != nil || flags.NArg() != 0 || *since < 0:
		return errors.New("invalid arguments (see -help)")
	}

	ghToken, fjToken := getenv("GH_SYNC_TOKEN"), getenv("FORGEJO_SYNC_TOKEN")
	if ghToken == "" || fjToken == "" {
		fmt.Fprintln(out, "Skipping GitHub issue sync because a sync token is missing.")
		return nil
	}
	gh, err := newAPI("GitHub", *ghHost, *ghRepo, ghToken)
	if err != nil {
		return err
	}
	fj, err := newAPI("Forgejo", *fjHost, *fjRepo, fjToken)
	if err != nil {
		return err
	}
	s := syncer{gh: gh, fj: fj, out: out, dryRun: *dryRun, closePRs: *closePRs}
	if *since > 0 {
		s.cutoff = time.Now().Add(-*since)
	}
	return s.sync(ctx)
}
