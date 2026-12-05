package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"git.turetzky.org/ari/bobo/internal/reader"
)

// redditChallenge is the text of a human-verification page. Its title is
// generic, so only the body text can trigger the check.
const redditChallenge = `<html><head><title>Reddit</title></head><body>
<h1>Prove your humanity</h1>
<p>Complete the check below to continue to the site.</p>
</body></html>`

// emptyChallenge is an interstitial with a title and no body text, as some
// Stack Overflow challenge pages render.
const emptyChallenge = `<html><head><title>Just a moment...</title></head><body></body></html>`

func TestRedditChallengeExits5(t *testing.T) {
	p, err := reader.Parse(redditChallenge, "https://www.reddit.com/r/golang/", "")
	if err != nil {
		t.Fatal(err)
	}
	_, err = renderDump(p, reader.Page, 80, dumpOpts{})
	if got := exitCode(err); got != 5 {
		t.Fatalf("exit %d, want 5 (err %v)", got, err)
	}
	msg := blockedError("https://www.reddit.com/r/golang/").Error()
	if msg != "blocked by a bot check on www.reddit.com" {
		t.Fatalf("message %q", msg)
	}
	if exitCode(blockedError("https://www.reddit.com/")) != 5 {
		t.Fatal("blockedError is not exit 5")
	}
}

func TestEmptyChallengeIsNotExit4(t *testing.T) {
	p, err := reader.Parse(emptyChallenge, "https://stackoverflow.com/questions/1", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := renderDump(p, reader.Page, 80, dumpOpts{}); exitCode(err) != 5 {
		t.Fatalf("exit %d, want 5 (err %v)", exitCode(err), err)
	}
}

func TestBotCheckJSONSetsBlocked(t *testing.T) {
	p, err := reader.Parse(redditChallenge, "https://www.reddit.com/", "")
	if err != nil {
		t.Fatal(err)
	}
	res, _ := renderDump(p, reader.Page, 80, dumpOpts{})
	var b bytes.Buffer
	if err := writeJSONOpts(&b, "https://www.reddit.com/", "https://www.reddit.com/", res, time.Second, false, 200, true, "", ""); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), `"blocked":true`) {
		t.Fatalf("JSON lacks blocked:true: %s", b.String())
	}
}

func TestNormalJSONOmitsBlocked(t *testing.T) {
	res := fixtureParsed(t).Render(reader.Page, 80, false)
	var b bytes.Buffer
	if err := writeJSONOpts(&b, "u", "u", res, 0, false, 200, true, "", ""); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.String(), "blocked") {
		t.Fatalf("normal page has a blocked field: %s", b.String())
	}
}
