package wpt

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/AriT93/bobo/internal/conformance"
)

func TestTestdriverInputAdapter(t *testing.T) {
	dir := t.TempDir()
	page := `<!doctype html><script>window.test_driver_internal={}</script>
<script src="/resources/testdriver-vendor.js"></script>
<button id="b">click</button><input id="i">
<script>
window.seen=[]; b.addEventListener('click',e=>seen.push('click:'+e.isTrusted));
i.addEventListener('keydown',e=>{seen.push(e.key+':'+e.isTrusted);Promise.resolve().then(()=>seen.push('micro'))});
(async()=>{
  await test_driver_internal.click(b);
  await test_driver_internal.action_sequence([{type:'pointer',actions:[{type:'pointerMove',origin:b,x:0,y:0},{type:'pointerDown',button:0},{type:'pointerUp',button:0}]}]);
  i.focus();
  await test_driver_internal.action_sequence([{type:'key',actions:[{type:'keyDown',value:'b'},{type:'keyUp',value:'b'}]}]);
  await test_driver_internal.send_keys(i,'A\uE004');
  window.__report(JSON.stringify([0,'',[[seen.join(','),'']]]));
})().catch(e=>window.__report(JSON.stringify([1,String(e),[]])));
</script>`
	if err := os.WriteFile(filepath.Join(dir, "input.html"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &pageHost{dir: dir, testdriver: true, origin: pageOrigin}
	result, err := h.run("input.html")
	if err != nil {
		t.Fatal(err)
	}
	if result != `[0,"",[["click:true,click:true,b:true,micro,A:true,micro,Tab:true,micro",""]]]` {
		t.Fatalf("adapter result = %s; console = %v", result, h.log)
	}
}

func TestTestdriverClickUsesViewportCoordinates(t *testing.T) {
	cache, err := conformance.CacheDir()
	if err != nil {
		t.Fatal(err)
	}
	wpt := filepath.Join(cache, conformance.WPTAPIs.Name+"-"+conformance.WPTAPIs.Commit)
	driver, err := os.ReadFile(filepath.Join(wpt, "resources", "testdriver.js"))
	if err != nil {
		if os.IsNotExist(err) {
			t.Skip("pinned WPT checkout is not present in CONFORMANCE_CACHE")
		}
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "resources"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "resources", "testdriver.js"), driver, 0o600); err != nil {
		t.Fatal(err)
	}
	page := `<!doctype html>
<style>body { margin: 0 } button { position: absolute; left: 220px; top: 140px; width: 120px; height: 40px }</style>
<button id="target">click</button>
<script src="/resources/testdriver.js"></script>
<script src="/resources/testdriver-vendor.js"></script>
<script>
let clicks = 0;
target.addEventListener("click", () => clicks++);
test_driver.click(target).then(() => __report(JSON.stringify([0,"",[[String(clicks),""]]])),
  e => __report(JSON.stringify([1,String(e),[]])));
</script>`
	if err := os.WriteFile(filepath.Join(dir, "click.html"), []byte(page), 0o600); err != nil {
		t.Fatal(err)
	}
	h := &pageHost{dir: dir, testdriver: true, origin: pageOrigin}
	result, err := h.run("click.html")
	if err != nil {
		t.Fatal(err)
	}
	if result != `[0,"",[["1",""]]]` {
		t.Fatalf("real testdriver.js click result = %s; console = %v", result, h.log)
	}
}
