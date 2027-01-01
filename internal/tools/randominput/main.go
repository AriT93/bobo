// randominput types random keys into bobo with Bombadil and checks that it
// does not crash, exit with an error or draw a broken screen.
//
// bobo has keys that run shell commands and write files, and random keys reach
// them. bobo therefore only runs in a container without network access and
// without any host folder other than the test files.
package main

import (
	"archive/zip"
	"bufio"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	version = "v0.9.0"
	// quiescence is longer than the 50 ms that bobo waits after Esc for the
	// rest of a key code. With faster keys bobo holds back all input after the
	// first Esc, and the run stays in one prompt.
	quiescence = "60"
	// minScreens is the least number of different bottom lines in a run that
	// tested something. Good one-minute runs have more than 100.
	minScreens = 30
)

var checksums = map[string]string{
	"amd64": "8c5d4a2963a2856931f3251630c5627b8b5e84cd1c5f02f0198f6db23c00b7a4",
	"arm64": "8e3203b60dd072436373b087e6d6da889460052a0b173ef75400a051bfbd8ba7",
}

//go:embed spec.ts pages
var files embed.FS

type run struct {
	page          string
	columns, rows int
}

func (r run) name() string {
	return fmt.Sprintf("%s-%dx%d", strings.NewReplacer(".", "-").Replace(r.page), r.columns, r.rows)
}

var runs = []run{
	{"index.html", 80, 24}, {"long.html", 120, 48}, {"book.epub", 80, 24},
	{"table.html", 80, 24}, {"form.html", 120, 48}, {"long.html", 20, 5},
	{"book.epub", 20, 5}, {"notes.md", 80, 24}, {"book.epub", 120, 48},
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := start(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "randominput:", err)
		stop()
		os.Exit(1)
	}
}

func start(ctx context.Context) error {
	limit := flag.Duration("time", time.Minute, "length of each run")
	parallel := flag.Int("parallel", 3, "runs at the same time; each uses up to 2 CPUs")
	image := flag.String("image", "debian:bookworm-slim", "container image; docker pulls it if it is missing")
	flag.Parse()
	if flag.NArg() != 0 || *parallel < 1 || *limit < time.Second {
		return errors.New("usage: randominput [-time 1m] [-parallel 3] [-image name]")
	}
	dir, err := os.MkdirTemp("", "bobo-randominput-")
	if err != nil {
		return err
	}
	if err := prepare(ctx, dir); err != nil {
		return errors.Join(err, os.RemoveAll(dir))
	}

	results := make([]error, len(runs))
	slots := make(chan struct{}, *parallel)
	var wg sync.WaitGroup
	for i, r := range runs {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() != nil {
				results[i] = ctx.Err()
				return
			}
			var c coverage
			c, results[i] = test(ctx, dir, *image, r, *limit)
			status := "ok"
			if results[i] != nil {
				status = "FAIL: " + results[i].Error()
			}
			fmt.Printf("%-22s %5d steps %4d screens  %s\n", r.name(), c.steps, len(c.screens), status)
		})
	}
	wg.Wait()
	if errors.Join(results...) != nil {
		return fmt.Errorf("some runs failed; logs and traces are in %s", dir)
	}
	return os.RemoveAll(dir)
}

// prepare fills dir with bobo, Bombadil, the specification and the pages.
func prepare(ctx context.Context, dir string) error {
	if err := os.CopyFS(dir, files); err != nil {
		return err
	}
	if err := writeBook(filepath.Join(dir, "pages", "book.epub")); err != nil {
		return err
	}
	build := exec.CommandContext(ctx, "go", "build", "-o", filepath.Join(dir, "bobo"), "github.com/AriT93/bobo/cmd/bobo")
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS=linux", "GOARCH="+runtime.GOARCH)
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("build bobo: %w\n%s", err, out)
	}
	if err := fetchBombadil(ctx, filepath.Join(dir, "bombadil")); err != nil {
		return err
	}
	// The container user is not the owner of dir.
	return os.Chmod(dir, 0o755)
}

