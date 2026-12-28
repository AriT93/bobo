package browser

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
		{"sso", testSSO},
		{"loginSteps", testLoginSteps},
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
		{"files", testFiles},
		{"filesChange", testFilesChange},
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
		{"workers", testWorkers},
		{"grid", testGrid},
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
			t.Run("ssoProbe", func(t *testing.T) { testSSOProbe(t, backend, helper) })
			if helper != "" {
				t.Run("borrowLogin", func(t *testing.T) { testBorrowLogin(t, helper) })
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

					tc.run(t, open)
				})
			}
		})
	}
}

// Compare the same fixed geometry in each engine, allowing pixel rounding.
func testGrid(t *testing.T, open sessionFactory) {
	srv := htmlServer(`<!doctype html><style>
 body{margin:0}
 main{display:grid;width:500px;grid-template:"head head" 40px "side cards" auto / 100px 1fr;gap:10px}
 header{grid-area:head}aside{grid-area:side}
 section{grid-area:cards;display:grid;grid-template-columns:repeat(auto-fill,minmax(120px,1fr));gap:10px}
 article{height:60px}
 </style><main><header></header><aside></aside><section><article></article><article></article><article></article><article></article></section></main>
 <script>
 document.body.append(["geo", "metry "].join("")+Array.from(document.querySelectorAll("header,aside,section,article"),e=>{
 const r=e.getBoundingClientRect()
 return [r.x,r.y,r.width,r.height].join(" ")
 }).join(" ")+" end")
 </script>`)
	defer srv.Close()
	page, err := open(t, Options{}).Load(context.Background(), srv.URL, 10*time.Second, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, values, ok := strings.Cut(page.HTML, "geometry ")
	values, _, end := strings.Cut(values, " end")
	if !ok || !end {
		t.Fatal("missing grid geometry")
	}
	want := []float64{0, 0, 500, 40, 0, 50, 100, 130, 110, 50, 390, 130, 110, 50, 123.33, 60, 243.33, 50, 123.33, 60, 376.67, 50, 123.33, 60, 110, 120, 123.33, 60}
	scan := strings.NewReader(values)
	for i, x := range want {
		var got float64
		if _, err := fmt.Fscan(scan, &got); err != nil || math.Abs(got-x) > 1 {
			t.Fatalf("coordinate %d = %v, want %v (%v)", i, got, x, err)
		}
	}
}
