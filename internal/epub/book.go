// Package epub converts EPUB books into a single HTML document.
package epub

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"path"
	"strings"

	"github.com/AriT93/bobo/internal/docs"
)

const (
	maxEntries = 10000
	maxEntry   = 32 << 20
	maxTotal   = 256 << 20
	maxRatio   = 200
)

func init() {
	docs.RegisterStream(docs.EPUB, convert)
}

type book struct {
	ctx       context.Context
	files     map[string]*zip.File
	remaining int64
	notes     []string
	chapters  map[string]string
	labels    map[string]string
}

func open(ctx context.Context, input io.Reader) (*book, error) {
	limit := docs.MaxSize(docs.EPUB)
	data, err := io.ReadAll(io.LimitReader(input, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("EPUB exceeds 100 MiB")
	}
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil && !errors.Is(err, zip.ErrInsecurePath) {
		return nil, err
	}
	if len(z.File) > maxEntries {
		return nil, errors.New("too many EPUB entries")
	}
	b := &book{ctx: ctx, files: map[string]*zip.File{}, remaining: maxTotal, chapters: map[string]string{}, labels: map[string]string{}}
	var total uint64
	for _, f := range z.File {
		if !validPath(f.Name) {
			continue
		}
		if _, exists := b.files[f.Name]; exists {
			return nil, fmt.Errorf("duplicate EPUB entry %q", f.Name)
		}
		size := f.UncompressedSize64
		if size > maxEntry || f.CompressedSize64 > uint64(len(data)) || size > maxRatio*f.CompressedSize64 {
			return nil, fmt.Errorf("EPUB entry exceeds size or compression limit: %q", f.Name)
		}
		total += size
		if total > maxTotal {
			return nil, errors.New("EPUB exceeds uncompressed size limit")
		}
		b.files[f.Name] = f
	}
	return b, nil
}

func validPath(name string) bool {
	return name != "" && path.Clean(name) == name && name != ".." && !strings.HasPrefix(name, "../") && !path.IsAbs(name) && !strings.ContainsAny(name, "\\\x00")
}

func resolve(base, href string) (string, string) {
	u, err := url.Parse(href)
	if href == "" || strings.HasPrefix(href, "//") || err != nil || u.Scheme != "" || u.Host != "" || path.IsAbs(u.Path) {
		return "", ""
	}
	name := base
	if u.Path != "" {
		name = path.Join(path.Dir(base), u.Path)
	}
	if !validPath(name) {
		return "", ""
	}
	return name, u.Fragment
}

func (b *book) read(name string) ([]byte, error) {
	if err := b.ctx.Err(); err != nil {
		return nil, err
	}
	f := b.files[name]
	if f == nil {
		return nil, fmt.Errorf("missing EPUB entry %q", name)
	}
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	limit := min(b.remaining, maxEntry, int64(f.CompressedSize64)*maxRatio)
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	b.remaining -= int64(len(data))
	if b.remaining < 0 || int64(len(data)) > limit {
		return nil, errors.New("EPUB decompression limit exceeded")
	}
	return data, err
}

func (b *book) decode(name string, target any) error {
	data, err := b.read(name)
	if err != nil {
		return err
	}
	return xml.Unmarshal(data, target)
}

type item struct {
	ID         string `xml:"id,attr"`
	Href       string `xml:"href,attr"`
	Type       string `xml:"media-type,attr"`
	Properties string `xml:"properties,attr"`
}
type packageFile struct {
	Title    string `xml:"metadata>title"`
	Creator  string `xml:"metadata>creator"`
	Language string `xml:"metadata>language"`
	Items    []item `xml:"manifest>item"`
	Spine    struct {
		TOC  string `xml:"toc,attr"`
		Refs []struct {
			ID string `xml:"idref,attr"`
		} `xml:"itemref"`
	} `xml:"spine"`
}

func (b *book) load() (string, packageFile, error) {
	var container struct {
		Root struct {
			Path string `xml:"full-path,attr"`
		} `xml:"rootfiles>rootfile"`
	}
	var pkg packageFile
	if err := b.decode("META-INF/container.xml", &container); err != nil {
		return "", pkg, err
	}
	opf, _ := resolve("", container.Root.Path)
	if err := b.decode(opf, &pkg); err != nil {
		return "", pkg, err
	}
	const encryption = "META-INF/encryption.xml"
	if b.files[encryption] != nil {
		var list struct {
			Entries []struct {
				Method struct {
					Algorithm string `xml:"Algorithm,attr"`
				} `xml:"EncryptionMethod"`
				Reference struct {
					URI string `xml:"URI,attr"`
				} `xml:"CipherData>CipherReference"`
			} `xml:"EncryptedData"`
		}
		if err := b.decode(encryption, &list); err != nil {
			return "", pkg, err
		}
		fonts := map[string]bool{}
		for _, i := range pkg.Items {
			name, _ := resolve(opf, i.Href)
			switch i.Type {
			case "application/font-sfnt", "application/font-woff", "application/vnd.ms-opentype", "application/x-font-ttf", "application/x-font-opentype":
				fonts[name] = true
			default:
				fonts[name] = strings.HasPrefix(i.Type, "font/")
			}
		}
		for _, e := range list.Entries {
			name, _ := resolve("", e.Reference.URI)
			switch e.Method.Algorithm {
			case "http://www.idpf.org/2008/embedding", "http://ns.adobe.com/pdf/enc#RC":
				if name != "" && fonts[name] {
					continue
				}
			}
			return "", pkg, errors.New("encrypted EPUB (DRM) is not supported")
		}
	}
	return opf, pkg, nil
}

func convert(ctx context.Context, input io.Reader, base *url.URL, _ docs.Options) (string, docs.Meta, error) {
	b, err := open(ctx, input)
	if err != nil {
		return "", docs.Meta{}, err
	}
	opf, pkg, err := b.load()
	if err != nil {
		return "", docs.Meta{}, err
	}
	meta := docs.Meta{Title: strings.TrimSpace(pkg.Title), Byline: strings.TrimSpace(pkg.Creator), Language: strings.TrimSpace(pkg.Language)}
	if meta.Title == "" && base != nil {
		meta.Title = path.Base(base.Path)
	}
	return b.render(opf, pkg, meta)
}
