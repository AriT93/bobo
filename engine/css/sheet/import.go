package sheet

// Limits on @import, so that a hostile page cannot ask for endless loads.
const (
	MaxImportDepth = 8
	MaxImports     = 64
	MaxImportBytes = 16 << 20
)

// Fetch loads an imported style sheet. from is the URL of the importing sheet
// and ref the URL as written. It returns the absolute URL and the decoded
// text, or ok false.
type Fetch func(from, ref string) (url, text string, ok bool)

// LoadImports fetches the sheets that s imports, and theirs. base is the URL
// of s. Cycles and requests over the limits are skipped.
func LoadImports(s *Sheet, base string, o Options, fetch Fetch) {
	l := loader{o: o, fetch: fetch}
	l.load(s, base, []string{base})
}

type loader struct {
	o               Options
	fetch           Fetch
	requests, bytes int
}

func (l *loader) load(s *Sheet, base string, chain []string) {
	for _, im := range s.Imports {
		if !im.Supported || len(chain) > MaxImportDepth || l.requests >= MaxImports || l.bytes >= MaxImportBytes {
			continue
		}
		l.requests++
		url, text, ok := l.fetch(base, im.URL)
		if !ok || len(text) > MaxImportBytes-l.bytes {
			continue
		}
		cycle := false
		for _, u := range chain {
			cycle = cycle || u == url
		}
		if cycle {
			continue
		}
		l.bytes += len(text)
		im.Sheet, im.Base = Parse(text, l.o), url
		l.load(im.Sheet, url, append(chain[:len(chain):len(chain)], url))
	}
}
