package ui

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/textproto"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"git.turetzky.org/bobo/bobo/internal/lsp"
)

func TestMain(m *testing.M) {
	if os.Getenv("BOBO_UI_FAKE_LSP") == "1" {
		uiFakeLSP(os.Stdin, os.Stdout)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func uiFakeLSP(in io.Reader, out io.Writer) {
	r := bufio.NewReader(in)
	tp := textproto.NewReader(r)
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(out, "Content-Length: %d\r\n\r\n%s", len(b), b)
	}
	for {
		h, err := tp.ReadMIMEHeader()
		if err != nil {
			return
		}
		n, _ := strconv.Atoi(h.Get("Content-Length"))
		body := make([]byte, n)
		if _, err := io.ReadFull(r, body); err != nil {
			return
		}
		var req struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
			Params struct {
				TextDocument struct {
					URI string `json:"uri"`
				} `json:"textDocument"`
			} `json:"params"`
		}
		if json.Unmarshal(body, &req) != nil {
			return
		}
		switch req.Method {
		case "initialize":
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{"capabilities": map[string]any{}}})
		case "textDocument/references":
			dir := filepath.Dir(lsp.URIPath(req.Params.TextDocument.URI))
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": []any{
				map[string]any{"uri": lsp.FileURI(filepath.Join(dir, "a.go")), "range": lsp.Range{Start: lsp.Position{Line: 1}}},
				map[string]any{"uri": lsp.FileURI(filepath.Join(dir, "b.go")), "range": lsp.Range{Start: lsp.Position{Line: 0}}},
			}})
		case "textDocument/documentLink":
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": []any{}})
		case "textDocument/definition":
			dir := filepath.Dir(lsp.URIPath(req.Params.TextDocument.URI))
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{
				"uri": lsp.FileURI(filepath.Join(dir, "b.go")), "range": lsp.Range{Start: lsp.Position{Line: 0}},
			}})
		case "shutdown":
			send(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": nil})
		case "exit":
			return
		}
	}
}
