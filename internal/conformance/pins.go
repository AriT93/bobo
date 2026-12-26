package conformance

// The pinned upstream suites. Changing a commit needs a baseline update
// (-update) in the same change.
var (
	WPT = Source{
		Name:   "wpt",
		URL:    "https://github.com/web-platform-tests/wpt.git",
		Commit: "632168c802cb34916c0400998424dbe0e4f65a9e",
		Paths:  []string{"html/syntax/parsing/resources", "url/resources"},
	}
	Test262 = Source{
		Name:   "test262",
		URL:    "https://github.com/tc39/test262.git",
		Commit: "3bdf15a6e251c469fea90cc613486b84272785a7",
		Paths:  []string{"harness", "test"},
	}
)
