package cli

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/AriT93/bobo/internal/archive"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/reader"
	"github.com/AriT93/bobo/internal/siterules"
)

type dumpSnapshot struct {
	url, timestamp string
}

func validArchiveMode(mode string) bool {
	return mode == "off" || mode == "auto" || mode == "always"
}

func loadDumpPage(env *dumpIO, da *dumpAuth, target string, mode reader.Mode, width int, do dumpOpts, timeout, settle time.Duration, waitFor string, rule siterules.Rule) (*engine.Page, *reader.Parsed, *reader.Result, dumpSnapshot, error) {
	if rule.Settle != nil {
		settle = *rule.Settle
	}
	if rule.WaitFor != "" {
		waitFor = rule.WaitFor
	}
	load := func(u string) (*engine.Page, *reader.Parsed, *reader.Result, error) {
		p, parsed, res, err := env.loadRender(da, u, mode, width, do, timeout, settle, waitFor, rule)
		if p != nil && p.NeedsScript {
			fmt.Fprintf(env.errw, "bobo: %s: needs JavaScript, which this engine does not run; try -engine chrome\n", oneLine(u))
		}
		return p, parsed, res, err
	}
	var livePage *engine.Page
	var liveParsed *reader.Parsed
	var liveResult *reader.Result
	var liveErr error
	if do.archiveMode != "always" {
		destination, err := rule.Destination(target)
		if err != nil {
			return nil, nil, nil, dumpSnapshot{}, err
		}
		livePage, liveParsed, liveResult, liveErr = load(destination)
		gone := livePage != nil && (livePage.HTTPStatus == http.StatusNotFound || livePage.HTTPStatus == http.StatusGone)
		code := exitCode(liveErr)
		switch {
		case do.archiveMode != "auto", !archive.Eligible(target), code == 2, code == 5, da.err() != nil, liveErr == nil && !gone:
			return livePage, liveParsed, liveResult, dumpSnapshot{}, liveErr
		}
	}

	snapshotURL, timestamp, err := env.archive.Closest(env.context(), target, "")
	if err == nil {
		// The credentials belong to the live origin, never to the archive.
		da.begin("")
		p, parsed, res, replayErr := load(snapshotURL)
		if replayErr == nil && p.HTTPStatus >= 400 {
			replayErr = fmt.Errorf("archived copy returned HTTP %d", p.HTTPStatus)
		}
		if replayErr == nil || exitCode(replayErr) == 5 {
			return p, parsed, res, dumpSnapshot{snapshotURL, timestamp}, replayErr
		}
		err = fmt.Errorf("load archived copy: %w", replayErr)
	}
	if do.archiveMode == "always" {
		return nil, nil, nil, dumpSnapshot{}, err
	}
	if errors.Is(err, archive.ErrNoSnapshot) {
		fmt.Fprintf(env.errw, "bobo: %s: no archived copy\n", oneLine(target))
	} else {
		fmt.Fprintf(env.errw, "bobo: %s: archive fallback: %s\n", oneLine(target), oneLine(err.Error()))
	}
	return livePage, liveParsed, liveResult, dumpSnapshot{}, liveErr
}
