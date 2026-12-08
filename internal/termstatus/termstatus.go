// Package termstatus builds Rex program status and resume reports.
package termstatus

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/xo/terminfo"
)

func Status(state, reason string) string {
	body := "state=" + state
	if reason != "" {
		body += ":msg=" + base64.StdEncoding.EncodeToString([]byte(reason))
	}
	return "\x1b]7501;" + body + "\x1b\\"
}

// Resume creates an OSC 7577 report. An empty token suppresses the report.
func Resume(argv []string, pid int, now time.Time, token string) string {
	if token == "" || len(argv) == 0 || pid <= 0 {
		return ""
	}
	args := make([]string, len(argv))
	for i, a := range argv {
		args[i] = base64.StdEncoding.EncodeToString([]byte(a))
	}
	body := fmt.Sprintf("pid=%d:time=%d:argv=%s", pid, now.Unix(), strings.Join(args, ","))
	sum := sha256.Sum256([]byte(body + ":" + token))
	return "\x1b]7577;" + body + fmt.Sprintf(":mac=%x", sum) + "\x1b\\"
}

func Clear(pid int, now time.Time, token string) string {
	if token == "" || pid <= 0 {
		return ""
	}
	body := fmt.Sprintf("pid=%d:time=%d:clear=1", pid, now.Unix())
	sum := sha256.Sum256([]byte(body + ":" + token))
	return "\x1b]7577;" + body + fmt.Sprintf(":mac=%x", sum) + "\x1b\\"
}

// WriteQuit synchronously sends the final idle state and resume clear report.
func WriteQuit(w io.Writer, pid int, now time.Time, token string) error {
	_, err := io.WriteString(w, Status("idle", "")+Clear(pid, now, token))
	return err
}

// SessionResume returns a resume report for a normal session or clears an
// earlier report when the current session is private.
func SessionResume(private bool, argv []string, pid int, now time.Time, token string) string {
	if private {
		return Clear(pid, now, token)
	}
	return Resume(argv, pid, now, token)
}

// SafeURL removes credentials and query strings containing credential-like keys.
func SafeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.User = nil
	for k := range u.Query() {
		switch strings.ToLower(k) {
		case "token", "access_token", "key", "sig", "signature", "password", "code":
			u.RawQuery = ""
			u.ForceQuery = false
			return u.String()
		}
	}
	return u.String()
}

func Allowed(stdoutIsTerminal bool, enabled bool, mode string, getenv func(string) string) bool {
	if !enabled || !stdoutIsTerminal || mode == "dump" || mode == "json" || mode == "serve" {
		return false
	}
	return getenv("TERM_PROGRAM") == "rex" || getenv("TERMINFO_PST") == "1"
}

func DefaultToken() string { return os.Getenv("OSC7577_TOKEN") }

func SupportsStatus() bool {
	if os.Getenv("TERM_PROGRAM") == "rex" {
		return true
	}
	ti, err := terminfo.LoadFromEnv()
	if err != nil {
		return false
	}
	return len(ti.ExtStringCapsShort()["Pst"]) != 0 || len(ti.ExtStringCaps()["Pst"]) != 0
}

func IsTempFileURL(raw, tempDir string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" {
		return false
	}
	if os.TempDir() != "" {
		tempDir = os.TempDir()
	}
	if tempDir == "" {
		return false
	}
	p, err := filepath.Abs(filepath.Clean(u.Path))
	if err != nil {
		return false
	}
	d, err := filepath.Abs(filepath.Clean(tempDir))
	if err != nil {
		return false
	}
	return p == d || strings.HasPrefix(p, d+string(filepath.Separator))
}
