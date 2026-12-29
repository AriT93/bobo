// IndexedDB requests run in order, with a task and a microtask checkpoint
// for each event. The broker owns transactions and the stored bytes.
((n, load, P) => {
 const {DOMException, TypeError, Event, EventTarget, Map, WeakMap, Set, of, JSON} = P
 const {IDBKeyRange,key,decode,cmp,query}=load("idbkey")
 const values=load("idbvalue")
 const secret={}, requests=new WeakMap, databases=new WeakMap, transactions=new WeakMap, stores=new WeakMap, indexes=new WeakMap, cursors=new WeakMap, records=new WeakMap
 const live=new Map, queue=[]
 let busy=false
 const error=name=>new DOMException("",name)
 const fail=name=>{throw error(name)}
 const need=(args,count)=>{if(args.length<count)throw new TypeError("missing argument")}
 const name=x=>{if(typeof x==="symbol")throw new TypeError();return String(x)}
 const names=items=>{
  const a=Array.from(items).sort()
  Object.defineProperties(a,{contains:{value:x=>a.includes(name(x))},item:{value:i=>a[i]??null},[Symbol.toStringTag]:{value:"DOMStringList"}})
  return a
 }
 const illegal=k=>{if(k!==secret)throw new TypeError("Illegal constructor")}
 const send=(message,callback)=>{
  if(n.origin()==="null")fail("SecurityError")
  queue.push([P.pack(message),callback,message.Op==="poll"])
  if(!busy) pump()
 }
 const pump=()=>{
  busy=true
  const reply=raw=>{
   const [,callback]=queue.shift()
   try{callback(JSON.parse(raw))}finally{busy=false;if(queue.length)pump()}
  }
  const call=()=>{
   const data=n.idb(queue[0][0],reply,queue[0][2])
   if(data!==undefined)reply(data)
  }
  if(n.idb())call()
  else n.post(call)
 }
 const event=(target,type,detail={},cancelable=false)=>{
  const e=new Event(type,{cancelable,bubbles:type==="error"||type==="abort"})
  for(const [k,v] of Object.entries(detail))Object.defineProperty(e,k,{value:v})
  return n.fire(target,e)
 }
 class IDBVersionChangeEvent extends Event {
  constructor(type,init={}){
   need(arguments,1);super(type,init)
   Object.defineProperties(this,{oldVersion:{value:Number(init.oldVersion??0)},newVersion:{value:init.newVersion==null?null:Number(init.newVersion)}})
  }
 }
 const versionEvent=(target,type,oldVersion,newVersion)=>n.fire(target,new IDBVersionChangeEvent(type,{oldVersion,newVersion}))
 class IDBRequest extends EventTarget {
  constructor(k,source,tx){illegal(k);super();requests.set(this,{source,tx,done:false,result:undefined,error:null})}
  get result(){const r=of(requests,this);if(!r.done)fail("InvalidStateError");return r.result}
  get error(){const r=of(requests,this);if(!r.done)fail("InvalidStateError");return r.error}
  get source(){return of(requests,this).source}
  get transaction(){return of(requests,this).tx}
  get readyState(){return of(requests,this).done?"done":"pending"}
 }
 class IDBOpenDBRequest extends IDBRequest {}
 class IDBRecord {
  constructor(k,data){illegal(k);records.set(this,data)}
  get key(){return of(records,this).key}
  get primaryKey(){return of(records,this).primaryKey}
  get indexKey(){return of(records,this).indexKey}
  get value(){return of(records,this).value}
 }
 P.handlers(IDBRequest,"success","error")
 P.handlers(IDBOpenDBRequest,"upgradeneeded","blocked")
 const finish=(req,value,err=null)=>{
  const r=requests.get(req)
  r.done=true;r.result=value;r.error=err
  let ok=event(req,err?"error":"success",{},!!err)
  if(err&&r.tx){
   if(ok)ok=event(r.tx,"error",{},true)
   if(ok)ok=event(r.tx.db,"error",{},true)
   if(ok)stop(r.tx,err)
  }
 }
 const status=tx=>of(transactions,tx)
 const active=tx=>{
  const t=status(tx)
  if(!t.active||t.ending)fail("TransactionInactiveError")
  return t
 }
 const write=tx=>{const t=active(tx);if(t.mode==="readonly")fail("ReadOnlyError");return t}
 const command=(t,op,extra={})=>({Op:op,Connection:t.db.id,Transaction:t.id,...extra})
 // Transactions that use the same store of a database run in the order they were
 // made, unless both only read. Each waits here until those before it are done.
 // lines has the last writer of a store and the readers after it. The host only
 // keeps the transactions of other pages apart.
 const lines=new Map
 const enter=(database,scope,mode,start)=>{
  const w={start,needs:0,next:[]},writes=mode==="readwrite"
  const own=[...scope].map(s=>`${database.length}:${database}${s}`)
  const after=p=>{p.next.push(w);w.needs++}
  for(const id of own){
   let l=lines.get(id)
   if(!l)lines.set(id,l={writer:null,readers:new Set})
   if(l.writer)after(l.writer)
   if(writes){
    l.readers.forEach(after)
    l.readers.clear();l.writer=w
   }else l.readers.add(w)
  }
  if(!w.needs)start()
  return ()=>{
   for(const id of own){
    const l=lines.get(id)
    if(!l)continue
    l.readers.delete(w)
    if(l.writer===w)l.writer=null
    if(!l.writer&&!l.readers.size)lines.delete(id)
   }
   for(const x of w.next)if(!--x.needs)x.start()
   w.next=[]
  }
 }
 const drive=tx=>{
  const t=status(tx)
  if(t.busy||!t.id||t.done)return
  t.active=false
  if(t.abort||!t.jobs.length){
   t.ending=true;t.busy=true
   send(command(t,t.abort?"abort":"commit"),res=>{
    t.done=true
    t.leave?.()
    t.error=t.error??(res.Error?error(res.Error):null)
    if(t.abort||t.error){
     for(const job of t.jobs)if(job.req)finish(job.req,undefined,error("AbortError"))
     event(tx,"abort")
    }else event(tx,"complete")
    t.jobs.length=0
    t.db.transactions.delete(tx)
    if(t.complete)t.complete(t.abort||t.error)
    if(t.db.closing&&!t.db.transactions.size)close(t.db)
   })
   return
  }
  const job=t.jobs.shift()
  t.busy=true
  send(command(t,job.op,job.data),res=>{
   t.busy=false
   if(t.abort){if(job.req)t.jobs.unshift(job);drive(tx);return}
   t.active=true
   if(res.Error){
    if(job.req)finish(job.req,undefined,error(res.Error))
    else stop(tx,error(res.Error))
   } else if(job.after){
    try{job.after(res)}catch(e){stop(tx,e)}
   } else if(job.req) {
    try{finish(job.req,job.convert(res))}catch(e){finish(job.req,undefined,e)}
   }
   n.post(()=>drive(tx))
  })
 }
 const stop=(tx,err)=>{
  const t=status(tx)
  if(t.done||t.abort)return
  t.abort=true;t.active=false;t.error=err
  drive(tx)
 }
 const add=(tx,op,data,convert,source,req)=>{
  const t=active(tx)
  if(convert)req??=new IDBRequest(secret,source,tx)
  t.jobs.push({op,data,convert,req})
  return req
 }
 class IDBTransaction extends EventTarget {
  constructor(k,db,scope,mode,id=0){
   illegal(k);super()
   const d=databases.get(db)
   transactions.set(this,{db:d,scope,mode,id,active:true,jobs:[],handles:new Map,error:null})
   d.transactions.add(this)
   n.post(()=>{const t=status(this);t.active=false;drive(this)})
  }
  get db(){return status(this).db.object}
  get mode(){return status(this).mode}
  get durability(){return "default"}
  get error(){return status(this).error}
  get objectStoreNames(){return names(status(this).scope)}
  objectStore(x){
   need(arguments,1)
   const t=status(this),s=name(x)
   if(t.done||t.ending)fail("InvalidStateError")
   if(!t.scope.has(s))fail("NotFoundError")
   if(!t.handles.has(s))t.handles.set(s,new IDBObjectStore(secret,this,t.db.schema.get(s)))
   return t.handles.get(s)
  }
  abort(){const t=status(this);if(t.ending||t.done||t.abort)fail("InvalidStateError");stop(this,null)}
  commit(){const t=active(this);t.ending=true;t.active=false;drive(this)}
 }
 P.handlers(IDBTransaction,"abort","complete","error")
 const close=d=>{
  if(d.closed)return
  d.closed=true;live.delete(d.id)
  send({Op:"close",Connection:d.id},()=>{})
 }
 const path=(x,optional=false)=>{
  if(x==null&&optional)return {}
  const Compound=Array.isArray(x),KeyPath=Compound?x.map(name):[name(x)]
  if(!KeyPath.length||KeyPath.some(s=>s!==""&&!s.split(".").every(p=>/^[$_\p{ID_Start}][$_\u200c\u200d\p{ID_Continue}]*$/u.test(p))))fail("SyntaxError")
  return {KeyPath,Compound}
 }
 const keyPath=s=>s.KeyPath==null?null:s.Compound?s.KeyPath:s.KeyPath[0]
 const schema=s=>({...s,Indexes:new Map(Object.entries(s.Indexes??{}))})
 const upgrade=d=>{
  if(!d.upgrade)fail("InvalidStateError")
  active(d.upgrade)
  return d.upgrade
 }
 class IDBDatabase extends EventTarget {
  constructor(k,name,version,id,schemas){
   illegal(k);super()
   const d={object:this,name,version,id,schema:new Map(Object.entries(schemas).map(([k,v])=>[k,schema(v)])),transactions:new Set}
   databases.set(this,d);live.set(id,d)
  }
  get name(){return of(databases,this).name}
  get version(){return of(databases,this).version}
  get objectStoreNames(){return names(of(databases,this).schema.keys())}
  createObjectStore(x,opts={}){
   need(arguments,1)
   const d=of(databases,this),tx=upgrade(d),Name=name(x)
   const s={Name,...path(opts?.keyPath,true),AutoIncrement:!!opts?.autoIncrement}
   if(d.schema.has(Name))fail("ConstraintError")
   if(s.AutoIncrement&&(s.Compound||s.KeyPath?.[0]===""))fail("InvalidAccessError")
   add(tx,"createStore",{Store:Name,Schema:s})
   d.schema.set(Name,schema(s));status(tx).scope.add(Name)
   return tx.objectStore(Name)
  }
  deleteObjectStore(x){
   need(arguments,1)
   const d=of(databases,this),tx=upgrade(d),Store=name(x)
   if(!d.schema.has(Store))fail("NotFoundError")
   add(tx,"deleteStore",{Store})
   d.schema.delete(Store);status(tx).scope.delete(Store);status(tx).handles.delete(Store)
  }
  transaction(storeNames,mode="readonly",options={}){
   need(arguments,1)
   const d=of(databases,this)
   if(d.closing||d.upgrade)fail("InvalidStateError")
   if(!["readonly","readwrite"].includes(mode))throw new TypeError()
   const scope=new Set(typeof storeNames==="string"?[storeNames]:Array.from(storeNames,name))
   if(!scope.size)fail("InvalidAccessError")
   for(const s of scope)if(!d.schema.has(s))fail("NotFoundError")
   const tx=new IDBTransaction(secret,this,scope,mode),t=status(tx)
   const begin=()=>send({Op:"begin",Connection:d.id,Scope:[...scope],Mode:mode},res=>{
    if(res.Blocked){P.setTimeout(begin,20);return}
    if(res.Error){t.done=true;t.leave();t.error=error(res.Error);event(tx,"abort");d.transactions.delete(tx);return}
    t.id=res.Transaction;drive(tx)
   })
   t.leave=enter(d.name,scope,mode,begin)
   return tx
  }
  close(){const d=of(databases,this);d.closing=true;if(!d.transactions.size)close(d)}
 }
 P.handlers(IDBDatabase,"abort","close","error","versionchange")
 const lookup=(v,path)=>{
  if(path==="")return v
  for(const p of path.split(".")){
   if(v==null||!Object.hasOwn(v,p)&&!(p==="length"&&(typeof v==="string"||Array.isArray(v)))&&!load("blob").is(v))return undefined
   v=v[p]
  }
  return v
 }
 const extract=(v,s)=>s.Compound?s.KeyPath.map(p=>lookup(v,p)):lookup(v,s.KeyPath[0])
 const inject=(v,path,value)=>{
  const parts=path.split(".")
  for(const p of parts.slice(0,-1)){
   if(!v||typeof v!=="object")fail("DataError")
   if(!Object.hasOwn(v,p))Object.defineProperty(v,p,{value:{},writable:true,configurable:true,enumerable:true})
   v=v[p]
  }
  if(!v||typeof v!=="object")fail("DataError")
  Object.defineProperty(v,parts.at(-1),{value,writable:true,configurable:true,enumerable:true})
 }
 const storeState=o=>{
  const s=of(stores,o)
  if(status(s.tx).db.schema.get(s.schema.Name)!==s.schema)fail("InvalidStateError")
  return s
 }
 const source=o=>{
  if(stores.has(o))return {...storeState(o),index:""}
  const i=of(indexes,o),s=storeState(i.store)
  if(s.schema.Indexes.get(i.index.Name)!==i.index)fail("InvalidStateError")
  return {...s,index:i.index.Name}
 }
 const put=(o,op,value,input,cursor)=>{
  const {tx,schema:s}=storeState(o)
  write(tx)
  if(s.KeyPath&&input!==undefined&&!cursor)fail("DataError")
  if(!s.KeyPath&&input===undefined&&!s.AutoIncrement)fail("DataError")
  const v=load("messaging").clone(value)[0]
  const primary=s.KeyPath?extract(v,s):input
  if(primary===undefined&&!s.AutoIncrement)fail("DataError")
  if(primary===undefined&&s.KeyPath)inject(v,s.KeyPath[0],undefined)
  const Key=primary===undefined?null:key(primary)
  if(cursor&&(!Key||cmp(Key,cursor.primary)!==0))fail("DataError")
  const Indexes=indexKeys(v,s.Indexes)
  return add(tx,op,{Store:s.Name,Key,Record:{Value:values.encode(v),Indexes}},r=>decode(r.Key),cursor?.object??o)
 }
 const indexKeys=(v,indexes)=>{
  const Indexes=Object.create(null)
  for(const [name,i] of indexes){
   const x=extract(v,i),keys=[]
   for(const k of i.MultiEntry&&Array.isArray(x)?x:[x]){
    try{keys.push(key(k))}catch(e){if(e.name!=="DataError")throw e}
   }
   if(keys.length)Indexes[name]=keys
  }
  return Indexes
 }
 const read=(o,row)=>{
  const {schema:s}=source(o)
  const v=values.read(row.Value)
  if(s.AutoIncrement&&s.KeyPath&&extract(v,s)===undefined)inject(v,s.KeyPath[0],decode(row.Primary))
  return v
 }
 const request=(o,op,q,required,convert,extra={})=>{
  const {tx,schema,index}=source(o)
  active(tx)
  return add(tx,op,{Store:schema.Name,Index:index,HasIndex:indexes.has(o),Range:query(q,required),...extra},convert,o)
 }
 const many=(o,q,count,keys)=>{
  if(count!==undefined&&(!Number.isFinite(+count)||count<0||count>4294967295))throw new TypeError()
  let direction="next"
  if(q!==null&&typeof q==="object"&&!Array.isArray(q)&&!(q instanceof Date)&&!(q instanceof ArrayBuffer)&&!ArrayBuffer.isView(q)&&!(q instanceof IDBKeyRange)){
   const options=q
   q=options.query
   count=options.count
   direction=options.direction??"next"
   if(count!==undefined&&(!Number.isFinite(+count)||count<0||count>4294967295))throw new TypeError()
  }
  if(!["next","prev","nextunique","prevunique"].includes(direction))throw new TypeError()
  return request(o,"getAll",q,false,r=>(r.Rows??[]).map(row=>keys?decode(row.Primary):read(o,row)),{Count:Math.trunc(count??0),HasCount:count!==undefined&&+count!==0,Direction:direction,KeysOnly:keys})
 }
 const allRecords=(o,options={})=>{
  options??={}
  const q=options.query,count=options.count,direction=options.direction??"next"
  if(count!==undefined&&(!Number.isFinite(+count)||count<0||count>4294967295))throw new TypeError()
  if(!["next","prev","nextunique","prevunique"].includes(direction))throw new TypeError()
  return request(o,"getAllRecords",q,false,r=>(r.Rows??[]).map(row=>new IDBRecord(secret,{key:decode(row.Key),primaryKey:decode(row.Primary),indexKey:indexes.has(o)?decode(row.Key):undefined,value:read(o,row)})),{Count:Math.trunc(count??0),HasCount:count!==undefined&&+count!==0,Direction:direction})
 }
 const openCursor=(o,q,direction,keys)=>{
  if(!["next","prev","nextunique","prevunique"].includes(direction))throw new TypeError()
  const req=request(o,"cursor",q,false,r=>cursorResult(req,r,direction,keys),{Direction:direction,KeysOnly:keys})
  return req
 }
 const cursorResult=(req,r,direction,keys)=>{
  if(!r.Cursor)return null
  let cursor=requests.get(req).result
  if(!cursor)cursor=keys?new IDBCursor(secret,req):new IDBCursorWithValue(secret,req)
  const row=r.Rows[0],c=cursors.get(cursor)
  Object.assign(c,{id:r.Cursor,key:row.Key,primary:row.Primary,direction,ready:true,value:keys?undefined:read(req.source,row)})
  return cursor
 }
 const methods={
  get(q){need(arguments,1);return request(this,"get",q,true,r=>r.Rows?.length?read(this,r.Rows[0]):undefined)},
  getKey(q){need(arguments,1);return request(this,"get",q,true,r=>decode(r.Rows?.[0]?.Primary),{KeysOnly:true})},
  getAll(q,count){return many(this,q,count,false)},
  getAllKeys(q,count){return many(this,q,count,true)},
  getAllRecords(options={}){return allRecords(this,options)},
  count(q){return request(this,"count",q,false,r=>r.Count)},
  openCursor(q,direction="next"){return openCursor(this,q,direction,false)},
  openKeyCursor(q,direction="next"){return openCursor(this,q,direction,true)}
 }
 class IDBObjectStore {
  constructor(k,tx,schema){illegal(k);stores.set(this,{tx,schema,handles:new Map})}
  get name(){return of(stores,this).schema.Name}
  get keyPath(){return keyPath(of(stores,this).schema)}
  get autoIncrement(){return !!of(stores,this).schema.AutoIncrement}
  get transaction(){return of(stores,this).tx}
  get indexNames(){return names(of(stores,this).schema.Indexes.keys())}
  put(value,key){need(arguments,1);return put(this,"put",value,key)}
  add(value,key){need(arguments,1);return put(this,"add",value,key)}
  delete(q){need(arguments,1);write(storeState(this).tx);return request(this,"delete",q,true,()=>undefined)}
  clear(){write(storeState(this).tx);return request(this,"clear",null,false,()=>undefined)}
  index(x){
   need(arguments,1)
   const s=storeState(this),k=name(x)
   if(status(s.tx).done||status(s.tx).ending)fail("InvalidStateError")
   if(!s.schema.Indexes.has(k))fail("NotFoundError")
   if(!s.handles.has(k))s.handles.set(k,new IDBIndex(secret,this,s.schema.Indexes.get(k)))
   return s.handles.get(k)
  }
  createIndex(x,p,options={}){
   need(arguments,2)
   const s=storeState(this),Name=name(x)
   if(status(s.tx).mode!=="versionchange")fail("InvalidStateError")
   active(s.tx)
   if(s.schema.Indexes.has(Name))fail("ConstraintError")
   const Definition={Name,...path(p),Unique:!!options?.unique,MultiEntry:!!options?.multiEntry}
   if(Definition.Compound&&Definition.MultiEntry)fail("InvalidAccessError")
   add(s.tx,"createIndex",{Store:s.schema.Name,Index:Name,Definition})
   // Existing records must be indexed before later requests see the index.
   const t=status(s.tx), Store=s.schema.Name, definitions=new Map(s.schema.Indexes)
   definitions.set(Name,Definition)
   t.jobs.push({op:"getAll",data:{Store},after:r=>{
    const jobs=(r.Rows??[]).map(row=>({
     op:"put",data:{Store,Key:row.Primary,Record:{Value:row.Value,Indexes:indexKeys(read(this,row),definitions)}}
    }))
    t.jobs.unshift(...jobs)
   }})
   s.schema.Indexes.set(Name,Definition)
   return this.index(Name)
  }
  deleteIndex(x){
   need(arguments,1)
   const s=storeState(this),Index=name(x)
   if(status(s.tx).mode!=="versionchange")fail("InvalidStateError")
   active(s.tx)
   if(!s.schema.Indexes.has(Index))fail("NotFoundError")
   add(s.tx,"deleteIndex",{Store:s.schema.Name,Index})
   s.schema.Indexes.delete(Index);s.handles.delete(Index)
  }
 }
 class IDBIndex {
  constructor(k,store,index){illegal(k);indexes.set(this,{store,index})}
  get name(){return of(indexes,this).index.Name}
  get objectStore(){return of(indexes,this).store}
  get keyPath(){return keyPath(of(indexes,this).index)}
  get unique(){return !!of(indexes,this).index.Unique}
  get multiEntry(){return !!of(indexes,this).index.MultiEntry}
 }
 for(const C of [IDBObjectStore,IDBIndex])Object.assign(C.prototype,methods)
 const position=o=>{
  const c=of(cursors,o)
  active(c.req.transaction)
  if(!c.ready)fail("InvalidStateError")
  return c
 }
 const move=(o,x,count,primary)=>{
  const c=position(o),s=source(c.req.source)
  if(!Number.isInteger(count)||count<1||count>4294967295)throw new TypeError()
  const Key=x===undefined?null:key(x)
  const Primary=primary===undefined?null:key(primary)
  if(Key&&(cmp(Key,c.key)||Primary&&cmp(Primary,c.primary))*(c.direction.startsWith("prev")?-1:1)<=0)fail("DataError")
  c.ready=false;requests.get(c.req).done=false
  add(s.tx,"continue",{Cursor:c.id,Store:s.schema.Name,Index:s.index,HasIndex:indexes.has(c.req.source),KeysOnly:!(o instanceof IDBCursorWithValue),Key,Primary,Count:count},r=>cursorResult(c.req,r,c.direction,! (o instanceof IDBCursorWithValue)),o,c.req)
 }
 class IDBCursor {
  constructor(k,req){illegal(k);cursors.set(this,{req,object:this})}
  get source(){return of(cursors,this).req.source}
  get request(){return of(cursors,this).req}
  get direction(){return of(cursors,this).direction}
  get key(){return decode(of(cursors,this).key)}
  get primaryKey(){return decode(of(cursors,this).primary)}
  continue(x){move(this,x,1)}
  advance(count){move(this,undefined,+count)}
  continuePrimaryKey(x,primary){
   need(arguments,2)
   const c=of(cursors,this)
   active(c.req.transaction)
   source(c.req.source)
   if(!indexes.has(c.req.source)||c.direction.endsWith("unique"))fail("InvalidAccessError")
   if(!c.ready)fail("InvalidStateError")
   if(x===undefined||primary===undefined)fail("DataError")
   move(this,x,1,primary)
  }
  delete(){
   const c=position(this),s=source(this.source)
   write(s.tx)
   if(!(this instanceof IDBCursorWithValue))fail("InvalidStateError")
   return add(s.tx,"delete",{Store:s.schema.Name,Range:{Lower:c.primary,Upper:c.primary}},()=>undefined,this)
  }
  update(v){
   need(arguments,1)
   const c=position(this)
   if(!(this instanceof IDBCursorWithValue))fail("InvalidStateError")
   return put(indexes.get(this.source)?.store??this.source,"put",v,decode(c.primary),c)
  }
 }
 class IDBCursorWithValue extends IDBCursor { get value(){return of(cursors,this).value} }
 const deliver=res=>{
   for(const id of res.Closed??[]){
    const d=live.get(id)
    if(!d)continue
    live.delete(id);d.closed=d.closing=true
    for(const tx of d.transactions)stop(tx,error("AbortError"))
    event(d.object,"close")
   }
   for(const [id,version] of Object.entries(res.Changes??{})){
    const d=live.get(+id)
    if(d&&!d.closing)versionEvent(d.object,"versionchange",d.version,version||null)
   }
 }
 const poll=()=>{
  if(!live.size)return
  send({Op:"poll",Handles:[...live.keys()]},res=>{
   deliver(res)
   if(live.size)P.setTimeout(poll,100)
  })
 }
 const open=(Op,Name,Version)=>{
  const req=new IDBOpenDBRequest(secret,null,null),r=requests.get(req)
  let blocked=false
  const opened=res=>{
   if(res.Error){finish(req,undefined,error(res.Error));return}
   if(res.Blocked){
    if(!blocked){
     blocked=true
     send({Op:"poll"},r=>{
      deliver(r)
      send({Op,Name,Version},again=>{
       if(again.Blocked){versionEvent(req,"blocked",res.Version,Version||null);P.setTimeout(attempt,30)}
       else opened(again)
      })
     })
     return
    }
    P.setTimeout(attempt,30)
    return
   }
   if(Op==="deleteDatabase"){
    r.done=true;versionEvent(req,"success",res.Version,null)
    return
   }
   const db=new IDBDatabase(secret,Name,Version||res.Version||1,res.Connection,res.Schema)
   const d=databases.get(db)
   if(live.size===1&&n.idb())P.setTimeout(poll,100)
   if(!res.Upgrade){finish(req,db);return}
   const tx=d.upgrade=new IDBTransaction(secret,db,new Set(d.schema.keys()),"versionchange",res.Transaction)
   r.tx=tx;r.result=db;r.done=true
   status(tx).complete=aborted=>{
    d.upgrade=null;r.tx=null
    if(aborted||d.closing){d.version=res.Version;live.delete(d.id);finish(req,undefined,error("AbortError"))}
    else finish(req,db)
   }
   versionEvent(req,"upgradeneeded",res.Version,d.version)
  }
  const attempt=()=>send({Op,Name,Version},opened)
  attempt()
  return req
 }
 class IDBFactory {
  constructor(k){illegal(k)}
  open(x,version){
   need(arguments,1)
   if(version!==undefined&&(!Number.isFinite(+version)||Math.trunc(+version)<=0||version>Number.MAX_SAFE_INTEGER))throw new TypeError("invalid version")
   return open("open",name(x),Math.trunc(version??0))
  }
  deleteDatabase(x){need(arguments,1);return open("deleteDatabase",name(x),0)}
  cmp(a,b){need(arguments,2);return cmp(key(a),key(b))}
  databases(){return new P.Promise((resolve,reject)=>send({Op:"databases"},r=>r.Error?reject(error(r.Error)):resolve(Object.entries(r.Databases).map(([name,version])=>({name,version})))))}
 }
 const globals={IDBFactory,IDBDatabase,IDBTransaction,IDBObjectStore,IDBIndex,IDBCursor,IDBCursorWithValue,IDBKeyRange,IDBRequest,IDBOpenDBRequest,IDBRecord,IDBVersionChangeEvent}
 for(const C of Object.values(globals))P.finish(C)
 globals.indexedDB=new IDBFactory(secret)
 return {globals}
})
