package secrets

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fakeCLI(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	bin := filepath.Join(dir, "keepassxc-cli")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return bin
}

func TestKeePassXCCLIFindAndCredentialsUseStdin(t *testing.T) {
	argsPath, inputPath := filepath.Join(t.TempDir(), "args"), filepath.Join(t.TempDir(), "input")
	bin := fakeCLI(t, `printf '%s\n' "$@" > "$ARGS_FILE"
cat > "$INPUT_FILE"
case "$1" in
 show) if [ "$2" = "--all" ]; then printf '[{"title":"Work/Example","username":"alice","url":"https://example.test/login","password":"pw","totp":"654321"}]'; else printf '{"title":"Work/Example","username":"alice","url":"https://example.test/login","password":"pw","totp":"654321"}'; fi ;;
esac`)
	t.Setenv("ARGS_FILE", argsPath)
	t.Setenv("INPUT_FILE", inputPath)
	c := &KeePassXCCLI{Bin: bin, Database: "/vault/db.kdbx", KeyFile: "/vault/key", password: "master"}
	items, err := c.Find(context.Background(), Lookup{URL: "https://example.test/path"})
	if err != nil || len(items) != 1 || items[0].Username != "alice" || items[0].Rank != 0 {
		t.Fatalf("items=%+v err=%v", items, err)
	}
	cred, err := c.Credentials(context.Background(), items[0])
	if err != nil || cred.Username != "alice" || cred.Password.Reveal() != "pw" {
		t.Fatalf("credentials=%+v err=%v", cred, err)
	}
	otp, err := c.OTP(context.Background(), items[0])
	if err != nil || otp.Reveal() != "654321" {
		t.Fatalf("otp=%v err=%v", otp, err)
	}
	input, _ := os.ReadFile(inputPath)
	if string(input) != "master\n" {
		t.Fatalf("password not sent on stdin: %q", input)
	}
	args, _ := os.ReadFile(argsPath)
	if strings.Contains(string(args), "master") || strings.Contains(string(args), "fixture-password") {
		t.Fatalf("secret in argv: %s", args)
	}
}

func TestKeePassXCCLIErrorsAreRedacted(t *testing.T) {
	bin := fakeCLI(t, "cat >/dev/null\necho 'wrong password SUPERSECRET' >&2\nexit 1")
	c := &KeePassXCCLI{Bin: bin, Database: "/db", password: "SUPERSECRET"}
	_, err := c.Find(context.Background(), Lookup{URL: "https://example.test"})
	if err != ErrNotSignedIn || strings.Contains(err.Error(), "SUPERSECRET") {
		t.Fatalf("error=%v", err)
	}
}
