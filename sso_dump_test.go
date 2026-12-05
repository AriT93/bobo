package main

import (
	"strings"
	"testing"
	"time"

	"git.turetzky.org/ari/bobo/internal/idptest"
)

// ssoBoth runs the dump in a private browser and through the daemon, and
// checks that both print the same.
func ssoBoth(t *testing.T, before func(), args ...string) (string, string, error) {
	t.Helper()
	if before != nil {
		before()
	}
	out, errOut, err := noServe(t, args...)
	stop := startDaemon(t)
	defer stop()
	if before != nil {
		before()
	}
	wout, werrOut, werr := dumpBoth(t, args...)
	if norm(wout) != norm(out) || norm(werrOut) != norm(errOut) || exitCode(werr) != exitCode(err) {
		t.Errorf("daemon differs from private browser:\nprivate %v\n%s%s\ndaemon %v\n%s%s", err, out, errOut, werr, wout, werrOut)
	}
	return out, errOut, err
}

func TestDoFollowsSignInPopup(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	// 1 is the SSO button. In the popup, 1 is the username field.
	out, errOut, err := ssoBoth(t, nil, "-do", "click 1; fill 1=ada; submit 1", idp.URL+"/login")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if !strings.Contains(out, "Signed in") {
		t.Errorf("did not return to the signed-in opener:\n%s", out)
	}
	if strings.Contains(out+errOut, idptest.Token) {
		t.Error("the token was printed")
	}
}

func TestDoActionsApplyToPopup(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	out, _, err := noServe(t, "-controls", "-do", "click 1", idp.URL+"/login")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `[1] text "Username"`) || !strings.Contains(out, `[2] submit "Continue"`) {
		t.Errorf("controls are not the popup's:\n%s", out)
	}
}

func TestDoNestedPopupReported(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	out, errOut, err := noServe(t, "-do", "click 1; click 1; wait h1", idp.URL+"/nest")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "First popup") {
		t.Errorf("left the first popup:\n%s", out)
	}
	if !strings.Contains(errOut, "bobo: popup ignored: a popup opened another popup\n") {
		t.Errorf("stderr: %q", errOut)
	}
}

func TestDoWaitnavAfterPushApproval(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	approve := func() {
		idp.Reset()
		go func() { time.Sleep(700 * time.Millisecond); idp.Approve() }()
	}
	out, errOut, err := ssoBoth(t, approve, "-do", "waitnav 10s", idp.URL+"/push")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if !strings.Contains(out, "Signed in") {
		t.Errorf("waitnav did not follow the approval:\n%s", out)
	}
}

func TestDoWaitnavTimesOut(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	_, _, err := ssoBoth(t, nil, "-wait-login", "400ms", "-do", "waitnav", idp.URL+"/done")
	if exitCode(err) != 3 || !strings.Contains(err.Error(), `"waitnav": no navigation within 400ms`) {
		t.Fatalf("err = %v, exit %d", err, exitCode(err))
	}
}

func TestDoWaitnavBadDuration(t *testing.T) {
	for _, act := range []string{"waitnav soon", "waitnav -1s", "waitnav 0s"} {
		_, _, err := runCapture(t, "-dump", "-do", act, "https://example.com")
		if exitCode(err) != 2 {
			t.Errorf("%q: err = %v", act, err)
		}
	}
}

func TestDumpReportsAppLink(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	out, errOut, err := ssoBoth(t, nil, "-settle", "1s", idp.URL+"/fastpass")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	if !strings.Contains(out, "Opening Okta Verify") {
		t.Errorf("lost the page:\n%s", out)
	}
	if !strings.Contains(errOut, "bobo: app link: com-okta-authenticator:/deviceChallenge\n") || strings.Contains(errOut, "x=1") {
		t.Errorf("stderr: %q", errOut)
	}
}

// A page that opens a popup by itself dumps as before.
func TestDumpIgnoresPopupOnLoad(t *testing.T) {
	idp := idptest.New()
	defer idp.Close()
	out, errOut, err := noServe(t, idp.URL+"/ad")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "Some text to read") || strings.Contains(errOut, "popup") {
		t.Errorf("out %q err %q", out, errOut)
	}
}
