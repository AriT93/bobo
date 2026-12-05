package secrets

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const fakePW = "FAKE-PW-do-not-leak"

// fakeOp installs a shell script named op on PATH. It logs argv to
// argv.log and answers from testdata according to MODE.
func fakeOp(t *testing.T, mode string) (argvLog string) {
	t.Helper()
	dir := t.TempDir()
	td, _ := filepath.Abs("testdata")
	argvLog = filepath.Join(dir, "argv.log")
	script := `#!/bin/sh
echo "$@" >> "` + argvLog + `"
case "$MODE" in
signedout)
  echo "[ERROR] 2026/11/27 11:51:45 you are not currently signed in. Please run 'op signin'" >&2
  echo "` + fakePW + `"   # stdout noise that must never reach an error
  exit 1;;
locked)
  echo "[ERROR] 2026/11/27 11:51:45 connecting to desktop app: cannot connect to 1Password app, make sure it is running" >&2
  exit 1;;
broken)
  echo "[ERROR] 2026/11/27 11:51:45 something odd: ` + fakePW + `" >&2
  echo "` + fakePW + `"
  exit 1;;
esac
case "$1" in
--version) echo 2.31.1;;
whoami) echo '{"url":"https://my.1password.example","user_uuid":"u"}';;
item)
  case "$2" in
  list) cat "` + td + `/list.json";;
  get)
    case "$*" in
    *--otp*) echo 123456;;
    *--fields*) cat "` + td + `/fields.json";;
    esac;;
  esac;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "op"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("MODE", mode)
	return argvLog
}

func TestSecretNeverPrints(t *testing.T) {
	s := Secret(fakePW)
	for _, got := range []string{
		fmt.Sprint(s), fmt.Sprintf("%v %+v %#v %s %q %x", s, s, s, s, s, s),
		fmt.Sprint(Credentials{Username: "u", Password: s}),
		fmt.Sprintf("%+v", Credentials{Username: "u", Password: s}),
		fmt.Sprintf("%#v", &Credentials{Password: s}),
	} {
		if strings.Contains(got, fakePW) {
			t.Errorf("secret leaked: %s", got)
		}
	}
	if s.Reveal() != fakePW {
		t.Error("Reveal broken")
	}
}

func TestFindMatchesAndRanks(t *testing.T) {
	fakeOp(t, "ok")
	items, err := (&Client{}).Find(context.Background(), Lookup{URL: "https://www.example.com/signin?x=1"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, it := range items {
		ids = append(ids, it.ID)
	}
	// Exact host first; then same-site by title. "Evil" and "Other" excluded.
	want := "aaa111,eee555,bbb222" // Example Main exact; Bare (example.com) and Example Sub are same-site
	if strings.Join(ids, ",") != want {
		t.Errorf("got %v want %s", ids, want)
	}
	if items[0].Rank != 0 || items[1].Rank != 1 {
		t.Errorf("ranks: %+v", items)
	}
	if none, _ := (&Client{}).Find(context.Background(), Lookup{URL: "https://nothing.test/"}); len(none) != 0 {
		t.Errorf("unexpected matches: %+v", none)
	}
	if none, _ := (&Client{}).Find(context.Background(), Lookup{URL: "file:///tmp/x.html"}); len(none) != 0 {
		t.Errorf("file URL matched: %+v", none)
	}
}

func TestCredentialsAndArgv(t *testing.T) {
	argv := fakeOp(t, "ok")
	c := &Client{}
	cr, err := c.Credentials(context.Background(), Item{ID: "aaa111"})
	if err != nil {
		t.Fatal(err)
	}
	if cr.Username != "alice@example.test" || cr.Password.Reveal() != fakePW {
		t.Errorf("bad creds: %v", cr)
	}
	if _, err := c.OTP(context.Background(), Item{ID: "aaa111"}); err != nil {
		t.Fatal(err)
	}
	log, _ := os.ReadFile(argv)
	if strings.Contains(string(log), fakePW) || strings.Contains(string(log), "123456") {
		t.Errorf("secret in argv: %s", log)
	}
	if _, err := c.Credentials(context.Background(), Item{ID: "--reveal"}); err == nil {
		t.Error("option-like id accepted")
	}
}

func TestSingleFieldObject(t *testing.T) {
	f, err := parseFields([]byte(`{"id":"password","label":"password","value":"x"}`))
	if err != nil || len(f) != 1 || f[0].Value != "x" {
		t.Errorf("%+v %v", f, err)
	}
}

func TestNotSignedIn(t *testing.T) {
	for _, mode := range []string{"signedout", "locked"} {
		fakeOp(t, mode)
		c := &Client{}
		st := c.Check(context.Background())
		if st.SignedIn || st.Detail == "" {
			t.Errorf("%s: status %+v", mode, st)
		}
		if _, err := c.Find(context.Background(), Lookup{URL: "https://example.com"}); !errors.Is(err, ErrNotSignedIn) {
			t.Errorf("%s: Find err = %v", mode, err)
		}
		_, err := c.Credentials(context.Background(), Item{ID: "aaa111"})
		if !errors.Is(err, ErrNotSignedIn) || strings.Contains(err.Error(), fakePW) {
			t.Errorf("%s: Credentials err = %v", mode, err)
		}
	}
}

func TestItemErrorNeverIncludesCommandOutput(t *testing.T) {
	fakeOp(t, "broken")
	_, err := (&Client{}).Credentials(context.Background(), Item{ID: "aaa111"})
	if err == nil || strings.Contains(err.Error(), fakePW) {
		t.Errorf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "op item get failed") || strings.Contains(err.Error(), "something odd") {
		t.Errorf("unsafe diagnostic: %v", err)
	}
}

func TestCheckSignedIn(t *testing.T) {
	fakeOp(t, "ok")
	st := (&Client{}).Check(context.Background())
	if !st.SignedIn || st.Version != "2.31.1" || st.Account == "" {
		t.Errorf("%+v", st)
	}
}

func TestNotInstalled(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	c := &Client{}
	if _, err := c.Find(context.Background(), Lookup{URL: "https://a.test"}); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("err = %v", err)
	}
	if st := c.Check(context.Background()); st.SignedIn || st.Detail == "" {
		t.Errorf("%+v", st)
	}
}

func TestNoPasswordKeepsUsername(t *testing.T) {
	// An item with only a username: the fake returns just that field.
	dir := t.TempDir()
	script := "#!/bin/sh\necho '[{\"id\":\"username\",\"label\":\"username\",\"purpose\":\"USERNAME\",\"value\":\"alice\"}]'\n"
	if err := os.WriteFile(filepath.Join(dir, "op"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	cr, err := (&Client{}).Credentials(context.Background(), Item{ID: "aaa111"})
	if !errors.Is(err, ErrNoPassword) || cr.Username != "alice" {
		t.Errorf("cr=%v err=%v", cr, err)
	}
}
