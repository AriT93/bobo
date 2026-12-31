package main

import (
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/AriT93/bobo/engine/dom"
	"github.com/AriT93/bobo/engine/layout"
	"github.com/AriT93/bobo/engine/web"
)

// localImageRef accepts only descendants of the HTML file's directory. CSS
// computed URLs may already have been resolved against the document URL.
func localImageRef(base, ref string, css bool) string {
	if ref == "" || strings.HasPrefix(ref, "//") {
		return ""
	}
	u, err := neturl.Parse(ref)
	if err != nil || u.Host != "" || u.Fragment != "" {
		return ""
	}
	var path string
	if u.Scheme != "" {
		if !css || u.Scheme != "file" {
			return ""
		}
		path, err = filepath.Rel(base, u.Path)
		if err != nil {
			return ""
		}
	} else {
		if filepath.IsAbs(u.Path) || u.IsAbs() {
			return ""
		}
		path = u.Path
	}
	path = filepath.Clean(path)
	if path == "." || path == ".." || strings.HasPrefix(path, ".."+string(filepath.Separator)) || filepath.IsAbs(path) {
		return ""
	}
	return path
}

type localImages struct {
	root  *os.Root
	base  string
	used  int64
	cache map[string]*web.PaintPicture
}

func (l *localImages) picture(url string, el *dom.Node) (layout.Picture, bool) {
	css := url != ""
	if !css && el != nil {
		switch el.Data {
		case "img", "input":
			url, _ = el.GetAttribute("src")
			if url == "" {
				srcset, _ := el.GetAttribute("srcset")
				if fields := strings.Fields(srcset); len(fields) > 0 {
					url = strings.TrimSuffix(fields[0], ",")
				}
			}
		case "video":
			url, _ = el.GetAttribute("poster")
		}
	}
	ref := localImageRef(l.base, url, css)
	if ref == "" {
		return nil, false
	}
	if p, ok := l.cache[ref]; ok {
		return p, p != nil
	}
	file, err := l.root.Open(ref)
	if err != nil {
		return nil, false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4<<20+1))
	if err != nil || len(data) > 4<<20 {
		return nil, false
	}
	p, ok := web.DecodePaintImage(data, http.DetectContentType(data), &l.used)
	l.cache[ref] = p
	return p, ok
}
