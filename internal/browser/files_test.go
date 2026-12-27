package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
)

func testFiles(t *testing.T, open sessionFactory) {
	b := open(t, Options{})
	picker, ok := b.Session.(engine.Files)
	if !ok {
		t.Skip("file uploads unavailable")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	sent := make(chan []string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.Method == "GET" {
			fmt.Fprint(w, `<form method=post enctype="multipart/form-data"><input type=file name=one required accept=".txt"><input type=file name=many multiple><input type=file webkitdirectory><button>Send</button></form>`)
			return
		}
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			t.Error(err)
			return
		}
		defer r.MultipartForm.RemoveAll()
		var got []string
		for _, key := range []string{"one", "many"} {
			for _, part := range r.MultipartForm.File[key] {
				h, err := part.Open()
				if err != nil {
					t.Error(err)
					return
				}
				data, err := io.ReadAll(h)
				h.Close()
				if err != nil {
					t.Error(err)
					return
				}
				got = append(got, part.Filename+":"+string(data))
			}
		}
		sent <- got
		fmt.Fprint(w, "<p>received</p>")
	}))
	defer server.Close()
	files := uploadFiles(t, "a.txt", "b.bin")
	load := func() []engine.Field {
		if _, err := b.Load(ctx, server.URL, 20*time.Second, 100*time.Millisecond); err != nil {
			t.Fatal(err)
		}
		fields, err := b.FormFields(ctx)
		if err != nil || len(fields) != 4 || fields[0].Accept != ".txt" || !fields[1].Multiple || !fields[2].WebkitDirectory {
			t.Fatalf("fields: %+v %v", fields, err)
		}
		return fields
	}
	old := load()[0]
	fields := load()
	if err := picker.SetFiles(ctx, old.Origin, old, files[:1]); !errors.Is(err, engine.ErrFillAborted) {
		t.Fatalf("replaced document: %v", err)
	}
	if err := picker.SetFiles(ctx, "https://other.example", fields[0], files[:1]); !errors.Is(err, engine.ErrFillAborted) {
		t.Fatalf("wrong origin: %v", err)
	}
	for i, selection := range [][]*engine.Upload{files[:1], files} {
		if err := picker.SetFiles(ctx, fields[i].Origin, fields[i], selection); err != nil {
			t.Fatal(err)
		}
	}
	if err := picker.SetFiles(ctx, fields[1].Origin, fields[1], nil); err != nil {
		t.Fatal(err)
	}
	if err := picker.SetFiles(ctx, fields[1].Origin, fields[1], files); err != nil {
		t.Fatal(err)
	}
	if err := b.Submit(ctx, fields[0].Origin, fields[0]); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-sent:
		if !slices.Equal(got, []string{"a.txt:a.txt\x00", "a.txt:a.txt\x00", "b.bin:b.bin\x00"}) {
			t.Fatalf("received %q", got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func uploadFiles(t *testing.T, names ...string) []*engine.Upload {
	t.Helper()
	dir := t.TempDir()
	if strings.Contains(t.Name(), "/firefox/") {
		profile, err := bidi.DefaultProfileDir()
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(filepath.ToSlash(profile), "/snap/firefox/common/") {
			dir, err = os.MkdirTemp(filepath.Dir(profile), "upload-test-")
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { os.RemoveAll(dir) })
		}
	}
	var files []*engine.Upload
	for _, name := range names {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(name+"\x00"), 0600); err != nil {
			t.Fatal(err)
		}
		u, err := engine.OpenUpload(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(u.Close)
		files = append(files, u)
	}
	return files
}

func testFilesChange(t *testing.T, open sessionFactory) {
	b := open(t, Options{})
	picker, ok := b.Session.(engine.Files)
	if !ok {
		t.Skip("file uploads unavailable")
	}
	files := uploadFiles(t, "a.txt")
	for _, tc := range []struct{ name, handler string }{
		{"clear", `fetch("/",{method:"POST",body:new FormData(this.form)});this.value=""`},
		{"submit", `this.form.submit()`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
			defer cancel()
			sent := make(chan string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/html")
				if r.Method == "GET" {
					fmt.Fprintf(w, `<form method=post enctype="multipart/form-data"><input type=file name=f onchange='%s'></form>`, tc.handler)
					return
				}
				file, header, err := r.FormFile("f")
				if err != nil {
					t.Error(err)
					return
				}
				defer file.Close()
				data, err := io.ReadAll(file)
				if err != nil {
					t.Error(err)
					return
				}
				sent <- header.Filename + ":" + string(data)
				fmt.Fprint(w, "<p>received</p>")
			}))
			defer server.Close()
			page, err := b.Load(ctx, server.URL, 20*time.Second, 100*time.Millisecond)
			if err != nil || len(page.Fields) != 1 {
				t.Fatal(page, err)
			}
			if err := picker.SetFiles(ctx, page.Fields[0].Origin, page.Fields[0], files); err != nil {
				t.Fatal(err)
			}
			if tc.name == "submit" {
				if _, err := b.Snapshot(ctx, 30*time.Second, 300*time.Millisecond); err != nil {
					t.Fatal(err)
				}
			}
			select {
			case got := <-sent:
				if got != "a.txt:a.txt\x00" {
					t.Fatal(got)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		})
	}
}
