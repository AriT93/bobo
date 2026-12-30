// Package feeds parses and stores RSS, Atom and JSON Feed subscriptions.
package feeds

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/AriT93/bobo/internal/filelock"
	"github.com/AriT93/bobo/internal/safefile"
)

type Entry struct {
	ID, Title, URL, Author, Summary string
	Feed                            string `json:"feed,omitempty"`
	FeedURL                         string `json:"feed_url,omitempty"`
	Date                            time.Time
	Read                            bool
}
type Feed struct {
	Title, URL, Folder, ETag, Modified string
	Error                              string `json:"error,omitempty"`
	Entries                            []Entry
	Fetched                            time.Time `json:"fetched,omitempty"`
	Raw                                string    `json:"-"`
}
type State struct {
	Feeds []Feed `json:"feeds"`
}

func Parse(body []byte, source string, now time.Time) (Feed, error) {
	base, err := url.Parse(source)
	if err != nil {
		return Feed{}, err
	}
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return Feed{}, errors.New("empty feed")
	}
	if body[0] == '{' {
		var j struct {
			Version     string `json:"version"`
			Title       string `json:"title"`
			HomePageURL string `json:"home_page_url"`
			FeedURL     string `json:"feed_url"`
			Items       []struct {
				ID            string `json:"id"`
				URL           string `json:"url"`
				Title         string `json:"title"`
				ContentText   string `json:"content_text"`
				ContentHTML   string `json:"content_html"`
				Summary       string `json:"summary"`
				DatePublished string `json:"date_published"`
				DateModified  string `json:"date_modified"`
				Author        struct {
					Name string `json:"name"`
				} `json:"author"`
			}
		}
		if err := json.Unmarshal(body, &j); err != nil {
			return Feed{}, err
		}
		if !strings.Contains(j.Version, "jsonfeed.org/version/1") {
			return Feed{}, errors.New("unsupported JSON Feed version")
		}
		f := Feed{Title: j.Title, URL: source}
		for _, it := range j.Items {
			id := it.ID
			link := resolve(base, it.URL)
			if id == "" {
				id = link
			}
			date := parseDate(it.DatePublished)
			if date.IsZero() {
				date = parseDate(it.DateModified)
			}
			if date.IsZero() {
				date = now
			}
			summary := it.ContentText
			if summary == "" {
				summary = it.Summary
			}
			if summary == "" {
				summary = it.ContentHTML
			}
			f.Entries = append(f.Entries, Entry{ID: id, Title: it.Title, URL: link, Author: it.Author.Name, Summary: plain(summary), Date: date})
		}
		sortEntries(f.Entries)
		return f, nil
	}
	var x struct {
		XMLName xml.Name
		Channel struct {
			Title string `xml:"title"`
			Link  string `xml:"link"`
			Items []struct {
				Title       string `xml:"title"`
				Link        string `xml:"link"`
				GUID        string `xml:"guid"`
				PubDate     string `xml:"pubDate"`
				Author      string `xml:"author"`
				Creator     string `xml:"http://purl.org/dc/elements/1.1/ creator"`
				Description string `xml:"description"`
				Encoded     string `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
			} `xml:"item"`
		} `xml:"channel"`
		RDFChannel struct {
			Title string `xml:"title"`
		} `xml:"http://purl.org/rss/1.0/ channel"`
		RDFItems []struct {
			Title   string `xml:"title"`
			Link    string `xml:"link"`
			About   string `xml:"about,attr"`
			Date    string `xml:"http://purl.org/dc/elements/1.1/ date"`
			Creator string `xml:"http://purl.org/dc/elements/1.1/ creator"`
			Desc    string `xml:"description"`
		} `xml:"http://purl.org/rss/1.0/ item"`
		AtomTitle   string `xml:"http://www.w3.org/2005/Atom title"`
		AtomEntries []struct {
			ID    string `xml:"id"`
			Title string `xml:"title"`
			Links []struct {
				Href string `xml:"href,attr"`
				Rel  string `xml:"rel,attr"`
			} `xml:"link"`
			Updated   string `xml:"updated"`
			Published string `xml:"published"`
			Summary   string `xml:"summary"`
			Content   string `xml:"content"`
			Author    struct {
				Name string `xml:"name"`
			} `xml:"author"`
		} `xml:"http://www.w3.org/2005/Atom entry"`
	}
	if err := xml.Unmarshal(body, &x); err != nil {
		return Feed{}, err
	}
	base, itemBases := xmlBases(body, base)
	f := Feed{URL: source, Title: x.Channel.Title}
	if f.Title == "" {
		f.Title = x.RDFChannel.Title
	}
	if f.Title == "" {
		f.Title = x.AtomTitle
	}
	baseAt := func(i int) *url.URL {
		if i >= 0 && i < len(itemBases) {
			return itemBases[i]
		}
		return base
	}
	itemIndex := 0
	for _, it := range x.Channel.Items {
		id := it.GUID
		link := resolve(baseAt(itemIndex), it.Link)
		itemIndex++
		if id == "" {
			id = link
		}
		date := parseDate(it.PubDate)
		if date.IsZero() {
			date = now
		}
		summary := it.Encoded
		if summary == "" {
			summary = it.Description
		}
		author := it.Creator
		if author == "" {
			author = it.Author
		}
		f.Entries = append(f.Entries, Entry{ID: id, Title: it.Title, URL: link, Author: author, Summary: plain(summary), Date: date})
	}
	for _, it := range x.RDFItems {
		link := resolve(baseAt(itemIndex), it.Link)
		if link == "" {
			link = resolve(baseAt(itemIndex), it.About)
		}
		itemIndex++
		d := parseDate(it.Date)
		if d.IsZero() {
			d = now
		}
		f.Entries = append(f.Entries, Entry{ID: link, Title: it.Title, URL: link, Author: it.Creator, Summary: plain(it.Desc), Date: d})
	}
	for _, it := range x.AtomEntries {
		link := ""
		entryBase := baseAt(itemIndex)
		itemIndex++
		for _, l := range it.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				link = resolve(entryBase, l.Href)
				break
			}
		}
		id := it.ID
		if id == "" {
			id = link
		}
		d := parseDate(it.Published)
		if d.IsZero() {
			d = parseDate(it.Updated)
		}
		if d.IsZero() {
			d = now
		}
		s := it.Summary
		if s == "" {
			s = it.Content
		}
		f.Entries = append(f.Entries, Entry{ID: id, Title: it.Title, URL: link, Author: it.Author.Name, Summary: plain(s), Date: d})
	}
	if f.Title == "" {
		return Feed{}, errors.New("feed has no title")
	}
	sortEntries(f.Entries)
	return f, nil
}

func xmlBases(body []byte, source *url.URL) (*url.URL, []*url.URL) {
	d := xml.NewDecoder(strings.NewReader(string(body)))
	stack := []*url.URL{}
	var root *url.URL
	var entries []*url.URL
	for {
		tok, e := d.Token()
		if e != nil {
			break
		}
		switch t := tok.(type) {
		case xml.StartElement:
			var b *url.URL
			if len(stack) > 0 {
				b = stack[len(stack)-1]
			} else {
				copy := *source
				b = &copy
			}
			for _, a := range t.Attr {
				if a.Name.Local == "base" && (a.Name.Space == "http://www.w3.org/XML/1998/namespace" || a.Name.Space == "xml") {
					if ref, err := url.Parse(a.Value); err == nil {
						b = b.ResolveReference(ref)
					}
				}
			}
			stack = append(stack, b)
			if root == nil {
				root = b
			}
			if t.Name.Local == "item" || t.Name.Local == "entry" {
				entries = append(entries, b)
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	if root == nil {
		return source, nil
	}
	return root, entries
}

func sortEntries(es []Entry) {
	slices.SortStableFunc(es, func(a, b Entry) int {
		if a.Date.After(b.Date) {
			return -1
		}
		if a.Date.Before(b.Date) {
			return 1
		}
		return 0
	})
}

// TimeLabel omits a missing or midnight-UTC time component.
func TimeLabel(t time.Time) string {
	if t.IsZero() || t.UTC().Format("15:04") == "00:00" {
		return ""
	}
	return t.Format("15:04")
}
func resolve(base *url.URL, s string) string {
	u, e := url.Parse(strings.TrimSpace(s))
	if e != nil || s == "" {
		return ""
	}
	return base.ResolveReference(u).String()
}
func plain(s string) string {
	s = html.UnescapeString(s)
	var b strings.Builder
	in := false
	for _, r := range s {
		if r == '<' {
			in = true
			continue
		}
		if r == '>' {
			in = false
			continue
		}
		if !in {
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
func parseDate(s string) time.Time {
	for _, layout := range []string{time.RFC3339, time.RFC3339Nano, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, "2006-01-02"} {
		if t, e := time.Parse(layout, strings.TrimSpace(s)); e == nil {
			return t
		}
	}
	return time.Time{}
}

func Fetch(client *http.Client, f Feed, now time.Time) (Feed, bool, error) {
	if client == nil {
		client = &http.Client{Timeout: 15 * time.Second}
	}
	req, e := http.NewRequest(http.MethodGet, f.URL, nil)
	if e != nil {
		return f, false, e
	}
	if f.ETag != "" {
		req.Header.Set("If-None-Match", f.ETag)
	}
	if f.Modified != "" {
		req.Header.Set("If-Modified-Since", f.Modified)
	}
	resp, e := client.Do(req)
	if e != nil {
		return f, false, e
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotModified {
		f.Fetched = now
		return f, false, nil
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return f, false, fmt.Errorf("feed HTTP status %s", resp.Status)
	}
	body, e := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if e != nil {
		return f, false, e
	}
	fresh, e := Parse(body, f.URL, now)
	if e != nil {
		return f, false, e
	}
	fresh.Folder = f.Folder
	fresh.ETag = resp.Header.Get("ETag")
	fresh.Modified = resp.Header.Get("Last-Modified")
	fresh.Fetched = now
	return fresh, true, nil
}

// RefreshAll fetches at most four subscriptions concurrently. Each request
// has a 15 second deadline and failures are retained on that feed.
func RefreshAll(ctx context.Context, subscriptions []Feed, now time.Time) []Feed {
	out := make([]Feed, len(subscriptions))
	copy(out, subscriptions)
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			reqCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			client := &http.Client{Timeout: 15 * time.Second}
			req, _ := http.NewRequestWithContext(reqCtx, http.MethodGet, out[i].URL, nil)
			if req == nil {
				out[i].Error = "invalid feed URL"
				return
			}
			if out[i].ETag != "" {
				req.Header.Set("If-None-Match", out[i].ETag)
			}
			if out[i].Modified != "" {
				req.Header.Set("If-Modified-Since", out[i].Modified)
			}
			resp, err := client.Do(req)
			if err != nil {
				out[i].Error = err.Error()
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode == http.StatusNotModified {
				out[i].Fetched = now
				out[i].Error = ""
				return
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				out[i].Error = fmt.Sprintf("HTTP %s", resp.Status)
				return
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
			if err != nil {
				out[i].Error = err.Error()
				return
			}
			fresh, err := Parse(body, out[i].URL, now)
			if err != nil {
				out[i].Error = err.Error()
				return
			}
			fresh.Folder = out[i].Folder
			fresh.ETag = resp.Header.Get("ETag")
			fresh.Modified = resp.Header.Get("Last-Modified")
			fresh.Fetched = now
			// Preserve the read marker by stable ID, falling back to link.
			read := map[string]bool{}
			for _, e := range out[i].Entries {
				k := e.ID
				if k == "" {
					k = e.URL
				}
				read[k] = e.Read
			}
			for j := range fresh.Entries {
				k := fresh.Entries[j].ID
				if k == "" {
					k = fresh.Entries[j].URL
				}
				fresh.Entries[j].Read = read[k]
			}
			out[i] = fresh
		}(i)
	}
	wg.Wait()
	cutoff := now.Add(-90 * 24 * time.Hour)
	for i := range out {
		out[i].Entries = slices.DeleteFunc(out[i].Entries, func(e Entry) bool { return e.Date.Before(cutoff) })
	}
	return out
}

func StatePath() (string, error) {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		h, e := os.UserHomeDir()
		if e != nil {
			return "", e
		}
		base = filepath.Join(h, ".local", "state")
	}
	return filepath.Join(base, "bobo", "feeds.json"), nil
}
func SubscriptionsPath() (string, error) {
	p, e := StatePath()
	if e != nil {
		return "", e
	}
	return filepath.Join(filepath.Dir(p), "feeds.toml"), nil
}
func Load(path string) (State, error) {
	return loadUnlocked(path)
}

func loadUnlocked(path string) (State, error) {
	b, e := os.ReadFile(path)
	var state State
	if e == nil {
		e = json.Unmarshal(b, &state)
	}
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return State{}, e
	}
	sp := filepath.Join(filepath.Dir(path), "feeds.toml")
	tb, te := os.ReadFile(sp)
	if te == nil {
		var cfg struct {
			Feed []struct {
				Title  string `toml:"title"`
				URL    string `toml:"url"`
				Folder string `toml:"folder"`
			} `toml:"feed"`
		}
		if _, te = toml.Decode(string(tb), &cfg); te != nil {
			return State{}, te
		}
		old := map[string]Feed{}
		for _, f := range state.Feeds {
			old[f.URL] = f
		}
		state.Feeds = nil
		for _, f := range cfg.Feed {
			saved := old[f.URL]
			saved.Title = f.Title
			saved.URL = f.URL
			saved.Folder = f.Folder
			state.Feeds = append(state.Feeds, saved)
		}
	} else if !errors.Is(te, os.ErrNotExist) {
		return State{}, te
	}
	return state, nil
}
func Save(path string, s State) error {
	lock, err := filelock.Lock(path, 2*time.Second)
	if err != nil {
		return err
	}
	defer lock.Close()
	return saveUnlocked(path, s)
}

func saveUnlocked(path string, s State) error {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	b, e := json.MarshalIndent(s, "", "  ")
	if e != nil {
		return e
	}
	if err := writePrivate(path, b); err != nil {
		return err
	}
	return saveSubscriptionsUnlocked(path, s)
}

// SaveSubscriptions writes only the hand-editable subscription list. It is
// used by explicit subscription actions even during private sessions.
func SaveSubscriptions(path string, s State) error {
	lock, err := filelock.Lock(path, 2*time.Second)
	if err != nil {
		return err
	}
	defer lock.Close()
	return saveSubscriptionsUnlocked(path, s)
}

func saveSubscriptionsUnlocked(path string, s State) error {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	sp := filepath.Join(filepath.Dir(path), "feeds.toml")
	type item struct {
		Title  string `toml:"title,omitempty"`
		URL    string `toml:"url"`
		Folder string `toml:"folder,omitempty"`
	}
	cfg := struct {
		Feed []item `toml:"feed"`
	}{}
	for _, f := range s.Feeds {
		cfg.Feed = append(cfg.Feed, item{f.Title, f.URL, f.Folder})
	}
	tb, err := toml.Marshal(cfg)
	if err != nil {
		return err
	}
	return writePrivate(sp, tb)
}

// Update loads, changes and saves shared state under one bounded file lock.
func Update(path string, change func(*State) error) error {
	lock, err := filelock.Lock(path, 2*time.Second)
	if err != nil {
		return err
	}
	defer lock.Close()
	s, err := loadUnlocked(path)
	if err != nil {
		return err
	}
	if err := change(&s); err != nil {
		return err
	}
	return saveUnlocked(path, s)
}

// MergeRefresh merges fetched data into the feeds that still exist on disk.
// It preserves concurrent subscription changes and current read markers.
func MergeRefresh(path string, fetched []Feed) error {
	byURL := make(map[string]Feed, len(fetched))
	for _, f := range fetched {
		byURL[f.URL] = f
	}
	return Update(path, func(s *State) error {
		for i := range s.Feeds {
			fresh, ok := byURL[s.Feeds[i].URL]
			if !ok {
				continue
			}
			if s.Feeds[i].Fetched.After(fresh.Fetched) {
				continue
			}
			read := make(map[string]bool, len(s.Feeds[i].Entries))
			for _, entry := range s.Feeds[i].Entries {
				key := entry.ID
				if key == "" {
					key = entry.URL
				}
				read[key] = entry.Read
			}
			for j := range fresh.Entries {
				key := fresh.Entries[j].ID
				if key == "" {
					key = fresh.Entries[j].URL
				}
				fresh.Entries[j].Read = read[key]
			}
			fresh.Folder = s.Feeds[i].Folder
			s.Feeds[i] = fresh
		}
		return nil
	})
}

// UpdateSubscriptions changes the subscription list under the shared lock
// and writes only feeds.toml, leaving the feed state file untouched.
func UpdateSubscriptions(path string, change func(*State) error) error {
	lock, err := filelock.Lock(path, 2*time.Second)
	if err != nil {
		return err
	}
	defer lock.Close()
	s, err := loadUnlocked(path)
	if err != nil {
		return err
	}
	if err := change(&s); err != nil {
		return err
	}
	return saveSubscriptionsUnlocked(path, s)
}

func writePrivate(path string, b []byte) error {
	return safefile.Replace(path, func(w io.Writer) error {
		_, err := w.Write(b)
		return err
	})
}

// ImportOPML reads subscriptions from an OPML outline tree.
func ImportOPML(r io.Reader) ([]Feed, error) {
	type outline struct {
		Text     string    `xml:"text,attr"`
		Title    string    `xml:"title,attr"`
		XMLURL   string    `xml:"xmlUrl,attr"`
		Children []outline `xml:"outline"`
	}
	var doc struct {
		Outlines []outline `xml:"body>outline"`
	}
	if err := xml.NewDecoder(r).Decode(&doc); err != nil {
		return nil, err
	}
	var out []Feed
	var visit func([]outline, string)
	visit = func(os []outline, folder string) {
		for _, o := range os {
			name := first(o.Title, o.Text)
			if o.XMLURL != "" {
				out = append(out, Feed{Title: name, URL: o.XMLURL, Folder: folder})
			} else {
				visit(o.Children, name)
			}
		}
	}
	visit(doc.Outlines, "")
	return out, nil
}
func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// ExportOPML writes subscriptions as an OPML 2.0 document.
func ExportOPML(w io.Writer, feeds []Feed) error {
	type outline struct {
		Text     string    `xml:"text,attr"`
		Title    string    `xml:"title,attr"`
		Type     string    `xml:"type,attr,omitempty"`
		XMLURL   string    `xml:"xmlUrl,attr,omitempty"`
		Children []outline `xml:"outline,omitempty"`
	}
	root := struct {
		XMLName xml.Name `xml:"opml"`
		Version string   `xml:"version,attr"`
		Head    struct {
			Title string `xml:"title"`
		} `xml:"head"`
		Body struct {
			Outlines []outline `xml:"outline"`
		} `xml:"body"`
	}{Version: "2.0"}
	root.Head.Title = "bobo feeds"
	folders := map[string]int{}
	for _, f := range feeds {
		o := outline{Text: first(f.Title, f.URL), Title: first(f.Title, f.URL), Type: "rss", XMLURL: f.URL}
		if f.Folder == "" {
			root.Body.Outlines = append(root.Body.Outlines, o)
		} else {
			i, ok := folders[f.Folder]
			if !ok {
				root.Body.Outlines = append(root.Body.Outlines, outline{Text: f.Folder, Title: f.Folder})
				i = len(root.Body.Outlines) - 1
				folders[f.Folder] = i
			}
			root.Body.Outlines[i].Children = append(root.Body.Outlines[i].Children, o)
		}
	}
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if _, e := io.WriteString(w, xml.Header); e != nil {
		return e
	}
	if e := enc.Encode(root); e != nil {
		return e
	}
	return enc.Flush()
}
