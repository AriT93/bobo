package firefox

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/AriT93/bobo/internal/bidi"
	"github.com/AriT93/bobo/internal/engine"
	"github.com/gobwas/ws"
	"github.com/gobwas/ws/wsutil"
)

func TestWaitChangeRecoversFromStalledProbes(t *testing.T) {
	commands := make(chan int, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, _, _, err := ws.UpgradeHTTP(r, w)
		if err != nil {
			return
		}
		defer conn.Close()
		for count := 1; ; count++ {
			data, err := wsutil.ReadClientText(conn)
			if err != nil {
				return
			}
			var cmd struct {
				ID     uint64 `json:"id"`
				Method string `json:"method"`
			}
			if json.Unmarshal(data, &cmd) != nil || cmd.Method != "script.evaluate" {
				return
			}
			commands <- count
			if count <= 2 { // Leave the baseline and first watch probe unanswered.
				continue
			}
			value := "https://example.test/\n1\nold"
			if count >= 4 {
				value = "https://example.test/\n1\nnew"
			}
			encoded, _ := json.Marshal(value)
			reply := fmt.Sprintf(`{"type":"success","id":%d,"result":{"type":"success","result":{"type":"string","value":%s}}}`, cmd.ID, encoded)
			if wsutil.WriteServerText(conn, []byte(reply)) != nil {
				return
			}
		}
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	client, err := bidi.Dial(ctx, "ws"+strings.TrimPrefix(server.URL, "http"))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	h := &host{Client: client, ctx: ctx}
	tab := &tab{group: &group{host: h}, id: "tab", changed: make(chan struct{}), url: "https://example.test/"}
	change, err := tab.WaitChange(ctx, time.Time{})
	if err != nil || change != engine.TextChanged {
		t.Fatalf("WaitChange = %v, %v; probes sent: %d", change, err, len(commands))
	}
	if len(commands) != 4 {
		t.Fatalf("sent %d probes; want two stalled probes and two completed probes", len(commands))
	}
}
