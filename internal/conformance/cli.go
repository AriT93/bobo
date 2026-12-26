package conformance

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Options are the flags common to the conformance commands.
type Options struct {
	Filter  Filter
	Workers int
	Timeout time.Duration
	Cache   string
}

type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(s string) error { *l = append(*l, s); return nil }

// Main parses the common flags, calls run, prints the totals and then checks
// or updates the baseline. Commands register their own flags before calling.
// updateCommand is the shell command, from the repository root, that records
// new results.
func Main(updateCommand string, run func(Options) ([]Report, error)) {
	if err := mainErr(os.Stdout, flag.CommandLine, os.Args[1:], updateCommand, run); err != nil {
		fmt.Fprintln(os.Stderr, "conformance:", err)
		os.Exit(1)
	}
}

func mainErr(w io.Writer, fs *flag.FlagSet, args []string, updateCommand string, run func(Options) ([]Report, error)) error {
	var o Options
	fs.Var((*stringList)(&o.Filter.Paths), "path", "only tests containing `substring` (repeatable)")
	fs.Var((*stringList)(&o.Filter.Features), "feature", "only test262 tests with `feature` (repeatable)")
	fs.Var((*stringList)(&o.Filter.SkipFeatures), "skip-feature", "skip test262 tests with `feature` (repeatable)")
	fs.IntVar(&o.Workers, "workers", 0, "parallel tests (default: number of CPUs)")
	fs.DurationVar(&o.Timeout, "timeout", 30*time.Second, "time limit for one test262 test")
	check := fs.Bool("check", false, "fail if the results differ from the baseline")
	update := fs.Bool("update", false, "write the results to the baseline")
	verbose := fs.Bool("v", false, "print every failure and why")
	dir := fs.String("baseline", "", "baseline directory (default: internal/conformance in this repository)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected argument %q", fs.Arg(0))
	}
	if *check && *update {
		return errors.New("-check and -update exclude each other")
	}
	if (*check || *update) && o.Filter.Active() {
		return errors.New("-check and -update need an unfiltered run")
	}
	var err error
	if *dir == "" && (*check || *update) {
		if *dir, err = findDir(); err != nil {
			return err
		}
	}
	if o.Cache, err = CacheDir(); err != nil {
		return err
	}
	start := time.Now()
	reports, err := run(o)
	if err != nil {
		return err
	}
	for _, r := range reports {
		if *verbose && !r.CountOnly {
			for _, c := range r.Cases {
				if !c.Pass {
					fmt.Fprintf(w, "FAIL %s %s: %s\n", r.Suite, c.ID, c.Detail)
				}
			}
		}
	}
	for _, r := range reports {
		fmt.Fprintf(w, "%-32s %6d/%d\n", r.Suite, r.Passed(), len(r.Cases))
	}
	fmt.Fprintf(w, "ran in %s\n", time.Since(start).Round(time.Millisecond))
	switch {
	case *update:
		return Update(*dir, reports)
	case *check:
		return Check(w, *dir, updateCommand, reports)
	}
	return nil
}

// findDir looks upward from the working directory for internal/conformance.
func findDir() (string, error) {
	d, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		p := filepath.Join(d, "internal", "conformance")
		if _, err := os.Stat(filepath.Join(p, "pins.go")); err == nil {
			return p, nil
		}
		if filepath.Dir(d) == d {
			return "", errors.New("not inside the bobo repository; use -baseline")
		}
		d = filepath.Dir(d)
	}
}
