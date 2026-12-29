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

func TestIndexedDBGetAllOptionsAndRecords(t *testing.T) {
	runScript(t, nil, `
 const result = r => new Promise((ok,fail)=>{r.onsuccess=()=>ok(r.result);r.onerror=()=>fail(r.error)})
 const open=indexedDB.open("all-options",1)
 open.onupgradeneeded=()=>{
  const s=open.result.createObjectStore("rows")
  s.createIndex("group","group")
  for(const [k,group] of [[1,"a"],[2,"a"],[3,"a"],[4,"b"]])s.put({group,k},k)
 }
 const db=await result(open), tx=db.transaction("rows"), s=tx.objectStore("rows"), i=s.index("group")
 eq((await result(s.getAll({direction:"prev",count:2}))).map(x=>x.k),[4,3],"store values")
 eq(await result(s.getAllKeys({direction:"prev",query:IDBKeyRange.lowerBound(2),count:1})),[4],"store keys")
 eq((await result(i.getAll({direction:"prevunique"}))).map(x=>x.k),[4,1],"prevunique chooses the lowest primary key per index key")
 eq(await result(i.getAllKeys({direction:"prevunique"})),[4,1],"prevunique keys")
 eq((await result(i.getAll({direction:"prev"}))).map(x=>x.k),[4,3,2,1],"getAll prev keeps duplicate index entries in reverse order")
 eq(await result(i.getAllKeys({direction:"prev"})),[4,3,2,1],"getAllKeys prev keeps duplicate index entries in reverse order")
 eq((await result(i.getAll({direction:"nextunique"}))).map(x=>x.k),[1,4],"getAll nextunique keeps the first primary key for each index key")
 eq(await result(i.getAllKeys({direction:"nextunique"})),[1,4],"getAllKeys nextunique")
 eq((await result(i.getAll({direction:"prevunique"}))).map(x=>x.k),[4,1],"getAll prevunique keeps the lowest primary key for each index key")
 eq(await result(i.getAllKeys({direction:"prevunique"})),[4,1],"getAllKeys prevunique")
 eq((await result(s.getAll({direction:"next",count:0.5}))).map(x=>x.k),[1,2,3,4],"fractional count converts to zero, meaning no limit")
 eq((await result(s.getAll({direction:"next",count:0}))).map(x=>x.k),[1,2,3,4],"zero count means no limit")
 eq((await result(s.getAll({direction:"next",count:1.9}))).map(x=>x.k),[1],"count converts once to unsigned long")
 for(const direction of ["next","prev","nextunique","prevunique"]){
  const cursorRows=[]
  let cursor=await result(i.openCursor(undefined,direction))
  while(cursor){cursorRows.push([cursor.key,cursor.primaryKey]);cursor.continue();cursor=await result(cursor.request)}
  const records=await result(i.getAllRecords({direction}))
  eq(records.map(r=>[r.key,r.primaryKey]),cursorRows,direction+" records follow cursor order")
 }
 const records=await result(i.getAllRecords({direction:"next",query:"a"}))
 eq(records.map(r=>[r.key,r.primaryKey,r.indexKey,r.value.k]),[["a",1,"a",1],["a",2,"a",2],["a",3,"a",3]],"index records")
 const storeRecords=await result(s.getAllRecords({direction:"prev",count:1}))
 eq(storeRecords.map(r=>[r.key,r.primaryKey,r.indexKey??null,r.value.k]),[[4,4,null,4]],"store records")
 db.close()
 `)
}

// Plain values are stored as JSON and others as a graph. A page must not be
// able to tell which.
func TestIndexedDBValues(t *testing.T) {
	runScript(t, nil, `
 const result = r => new Promise((ok,fail)=>{r.onsuccess=()=>ok(r.result);r.onerror=()=>fail(r.error)})
 const open=indexedDB.open("values",1)
 open.onupgradeneeded=()=>open.result.createObjectStore("rows")
 const db=await result(open)
 const trip=async v=>{
  const s=db.transaction("rows","readwrite").objectStore("rows")
  s.put(v,1)
  return result(s.get(1))
 }
 for(const v of [null,true,1.5,"","\ud800",[],{},[[]],[1,[2,{a:null}]],{b:1,a:[{}],2:"x",1:"y"}]){
  const got=await trip(v)
  eq(JSON.stringify(got),JSON.stringify(v))
 }
 eq(await trip(undefined),undefined)
 eq(Object.is(await trip(-0),-0),true)
 eq(Object.is((await trip({a:[-0]})).a[0],-0),true)
 eq(Number.isNaN((await trip([NaN]))[0]),true)
 eq((await trip([1n]))[0]===1n,true)
 const u=await trip({a:undefined})
 eq(["a" in u,u.a===undefined],[true,true])

 const hole=[0,1,2]
 delete hole[1]
 let got=await trip(hole)
 eq([got.length,1 in got],[3,false])
 hole.name="x"
 got=await trip(hole)
 eq([got.length,1 in got,got.name],[3,false,"x"])
 got=await trip(Object.assign([1],{name:"x"}))
 eq([got.length,got[0],got.name],[1,1,"x"])

 const one={}
 got=await trip([one,one])
 eq(got[0]===got[1],true)
 const own=await trip(JSON.parse('{"__proto__":{"a":1}}'))
 eq([Object.keys(own),Object.getPrototypeOf(own)===Object.prototype],[["__proto__"],true])

 let deep=[]
 for(let i=0;i<5000;i++)deep=[deep]
 got=await trip(deep)
 let n=0
 while(got.length){got=got[0];n++}
 eq(n,5000)

 eq((await trip({toJSON:1})).toJSON,1)
 `)
}

// Transactions of the same store run in the order in which they were made, and
// any number may wait.
func TestIndexedDBOrder(t *testing.T) {
	runScript(t, nil, `
 const result = r => new Promise((ok,fail)=>{r.onsuccess=()=>ok(r.result);r.onerror=()=>fail(r.error)})
 const make=async name=>{
  const open=indexedDB.open(name,1)
  open.onupgradeneeded=()=>{open.result.createObjectStore("a");open.result.createObjectStore("b")}
  return result(open)
 }
 const db=await make("order"),other=await result(indexedDB.open("order"))
 const got=[],done=[]
 for(let i=0;i<60;i++){
  const from=i%2?db:other
  const w=from.transaction(i%3?["a"]:["a","b"],"readwrite")
  w.objectStore("a").put(i,1)
  if(i%7===3)w.abort()
  for(const d of [db,other])done.push(result(d.transaction(["b","a"]).objectStore("a").get(1)).then(v=>got.push(v)))
 }
 await Promise.all(done)
 const want=[]
 for(let i=0,last;i<60;i++){if(i%7!==3)last=i;want.push(last,last)}
 eq(got,want)

 const many=[]
 for(let i=0;i<50;i++)many.push(result(db.transaction("a").objectStore("a").get(1)))
 eq((await Promise.all(many)).every(v=>v===want.at(-1)),true)

 // A transaction of another store does not wait.
 const log=[],slow=db.transaction("a","readwrite")
 let spin=5
 const again=()=>{if(spin--)slow.objectStore("a").get(1).onsuccess=again;else log.push("slow")}
 again()
 await result(db.transaction("b","readwrite").objectStore("b").put(1,1))
 log.push("b")
 await result(db.transaction("a").objectStore("a").get(1))
 eq(log,["b","slow"])
 `)
}
