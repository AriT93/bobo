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
	// WPTLayout is the layout tests of the same commit.
	WPTLayout = Source{
		Name:   "wpt-layout",
		URL:    wptURL,
		Commit: wptCommit,
		Paths: []string{"images", "css/reference", "css/CSS2/reference", "css/CSS2/tables/reference", "quirks/reference", "css/css-grid", "css/css-flexbox", "css/css-tables", "css/css-sizing", "css/css-writing-modes", "css/css-logical", "css/CSS2/floats", "css/CSS2/floats-clear",
			"css/CSS2/positioning", "css/CSS2/normal-flow", "css/support", "html/dom/elements/the-innertext-and-outertext-properties"},
	}
	WPTWorkers = Source{
		Name: "wpt-workers", URL: wptURL, Commit: wptCommit,
		Paths: []string{"workers", "resources", "common", "interfaces", "html/resources", "webmessaging", "html/webappapis"},
	}
	// WPTPages is the tests that load as a page, with what they include.
	WPTPages = Source{
		Name:   "wpt-dom",
		URL:    wptURL,
		Commit: wptCommit,
		Paths: []string{"dom", "html/dom", "html/syntax", "html/semantics/scripting-1", "html/webappapis",
			"html/semantics/embedded-content/the-img-element", "html/semantics/embedded-content/resources", "images",
			"interfaces", "resources", "common", "html/resources", "domparsing", "custom-elements", "shadow-dom",
			"html/infrastructure/urls", "webidl/ecmascript-binding"},
	}
	// WPTStyles is the tests of the CSS object model and the observers of layout,
	// which load as a page too.
	WPTStyles = Source{
		Name:   "wpt-cssom",
		URL:    wptURL,
		Commit: wptCommit,
		Paths:  []string{"css/css-grid/grid-definition", "css/css-grid/parsing", "css/css-grid/support", "css/css-writing-modes", "css/cssom", "css/cssom-view", "css/support", "resize-observer", "intersection-observer", "resources", "common", "fonts"},
	}
	// WPTAPIs is the tests of the web APIs that load as a page.
	WPTAPIs = Source{
		Name:   "wpt-apis",
		URL:    wptURL,
		Commit: wptCommit,
		Paths: []string{"fetch/api", "xhr", "FileAPI", "encoding", "html/webappapis", "webmessaging", "WebCryptoAPI",
			"html/semantics/forms", "websockets", "eventsource", "resources", "common", "interfaces", "html/resources"},
	}
	WPTAcid = Source{
		Name: "wpt-acid", URL: wptURL, Commit: wptCommit,
		Paths: []string{"acid/acid3"},
	}
	WPTFrames = Source{
		Name: "wpt-frames-http", URL: wptURL, Commit: wptCommit,
		Paths: []string{"html/browsers/windows", "html/browsers/origin", "html/browsers/sandboxing",
			"html/semantics/embedded-content/the-iframe-element", "html/semantics/embedded-content/resources",
			"html/semantics/forms", "FileAPI", "custom-elements",
			"webmessaging", "IndexedDB", "dom", "service-workers/service-worker/resources",
			"resources", "common", "interfaces", "html/resources", "html/webappapis"},
	}
	WPTStorage = Source{
		Name: "wpt-storage", URL: wptURL, Commit: wptCommit,
		Paths: []string{"webstorage", "resources", "common", "interfaces"},
	}
	WPTIndexedDB = Source{
		Name: "wpt-indexeddb", URL: wptURL, Commit: wptCommit,
		Paths: []string{"IndexedDB", "resources", "common", "interfaces"},
	}
	// WPTStreams is the tests of streams and of compression, which run as pages.
	WPTStreams = Source{
		Name: "wpt-streams", URL: wptURL, Commit: wptCommit,
		Paths: []string{"streams", "compression", "resources", "common", "interfaces"},
	}
	Test262 = Source{
		Name:   "test262",
		URL:    "https://github.com/tc39/test262.git",
		Commit: "3bdf15a6e251c469fea90cc613486b84272785a7",
		Paths:  []string{"harness", "test"},
	}
)