// fetchBombadil copies the pinned Bombadil to path. It keeps the download in
// the user's cache folder and checks it on every use.
func fetchBombadil(ctx context.Context, path string) error {
	sum, ok := checksums[runtime.GOARCH]
	if !ok {
		return fmt.Errorf("no Bombadil build for %s", runtime.GOARCH)
	}
	cache, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	cached := filepath.Join(cache, "bobo-randominput", "bombadil-"+version+"-"+runtime.GOARCH)
	data, err := os.ReadFile(cached)
	if err != nil || !matches(data, sum) {
		arch := map[string]string{"amd64": "x86_64", "arm64": "aarch64"}[runtime.GOARCH]
		url := "https://github.com/antithesishq/bombadil/releases/download/" + version + "/bombadil-" + arch + "-linux"
		fmt.Println("downloading", url)
		if data, err = download(ctx, url); err != nil {
			return err
		}
		if !matches(data, sum) {
			return fmt.Errorf("%s: wrong SHA-256", url)
		}
		if err := os.MkdirAll(filepath.Dir(cached), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(cached, data, 0o600); err != nil {
			return err
		}
	}
	return os.WriteFile(path, data, 0o755)
}

func matches(data []byte, sum string) bool {
	got := sha256.Sum256(data)
	return hex.EncodeToString(got[:]) == sum
}

func download(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 64<<20))
}

func test(ctx context.Context, dir, image string, r run, limit time.Duration) (coverage, error) {
	out := filepath.Join(dir, "out-"+r.name())
	if err := os.Mkdir(out, 0o700); err != nil {
		return coverage{}, err
	}
	// The container user writes the trace here.
	if err := os.Chmod(out, 0o777); err != nil {
		return coverage{}, err
	}
	log, err := os.Create(filepath.Join(dir, r.name()+".log"))
	if err != nil {
		return coverage{}, err
	}
	defer log.Close()
	cmd := container(ctx, dir, out, image, r.name(), "bombadil", "terminal", "test",
		"--specification", "/t/spec.ts", "--quiescence-timeout-ms", quiescence,
		"--time-limit", fmt.Sprintf("%ds", int(limit.Seconds())),
		"--columns", fmt.Sprint(r.columns), "--rows", fmt.Sprint(r.rows),
		"--output-path", "/out/trace",
		"bobo", "-engine", "http", "-private", "/t/pages/"+r.page)
	cmd.Stdout, cmd.Stderr = log, log
	failed := cmd.Run()
	var exit *exec.ExitError
	if errors.As(failed, &exit) && exit.ExitCode() == 2 {
		failed = errors.New("a property was violated")
	}

	c, err := readTrace(container(ctx, dir, out, image, r.name(), "bombadil", "trace", "/out/trace", "--json", "--screen"))
	if failed != nil {
		return c, failed
	}
	if err != nil {
		return c, fmt.Errorf("read trace: %w", err)
	}
	return c, c.check()
}

func container(ctx context.Context, dir, out, image, name string, args ...string) *exec.Cmd {
	name = fmt.Sprintf("bobo-randominput-%d-%s", os.Getpid(), name)
	cmd := exec.CommandContext(ctx, "docker", append([]string{
		"run", "--rm", "--name", name, "--network", "none", "--read-only",
		"--user", "65534:65534", "--cap-drop", "ALL", "--security-opt", "no-new-privileges",
		"--memory", "2g", "--memory-swap", "2g", "--cpus", "2", "--pids-limit", "256",
		"--tmpfs", "/tmp:rw,size=256m,mode=1777", "--tmpfs", "/home/t:rw,size=256m,mode=1777",
		"-e", "HOME=/home/t", "-e", "TERM=xterm-256color", "-e", "COLORTERM=truecolor", "-e", "LANG=C.UTF-8",
		"-v", filepath.Join(dir, "bombadil") + ":/usr/local/bin/bombadil:ro",
		"-v", filepath.Join(dir, "bobo") + ":/usr/local/bin/bobo:ro",
		"-v", filepath.Join(dir, "spec.ts") + ":/t/spec.ts:ro",
		"-v", filepath.Join(dir, "pages") + ":/t/pages:ro",
		"-v", out + ":/out", "-w", "/home/t", image,
	}, args...)...)
	cmd.Cancel = func() error {
		// Ending the docker client does not end the container.
		return errors.Join(exec.Command("docker", "rm", "-f", name).Run(), cmd.Process.Kill())
	}
	return cmd
}

