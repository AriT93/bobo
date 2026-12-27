package conformance

// The pinned upstream suites. Changing a commit needs a baseline update
// (-update) in the same change.
const (
	wptURL    = "https://github.com/web-platform-tests/wpt.git"
	wptCommit = "632168c802cb34916c0400998424dbe0e4f65a9e"
)

var (
	WPT = Source{
		Name:   "wpt",
		URL:    wptURL,
		Commit: wptCommit,
		Paths:  []string{"html/syntax/parsing/resources", "url/resources"},
	}
	// WPTEncoding is the encoding tests of the same commit. It is a checkout of
	// its own because Fetch does not add directories to an existing one.
	WPTEncoding = Source{
		Name:   "wpt-encoding",
		URL:    wptURL,
		Commit: wptCommit,
		Paths:  []string{"encoding"},
	}
	// WPTWasm is the tests of the WebAssembly JavaScript API of the same commit.
	WPTWasm = Source{
		Name:   "wpt-wasm",
		URL:    wptURL,
		Commit: wptCommit,
		Paths:  []string{"wasm/jsapi"},
	}
	// WPTPages is the tests that load as a page, with what they include.
	WPTPages = Source{
		Name:   "wpt-dom",
		URL:    wptURL,
		Commit: wptCommit,
		Paths: []string{"dom", "html/dom", "html/syntax", "html/semantics/scripting-1", "html/webappapis",
			"interfaces", "resources", "common", "html/resources", "domparsing", "custom-elements", "shadow-dom",
			"html/infrastructure/urls", "webidl/ecmascript-binding"},
	}
	Test262 = Source{
		Name:   "test262",
		URL:    "https://github.com/tc39/test262.git",
		Commit: "3bdf15a6e251c469fea90cc613486b84272785a7",
		Paths:  []string{"harness", "test"},
	}
)
