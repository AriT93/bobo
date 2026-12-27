package browser

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/boboengine"
	"github.com/AriT93/bobo/internal/chrometest"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/AriT93/bobo/internal/firefox"
)

type testSession struct {
	engine.Session
	engine.Forms
	engine.Waiter
	engine.Popups
	engine.Tabs
}

func (s testSession) Load(ctx context.Context, address string, timeout, settle time.Duration) (*Page, error) {
	return s.LoadWaitFor(ctx, address, timeout, settle, "")
}

type sessionFactory func(*testing.T, Options) testSession

func TestBrowserEngines(t *testing.T) {
	cases := []struct {
		name string
		run  func(*testing.T, sessionFactory)
	}{
		{"isolation", testSessionIsolation},
		{"loopback", testLoopbackPorts},
		{"served", testLoadCapturesServedSourceAndRedactsHeaders},
		{"fresh", testLoadFreshBypassesChromiumCache},
		{"noStore", testNoStoreResponseIsCacheExcluded},
		{"documents", testRemoteDocuments},
		{"tabs", testSeparateTargetsKeepIndependentPagesAndLiveChanges},
		{"cancelSettle", testLoadCancelledDuringSettleDoesNotCapture},
		{"cancelNavigate", testLoadCancelledDuringNavigateThenReload},
		{"live", testWaitChangeLivePageFixtures},
		{"resources", testResourceBlocking},
		{"formSubmit", testFormFieldsFillSubmit},
		{"controls", testInteractiveControls},
		{"authLog", testBasicAuthPasswordNotLogged},
		{"authBlocked", testBasicAuthCrossOriginSubresourcesAreBlocked},
		{"secret", testFillDoesNotLeakToLogOrListing},
		{"fields", testFieldHasNoValueMember},
		{"values", testFormFieldsNonCredentialValues},
		{"labels", testFieldLabelsSkipControlText},
		{"submit", testSnapshotAfterSubmitNavigation},
		{"slowSubmit", testSnapshotWaitsForSlowSubmission},
		{"noNavigation", testSnapshotNonNavigatingFormFallsBack},
		{"staleSubmit", testSubmitRefusesReplacedDocument},
		{"invalidSubmit", testSubmitRefusesInvalidIdentity},
		{"popup", testPopupFollowedAndClosed},
		{"ad", testPopupOnLoadIgnored},
		{"nested", testNestedPopupReported},
		{"approval", testWaitChangeNavigatesAfterApproval},
		{"challenge", testWaitChangeSeesNumberChallenge},
		{"navigationTimeout", testWaitNavigationTimesOut},
		{"appLink", testAppLinkReported},
		{"auth", testBasicAuthProvidedCredentialsLoadPage},
		{"authCancel", testBasicAuthCancelShowsChallengePage},
		{"authRetry", testBasicAuthRejectedCredentialsRetry},
		{"authTimeout", testBasicAuthPromptDoesNotConsumeTimeout},
		{"noAuth", testAuthWithoutHandler},
		{"scripts", testJavaScriptHeavyFixtures},
	}
	for _, backend := range []engine.Backend{Backend(), firefox.Backend(), boboengine.Backend()} {
		t.Run(backend.Name, func(t *testing.T) {
			var host engine.Engine
			var helper string
			if backend.Name == "bobo" {
				helper = filepath.Join(t.TempDir(), "bobo-engine")
				cmd := exec.Command("go", "build", "-ldflags", "-X main.version=test", "-o", helper, "../../cmd/bobo-engine")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatal(err, string(out))
				}
			}
			if backend.Name == "firefox" {
				var err error
				host, err = backend.Start(Options{})
				if errors.Is(err, bidi.ErrFirefoxMissing) {
					t.Skip(err)
				}
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(host.Close)
			}
			open := func(t *testing.T, opts Options) testSession {
				t.Helper()
				var s engine.Session
				var err error
				if host != nil {
					s, err = host.NewSession(opts)
				} else if helper != "" {
					opts.ExecPath = helper
					opts.Version = "test"
					opts.NoSandbox = os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1"
					s, err = backend.Open(opts)
				} else {
					opts.ExecPath = testChrome(t)
					opts.NoSandbox = currentUID() == 0
					s, err = backend.Open(opts)
				}
				if err != nil {
					if host == nil && helper == "" {
						chrometest.RequireStarted(t, err)
					}
					t.Fatal(err)
				}
				t.Cleanup(s.Close)
				forms, ok := s.(engine.Forms)
				if !ok {
					t.Skip("requires form controls")
				}
				waiter, ok := s.(engine.Waiter)
				if !ok {
					t.Skip("requires live updates")
				}
				popups, ok := s.(engine.Popups)
				if !ok && helper == "" {
					t.Skip("requires popup handling")
				}
				tabs, ok := s.(engine.Tabs)
				if !ok {
					t.Skip("requires tabs")
				}
				return testSession{s, forms, waiter, popups, tabs}
			}
			for _, tc := range cases {
				t.Run(tc.name, func(t *testing.T) {
					if helper != "" {
						switch tc.name {
						case "popup", "ad", "nested":
							t.Skip("window.open returns null")
						case "loopback":
							t.Skip("no WebSocket")
						case "resources", "authBlocked":
							t.Skip("images do not load")
						case "fresh":
							t.Skip("no HTTP cache")
						case "isolation":
							t.Skip("storage ends with the page")
						case "appLink":
							t.Skip("http and https navigations only")
						}
					}
					tc.run(t, open)
				})
			}
		})
	}
}
