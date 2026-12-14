// Package lsp is a small Language Server Protocol client for reading code:
// bobo starts a server on demand and asks it where a symbol is defined.
// It never edits files and ignores diagnostics.
package lsp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"git.turetzky.org/bobo/bobo/internal/procenv"
	"io"
	"net/textproto"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

// Position is a zero-based line and UTF-16 character offset.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range is a span between two positions.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Location is a range in a document named by URI.
type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *rpcError        `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *rpcError) Error() string { return fmt.Sprintf("language server: %s (%d)", e.Message, e.Code) }

// ErrClosed is returned for a call on a server that has exited.
var ErrClosed = errors.New("language server exited")

// Client is a connection to one language server process.
type Client struct {
	cmd  *exec.Cmd
	in   io.WriteCloser
	wmu  sync.Mutex
	next atomic.Int64

	mu      sync.Mutex
	pending map[int64]chan message
	opened  map[string]bool
	done    chan struct{}
	err     error
}

// Start runs argv in dir and initializes it for the workspace root.
func Start(ctx context.Context, argv []string, root string, stderr io.Writer) (*Client, error) {
	if len(argv) == 0 {
		return nil, errors.New("no language server command")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Env = procenv.WithoutNotionToken(os.Environ())
	cmd.Dir = root
	cmd.Stderr = stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &Client{cmd: cmd, in: in, pending: map[int64]chan message{}, opened: map[string]bool{}, done: make(chan struct{})}
	go c.read(bufio.NewReader(out))
	rootURI := FileURI(root)
	params := map[string]any{
		"processId": os.Getpid(),
		"rootUri":   rootURI,
		"workspaceFolders": []map[string]string{
			{"uri": rootURI, "name": root},
		},
		"capabilities": map[string]any{
			"general": map[string]any{"positionEncodings": []string{"utf-16"}},
			"textDocument": map[string]any{
				"definition":   map[string]any{"linkSupport": true},
				"declaration":  map[string]any{"linkSupport": true},
				"documentLink": map[string]any{"dynamicRegistration": false},
			},
			"workspace": map[string]any{"workspaceFolders": true, "configuration": true},
		},
		"clientInfo": map[string]string{"name": "bobo"},
	}
	if err := c.Call(ctx, "initialize", params, nil); err != nil {
		c.Close()
		return nil, fmt.Errorf("initialize %s: %w", argv[0], err)
	}
	if err := c.Notify("initialized", map[string]any{}); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// read dispatches responses to callers and answers server requests.
func (c *Client) read(r *bufio.Reader) {
	err := func() error {
		tp := textproto.NewReader(r)
		for {
			h, err := tp.ReadMIMEHeader()
			if err != nil {
				return err
			}
			n, err := strconv.Atoi(h.Get("Content-Length"))
			if err != nil || n < 0 || n > 64<<20 {
				return fmt.Errorf("bad Content-Length %q", h.Get("Content-Length"))
			}
			body := make([]byte, n)
			if _, err := io.ReadFull(r, body); err != nil {
				return err
			}
			var msg message
			if err := json.Unmarshal(body, &msg); err != nil {
				return err
			}
			switch {
			case msg.ID != nil && msg.Method != "":
				c.reply(msg)
			case msg.ID != nil:
				id, err := strconv.ParseInt(string(*msg.ID), 10, 64)
				if err != nil {
					continue
				}
				c.mu.Lock()
				ch := c.pending[id]
				delete(c.pending, id)
				c.mu.Unlock()
				if ch != nil {
					ch <- msg
				}
			}
		}
	}()
	c.mu.Lock()
	c.err = err
	for id, ch := range c.pending {
		close(ch)
		delete(c.pending, id)
	}
	c.mu.Unlock()
	close(c.done)
}

// reply answers a request from the server. bobo offers nothing, so each
// answer is empty: one null per workspace/configuration item, else null.
func (c *Client) reply(req message) {
	var result any
	if req.Method == "workspace/configuration" {
		var p struct {
			Items []json.RawMessage `json:"items"`
		}
		_ = json.Unmarshal(req.Params, &p)
		result = make([]any, len(p.Items))
	}
	raw, _ := json.Marshal(result)
	_ = c.write(message{JSONRPC: "2.0", ID: req.ID, Result: raw})
}

func (c *Client) write(msg message) error {
	body, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	c.wmu.Lock()
	defer c.wmu.Unlock()
	if _, err := fmt.Fprintf(c.in, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err = c.in.Write(body)
	return err
}

// Call sends a request and decodes its result into out, which may be nil.
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	id := c.next.Add(1)
	idRaw := json.RawMessage(strconv.FormatInt(id, 10))
	ch := make(chan message, 1)
	c.mu.Lock()
	if c.err != nil || c.isDone() {
		c.mu.Unlock()
		return ErrClosed
	}
	c.pending[id] = ch
	c.mu.Unlock()
	if err := c.write(message{JSONRPC: "2.0", ID: &idRaw, Method: method, Params: raw}); err != nil {
		c.forget(id)
		return err
	}
	select {
	case msg, ok := <-ch:
		if !ok {
			return ErrClosed
		}
		if msg.Error != nil {
			return msg.Error
		}
		if out == nil || len(msg.Result) == 0 {
			return nil
		}
		return json.Unmarshal(msg.Result, out)
	case <-ctx.Done():
		c.forget(id)
		_ = c.Notify("$/cancelRequest", map[string]any{"id": id})
		return ctx.Err()
	}
}

func (c *Client) forget(id int64) {
	c.mu.Lock()
	delete(c.pending, id)
	c.mu.Unlock()
}

func (c *Client) isDone() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// Notify sends a notification.
func (c *Client) Notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.write(message{JSONRPC: "2.0", Method: method, Params: raw})
}

// Open tells the server about a document once, with the text bobo shows.
func (c *Client) Open(uri, languageID, text string) error {
	c.mu.Lock()
	seen := c.opened[uri]
	c.opened[uri] = true
	c.mu.Unlock()
	if seen {
		return nil
	}
	return c.Notify("textDocument/didOpen", map[string]any{
		"textDocument": map[string]any{"uri": uri, "languageId": languageID, "version": 1, "text": text},
	})
}

// Definition returns where the symbol at pos in uri is defined.
func (c *Client) Definition(ctx context.Context, uri string, pos Position) ([]Location, error) {
	var raw json.RawMessage
	params := map[string]any{"textDocument": map[string]string{"uri": uri}, "position": pos}
	if err := c.Call(ctx, "textDocument/definition", params, &raw); err != nil {
		return nil, err
	}
	return parseLocations(raw)
}

// References returns locations referring to the symbol at pos in uri.
func (c *Client) References(ctx context.Context, uri string, pos Position) ([]Location, error) {
	var raw json.RawMessage
	params := map[string]any{"textDocument": map[string]string{"uri": uri}, "position": pos, "context": map[string]bool{"includeDeclaration": false}}
	if err := c.Call(ctx, "textDocument/references", params, &raw); err != nil {
		return nil, err
	}
	return parseLocations(raw)
}

// DocumentLinks returns links supplied by a server for one open document.
func (c *Client) DocumentLinks(ctx context.Context, uri string) ([]DocumentLink, error) {
	var links []DocumentLink
	if err := c.Call(ctx, "textDocument/documentLink", map[string]any{"textDocument": map[string]string{"uri": uri}}, &links); err != nil {
		return nil, err
	}
	return links, nil
}

// DocumentLink is an LSP link range and its resolved target.
type DocumentLink struct {
	Range  Range  `json:"range"`
	Target string `json:"target"`
}

// parseLocations accepts every shape a definition result may take: null,
// one Location, or an array of Location or LocationLink.
func parseLocations(raw json.RawMessage) ([]Location, error) {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil, nil
	}
	type link struct {
		Location
		TargetURI            string `json:"targetUri"`
		TargetSelectionRange Range  `json:"targetSelectionRange"`
	}
	var items []link
	if strings.HasPrefix(s, "{") {
		var one link
		if err := json.Unmarshal(raw, &one); err != nil {
			return nil, err
		}
		items = []link{one}
	} else if err := json.Unmarshal(raw, &items); err != nil {
		return nil, err
	}
	locs := make([]Location, 0, len(items))
	for _, it := range items {
		if it.TargetURI != "" {
			locs = append(locs, Location{URI: it.TargetURI, Range: it.TargetSelectionRange})
		} else if it.URI != "" {
			locs = append(locs, it.Location)
		}
	}
	return locs, nil
}

// Close asks the server to shut down, then ends the process.
func (c *Client) Close() {
	if !c.isDone() {
		ctx, cancel := context.WithTimeout(context.Background(), shutdownWait)
		_ = c.Call(ctx, "shutdown", nil, nil)
		cancel()
		_ = c.Notify("exit", nil)
	}
	_ = c.in.Close()
	select {
	case <-c.done:
	case <-timeAfter(shutdownWait):
		_ = c.cmd.Process.Kill()
	}
	_ = c.cmd.Wait()
}
