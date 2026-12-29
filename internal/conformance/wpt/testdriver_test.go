package wpt

import (
	"os"
	"path/filepath"
	"testing"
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
