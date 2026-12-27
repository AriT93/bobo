package conformance

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Entry is one suite's line in the baseline.
type Entry struct {
	Suite  string `json:"suite"`
	Commit string `json:"commit"`
	Passed int    `json:"passed"`
	Total  int    `json:"total"`
}

// The baseline is dir/baseline.json. Each suite's expected failures are in
// dir/expected, one ID per line.
func baselinePath(dir string) string { return filepath.Join(dir, "baseline.json") }

func expectedPath(dir, suite string) string {
	return filepath.Join(dir, "expected", strings.ReplaceAll(suite, "/", "_")+".txt")
}

func readBaseline(dir string) ([]Entry, error) {
	data, err := os.ReadFile(baselinePath(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []Entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, fmt.Errorf("%s: %w", baselinePath(dir), err)
	}
	return entries, nil
}

func readExpected(dir, suite string) (map[string]bool, error) {
	f, err := os.Open(expectedPath(dir, suite))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	ids := map[string]bool{}
	s := bufio.NewScanner(f)
	s.Buffer(nil, 1<<20)
	for s.Scan() {
		if line := strings.TrimSuffix(s.Text(), "\r"); line != "" {
			ids[line] = true
		}
	}
	return ids, s.Err()
}

// discountVarying returns the reports with every test named in dir/varies.txt
// marked as failing. Their results depend on the platform, and one baseline
// has to hold on all of them.
func discountVarying(dir string, reports []Report) ([]Report, error) {
	data, err := os.ReadFile(filepath.Join(dir, "varies.txt"))
	if errors.Is(err, fs.ErrNotExist) {
		return reports, nil
	}
	if err != nil {
		return nil, err
	}
	varies := map[string]bool{}
	for line := range strings.Lines(string(data)) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			varies[line] = true
		}
	}
	reports = slices.Clone(reports)
	for i := range reports {
		reports[i].Cases = slices.Clone(reports[i].Cases)
		for j, c := range reports[i].Cases {
			if varies[c.ID] {
				reports[i].Cases[j].Pass = false
			}
		}
	}
	return reports, nil
}

// Update records the reports in the baseline, keeping other suites' entries.
func Update(dir string, reports []Report) error {
	entries, err := readBaseline(dir)
	if err != nil {
		return err
	}
	if reports, err = discountVarying(dir, reports); err != nil {
		return err
	}
	for _, r := range reports {
		e := Entry{r.Suite, r.Commit, r.Passed(), len(r.Cases)}
		if i := slices.IndexFunc(entries, func(o Entry) bool { return o.Suite == r.Suite }); i >= 0 {
			entries[i] = e
		} else {
			entries = append(entries, e)
		}
		if r.CountOnly {
			continue
		}
		var failed []string
		for _, c := range r.Cases {
			if !c.Pass {
				failed = append(failed, c.ID+"\n")
			}
		}
		slices.Sort(failed)
		path := expectedPath(dir, r.Suite)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(strings.Join(failed, "")), 0o644); err != nil {
			return err
		}
	}
	slices.SortFunc(entries, func(a, b Entry) int { return strings.Compare(a.Suite, b.Suite) })
	data, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(baselinePath(dir), append(data, '\n'), 0o644)
}

// maxListed limits how many test names are printed per suite.
const maxListed = 50

// shorten puts a failure reason on one line of bounded length.
func shorten(detail string) string {
	r := []rune(strings.Join(strings.Fields(detail), " "))
	if len(r) > 160 {
		return string(r[:160]) + "..."
	}
	return string(r)
}

func list(w io.Writer, heading string, ids []string) {
	if len(ids) == 0 {
		return
	}
	slices.Sort(ids)
	fmt.Fprintf(w, "  %d %s:\n", len(ids), heading)
	for i, id := range ids {
		if i == maxListed {
			fmt.Fprintf(w, "    ... and %d more\n", len(ids)-i)
			break
		}
		fmt.Fprintf(w, "    %s\n", id)
	}
}

// Check compares the reports with the baseline and writes what differs to w.
// It returns an error on a regression: a pass count dropped, a total or commit
// changed, or a test failed that is not an expected failure. It also returns an
// error when results improved, so that the gain is recorded before it can be
// lost. updateCommand is what records it.
func Check(w io.Writer, dir, updateCommand string, reports []Report) error {
	entries, err := readBaseline(dir)
	if err != nil {
		return err
	}
	if reports, err = discountVarying(dir, reports); err != nil {
		return err
	}
	var bad, stale []string
	for _, r := range reports {
		i := slices.IndexFunc(entries, func(e Entry) bool { return e.Suite == r.Suite })
		if i < 0 {
			fmt.Fprintf(w, "%s: not in the baseline\n", r.Suite)
			bad = append(bad, r.Suite)
			continue
		}
		e, passed, ok := entries[i], r.Passed(), true
		fail := func(format string, args ...any) {
			fmt.Fprintf(w, "%s: "+format+"\n", append([]any{r.Suite}, args...)...)
			ok = false
		}
		if e.Commit != r.Commit {
			fail("commit %s, baseline has %s", r.Commit, e.Commit)
		}
		if e.Total != len(r.Cases) {
			fail("total %d, baseline has %d", len(r.Cases), e.Total)
		}
		if passed < e.Passed {
			fail("passed %d, baseline has %d", passed, e.Passed)
		}
		var newFail, newPass []string
		if !r.CountOnly {
			expected, err := readExpected(dir, r.Suite)
			if err != nil {
				return err
			}
			for _, c := range r.Cases {
				switch {
				case !c.Pass && !expected[c.ID]:
					line := c.ID
					if c.Detail != "" {
						line += ": " + shorten(c.Detail)
					}
					newFail = append(newFail, line)
				case c.Pass && expected[c.ID]:
					newPass = append(newPass, c.ID)
				}
			}
			if len(newFail) > 0 {
				fail("%d tests fail that are not expected to", len(newFail))
			}
		}
		list(w, "newly failing", newFail)
		list(w, "newly passing", newPass)
		if !ok {
			bad = append(bad, r.Suite)
		} else if passed > e.Passed || len(newPass) > 0 {
			fmt.Fprintf(w, "%s: passed %d, baseline has %d\n", r.Suite, passed, e.Passed)
			stale = append(stale, r.Suite)
		}
	}
	if len(bad) > 0 {
		return fmt.Errorf("conformance check failed: %s", strings.Join(bad, ", "))
	}
	if len(stale) > 0 {
		return fmt.Errorf("the baseline is stale: %s improved. From the repository root, run\n\n\t%s\n\nand commit internal/conformance",
			strings.Join(stale, ", "), updateCommand)
	}
	return nil
}