func readTrace(cmd *exec.Cmd) (coverage, error) {
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return coverage{}, err
	}
	if err := cmd.Start(); err != nil {
		return coverage{}, err
	}
	c, err := measure(pipe)
	if err != nil {
		_, _ = io.Copy(io.Discard, pipe)
	}
	return c, errors.Join(err, cmd.Wait())
}

// coverage tells how much of bobo a run reached.
type coverage struct {
	steps   int
	screens map[string]bool
}

func (c coverage) check() error {
	if len(c.screens) < minScreens {
		return fmt.Errorf("only %d different screens, want at least %d: the run tested too little", len(c.screens), minScreens)
	}
	return nil
}

var (
	escapes = regexp.MustCompile(`\x1b\[[0-9;?]*[A-Za-z]`)
	digits  = regexp.MustCompile(`[0-9]+`)
)

// measure counts the different bottom lines in a trace. Text after a colon is
// left out: typing into one prompt is still the same screen.
func measure(r io.Reader) (coverage, error) {
	c := coverage{screens: map[string]bool{}}
	in := bufio.NewScanner(r)
	in.Buffer(nil, 16<<20)
	for in.Scan() {
		var state struct {
			Screen string `json:"screen"`
		}
		if err := json.Unmarshal(in.Bytes(), &state); err != nil {
			return c, err
		}
		if state.Screen == "" {
			continue // the record of how the run ended
		}
		c.steps++
		text := strings.TrimSpace(escapes.ReplaceAllString(state.Screen, ""))
		line := text[strings.LastIndex(text, "\n")+1:]
		line, _, _ = strings.Cut(line, ":")
		c.screens[strings.TrimSpace(digits.ReplaceAllString(line, "N"))] = true
	}
	return c, in.Err()
}

// writeBook writes a small EPUB with linked chapters.
func writeBook(path string) error {
	const (
		chapters = 8
		head     = `<?xml version="1.0"?><html xmlns="http://www.w3.org/1999/xhtml" xmlns:epub="http://www.idpf.org/2007/ops"><head><title>x</title></head><body>`
	)
	var items, spine, nav strings.Builder
	parts := [][2]string{
		{"mimetype", "application/epub+zip"},
		{"META-INF/container.xml", `<?xml version="1.0"?><container version="1.0" xmlns="urn:oasis:names:tc:opendocument:xmlns:container"><rootfiles><rootfile full-path="c.opf" media-type="application/oebps-package+xml"/></rootfiles></container>`},
	}
	for i := range chapters {
		fmt.Fprintf(&items, `<item id="c%d" href="c%[1]d.xhtml" media-type="application/xhtml+xml"/>`, i)
		fmt.Fprintf(&spine, `<itemref idref="c%d"/>`, i)
		fmt.Fprintf(&nav, `<li><a href="c%d.xhtml">Chapter %[1]d</a></li>`, i)
		text := "<p>" + strings.Repeat("Some text for the chapter with 日本語 in it. ", 12) + fmt.Sprintf(`<a href="c%d.xhtml">next</a></p>`, (i+1)%chapters)
		parts = append(parts, [2]string{fmt.Sprintf("c%d.xhtml", i), head + fmt.Sprintf("<h1>Chapter %d</h1>", i) + strings.Repeat(text, 6) + "</body></html>"})
	}
	parts = append(parts,
		[2]string{"nav.xhtml", head + `<nav epub:type="toc"><ol>` + nav.String() + "</ol></nav></body></html>"},
		[2]string{"c.opf", `<?xml version="1.0"?><package xmlns="http://www.idpf.org/2007/opf" version="3.0" unique-identifier="i"><metadata xmlns:dc="http://purl.org/dc/elements/1.1/"><dc:identifier id="i">test-1</dc:identifier><dc:title>Test book</dc:title><dc:creator>Nobody</dc:creator><dc:language>en</dc:language></metadata><manifest><item id="nav" href="nav.xhtml" media-type="application/xhtml+xml" properties="nav"/>` + items.String() + "</manifest><spine>" + spine.String() + "</spine></package>"})

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	z := zip.NewWriter(f)
	for _, p := range parts {
		w, err := z.Create(p[0])
		if err != nil {
			return err
		}
		if _, err := io.WriteString(w, p[1]); err != nil {
			return err
		}
	}
	return errors.Join(z.Close(), f.Close())
}
