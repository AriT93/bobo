package broker

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIndexedDBPages(t *testing.T) {
	b, _ := newBroker(t, "content", Limits{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer server.Close()
	p, q := open(t, b, server.URL), open(t, b, server.URL)
	want(t, p, `new Promise((resolve,reject)=>{
 const r=indexedDB.open("test")
 r.onupgradeneeded=()=>r.result.createObjectStore("s").put({v:42},"k")
 r.onsuccess=()=>{window.db=r.result;db.onversionchange=e=>db.close();resolve(db.version)}
 r.onerror=()=>reject(r.error)
 })`, "1")
	want(t, q, `new Promise((resolve,reject)=>{
 const r=indexedDB.open("test",2)
 r.onsuccess=()=>{
 const get=r.result.transaction("s").objectStore("s").get("k")
 get.onsuccess=()=>resolve(get.result.v)
 get.onerror=()=>reject(get.error)
 }
 r.onerror=()=>reject(r.error)
 })`, "42")
	want(t, open(t, b, "about:blank"), `try{indexedDB.open("test")}catch(e){e.name}`, "SecurityError")
}

// A connection keeps a database in memory. The frames of one page may not take
// every place there is.
func TestIndexedDBPlacesAreShared(t *testing.T) {
	var pool databasePool
	if err := pool.init(""); err != nil {
		t.Fatal(err)
	}
	const greedy = "https://greedy.test"
	got := 0
	for i := range 2 * maxDBOrigins {
		if pool.acquire(fmt.Sprintf("https://s%d.greedy.test", i), greedy) != nil {
			got++ // and stays busy
		}
	}
	if got != maxDBSiteOrigins {
		t.Errorf("one page got %d places, want %d", got, maxDBSiteOrigins)
	}
	if pool.acquire("https://mail.test", "https://mail.test") == nil {
		t.Error("no place for another site")
	}
}
