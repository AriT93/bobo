package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"sync"

	"github.com/AriT93/bobo/engine/idb"
	"github.com/AriT93/bobo/engine/js"
	"github.com/AriT93/bobo/engine/webidl/idl"
)

// IndexedDBHost runs database operations for the origin of this page.
type IndexedDBHost interface {
	IndexedDB(context.Context, []byte) ([]byte, error)
}

func (n *natives) indexedDB() {
	w := n.w
	local := sync.OnceValue(idb.New)
	// Stored values are base64, which would take a script long to work out.
	n.add("toBase64", 1, func(c *js.Call) (js.Value, error) {
		b, err := bytesArg(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		return c.Realm.NewString(base64.StdEncoding.EncodeToString(b))
	})
	n.add("fromBase64", 1, func(c *js.Call) (js.Value, error) {
		s, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		b, err := base64.StdEncoding.DecodeString(s)
		if err != nil {
			return js.Undefined, w.exception(c.Realm, idl.NewDOMException("DataCloneError", "invalid stored value"))
		}
		return newBytes(c.Realm, b)
	})
	n.add("idb", 3, func(c *js.Call) (js.Value, error) {
		if c.Len() == 0 {
			_, ok := w.host.(IndexedDBHost)
			return js.Bool(ok), nil
		}
		raw, err := str0(c, 0)
		if err != nil {
			return js.Undefined, err
		}
		ctx := w.ctx
		if w.Origin() == "null" {
			return js.Undefined, w.exception(c.Realm, idl.NewDOMException("SecurityError", "opaque origin"))
		}
		if len(raw) > idb.MaxMessage {
			return c.Realm.NewString(`{"Error":"QuotaExceededError"}`)
		}
		h, ok := w.host.(IndexedDBHost)
		if !ok {
			var req idb.Request
			if err := json.Unmarshal([]byte(raw), &req); err != nil {
				return c.Realm.NewString(`{"Error":"DataError"}`)
			}
			data, err := json.Marshal(local().Do(1, req))
			if err != nil || len(data) > idb.MaxMessage {
				return c.Realm.NewString(`{"Error":"QuotaExceededError"}`)
			}
			return c.Realm.NewString(string(data))
		}
		return js.Undefined, w.background(c.Arg(1), w.rt.ToBool(c.Arg(2)), func() answer {
			data, err := h.IndexedDB(ctx, []byte(raw))
			if err != nil {
				return failure(`{"Error":"UnknownError"}`)
			}
			return failure(string(data))
		})
	})
}
