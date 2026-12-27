package web

import "testing"

func TestIndexedDB(t *testing.T) {
	runScript(t, nil, `
 const result = r => new Promise((ok,fail)=>{r.onsuccess=()=>ok(r.result);r.onerror=()=>fail(r.error)})
 const open=indexedDB.open("test",1)
 open.onupgradeneeded=()=>{
  const s=open.result.createObjectStore("rows",{autoIncrement:true,keyPath:"id"})
  s.createIndex("labels","labels",{multiEntry:true})
  const v={labels:["a","b"],view:new Uint8Array([1,2]),map:new Map([[1,"one"]])}
  v.self=v
  s.add(v)
 }
 const db=await result(open)
 const tx=db.transaction("rows")
 const s=tx.objectStore("rows")
 const row=await result(s.index("labels").get("a"))
 eq([row.id,row.view[1],row.map.get(1),row.self===row],[1,2,"one",true])
 eq(await result(s.getAllKeys()),[1])
 const c=await result(s.openCursor())
 eq([c.key,c.value.id],[1,1])
 c.continue()
 eq(await result(c.request),null)
 db.close()
 eq(indexedDB.cmp(2,"2"),-1)
 eq(IDBKeyRange.bound("a","b",true).includes("a"),false)
 eq(await thrown(()=>indexedDB.cmp(NaN,1)),"DataError")
 `)
}
