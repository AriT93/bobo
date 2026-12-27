package boboengine

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AriT93/bobo/engine/ipc"
	"github.com/AriT93/bobo/internal/engine"
)

func TestUploadLimit(t *testing.T) {
	received := make(chan int64, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.Method == "GET" {
			fmt.Fprint(w, `<form method=post enctype="multipart/form-data"><input type=file name=f><input type=file name=g><button>Send</button></form>`)
			return
		}
		f, _, err := r.FormFile("f")
		if err != nil {
			t.Error(err)
			return
		}
		defer f.Close()
		n, err := io.Copy(io.Discard, f)
		if err != nil {
			t.Error(err)
			return
		}
		received <- n
	}))
	defer server.Close()
	s, err := open("test", engine.Options{ExecPath: helper(t), NoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	page, err := s.LoadWaitFor(ctx, server.URL, 30*time.Second, time.Second, "")
	if err != nil || len(page.Fields) != 3 {
		t.Fatal(page, err)
	}
	file := func(name string, size int64) *engine.Upload {
		path := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(path, nil, 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		u, err := engine.OpenUpload(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(u.Close)
		return u
	}
	big := file("large.bin", ipc.MaxUpload)
	small := file("small.txt", 1)
	set := func(index int, files ...*engine.Upload) error {
		return s.SetFiles(ctx, server.URL, page.Fields[index], files)
	}
	if err := set(0, file("too-large.bin", ipc.MaxUpload+1)); !errors.Is(err, engine.ErrTooLarge) {
		t.Fatal(err)
	}
	if err := set(0, big); err != nil {
		t.Fatal(err)
	}
	if err := set(1, small); !errors.Is(err, engine.ErrTooLarge) {
		t.Fatal(err)
	}
	if err := set(0, small); err != nil {
		t.Fatal(err)
	}
	if err := set(1, big); !errors.Is(err, engine.ErrTooLarge) {
		t.Fatal(err)
	}
	if err := set(0); err != nil {
		t.Fatal(err)
	}
	if err := set(1, big); err != nil {
		t.Fatal(err)
	}
	if err := set(1); err != nil {
		t.Fatal(err)
	}
	if err := set(0, big); err != nil {
		t.Fatal(err)
	}
	if err := s.Submit(ctx, server.URL, page.Fields[0]); err != nil {
		t.Fatal(err)
	}
	select {
	case n := <-received:
		if n != ipc.MaxUpload {
			t.Fatal(n)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no upload")
	}
}

func TestHangingFrameFields(t *testing.T) {
	hang := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprint(w, `<input type=file><script>document.querySelectorAll=()=>{while(true){}}</script>`)
	}))
	defer hang.Close()
	top := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.URL.Path == "/ready" {
			fmt.Fprint(w, `<input type=file name=ready>`)
			return
		}
		fmt.Fprintf(w, `<input name=main><iframe src="%s"></iframe><iframe src="/ready"></iframe>`, hang.URL)
	}))
	defer top.Close()
	s, err := open("test", engine.Options{ExecPath: helper(t), NoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	page, err := s.LoadWaitFor(t.Context(), top.URL, 30*time.Second, time.Second, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Fields) != 2 || page.Fields[0].Name != "main" || page.Fields[1].Name != "ready" {
		t.Fatal(page.Fields)
	}
}

func TestFrameUpload(t *testing.T) {
	received := make(chan string, 1)
	frame := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if r.Method == "POST" {
			f, _, err := r.FormFile("f")
			if err != nil {
				t.Error(err)
				return
			}
			defer f.Close()
			data, err := io.ReadAll(f)
			if err != nil {
				t.Error(err)
				return
			}
			received <- string(data)
			return
		}
		fmt.Fprint(w, `<form><input type=file name=f></form><script>
 const input=document.querySelector("input")
 input.onchange=()=>fetch("/",{method:"POST",body:new FormData(input.form)})
 </script>`)
	}))
	defer frame.Close()
	top := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<iframe src="%s"></iframe>`, frame.URL)
	}))
	defer top.Close()
	s, err := open("test", engine.Options{ExecPath: helper(t), NoSandbox: os.Getenv("BOBO_TEST_REQUIRE_SANDBOX") != "1"})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := t.Context()
	page, err := s.LoadWaitFor(ctx, top.URL, 30*time.Second, time.Second, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Fields) != 1 || page.Fields[0].Origin != frame.URL || page.Fields[0].Frame == 0 {
		t.Fatalf("frame fields: %+v", page.Fields)
	}
	path := filepath.Join(t.TempDir(), "a.txt")
	if err := os.WriteFile(path, []byte("frame"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := engine.OpenUpload(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := s.SetFiles(ctx, frame.URL, page.Fields[0], []*engine.Upload{file}); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if got != "frame" {
			t.Fatal(got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("no upload")
	}
}
