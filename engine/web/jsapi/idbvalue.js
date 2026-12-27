// A graph of references keeps cycles and shared buffers. The clone first
// checks what may be stored, including accessors and host objects.
// A value that JSON can hold as it is, which most are, is stored as [value],
// because JSON.parse makes it much faster than a script can.
((n, load, P) => {
 const {DOMException, Uint8Array, ArrayBuffer, Map, Set, JSON} = P
 const {clone} = load("messaging"), blob = load("blob")
 const bytes = n.toBase64, decode = n.fromBase64
 const encode = input => {
  const value = clone(input)[0], seen = new Map, nodes = [], todo = [], depths = []
  let plain = !("toJSON" in Object.prototype || "toJSON" in Array.prototype), depth = 0
  const ref = v => {
   if (typeof v === "undefined") { plain = false; return ["u"] }
   if (typeof v === "bigint") { plain = false; return ["i", String(v)] }
   if (typeof v === "number" && (!Number.isFinite(v) || Object.is(v, -0))) { plain = false; return ["n", Object.is(v,-0) ? "-0" : String(v)] }
   if (v === null || typeof v !== "object") return ["v", v]
   if (!seen.has(v)) {
    if (nodes.length >= 65536) throw new DOMException("too many objects", "QuotaExceededError")
    seen.set(v, nodes.length)
    nodes.push(null)
    todo.push(v)
    depths.push(depth + 1)
   } else plain = false
   return ["r", seen.get(v)]
  }
  const root = ref(value)
  for (const v of todo) {
   let item
   depth = depths[seen.get(v)]
   if (depth > 100) plain = false // JSON calls itself for each level
   if (v instanceof Date) item = ["date", String(v.getTime())]
   else if (v instanceof RegExp) item = ["regexp", v.source, v.flags]
   else if (v instanceof Map) item = ["map", Array.from(v, ([k,x]) => [ref(k),ref(x)])]
   else if (v instanceof Set) item = ["set", Array.from(v, ref)]
   else if (v instanceof ArrayBuffer) item = ["buffer", bytes(new Uint8Array(v))]
   else if (ArrayBuffer.isView(v)) item = ["view", v.constructor.name, ref(v.buffer), v.byteOffset, v.length ?? v.byteLength]
   else if (blob.is(v)) item = ["blob", bytes(blob.bytes(v)), v.type, blob.isFile(v) ? v.name : null, v.lastModified]
   else if (v instanceof Error) item = ["error", v.name, v.message, ref(v.cause)]
   else if (v instanceof DOMException) item = ["exception", v.message, v.name]
   else if (v instanceof Number || v instanceof String || v instanceof Boolean || Object.prototype.toString.call(v)==="[object BigInt]") item = ["box", ref(v.valueOf())]
   else {
    const array = Array.isArray(v), keys = Object.keys(v)
    item = [array ? "array" : "object", keys.map(k => [k,ref(v[k])]), v.length]
    // Indexes come first and in order, so the last key tells of holes and names.
    if (array && (keys.length !== v.length || keys.length && keys[keys.length-1] !== String(v.length-1))) plain = false
   }
   if (item[0] !== "array" && item[0] !== "object") plain = false
   nodes[seen.get(v)] = item
  }
  return bytes(n.utf8(JSON.stringify(plain ? [value] : [root,nodes])))
 }
 const read = text => {
  const stored = JSON.parse(n.string(decode(text)))
  if (stored.length === 1) return stored[0]
  const [root,nodes] = stored
  const objects = []
  const deref = ([type,x]) => type==="r" ? objects[x] : type==="i" ? BigInt(x) : type==="n" ? Number(x) : x
  const views = {DataView,Uint8Array,Uint8ClampedArray,Int8Array,Int16Array,Uint16Array,Int32Array,Uint32Array,Float32Array,Float64Array,BigInt64Array,BigUint64Array}
  for (const [kind,a,b,c,d] of nodes) {
   let v
   switch(kind) {
    case "date": v = new Date(Number(a)); break
    case "regexp": v = new RegExp(a,b); break
    case "map": v = new Map; break
    case "set": v = new Set; break
    case "buffer": v = decode(a).buffer; break
    case "view": break
    case "blob": v = c===null ? blob.make(decode(a),b) : blob.file(decode(a),b,c,d); break
    case "error": v = new Error(b); v.name = a; break
    case "exception": v = new DOMException(a,b); break
    case "box": v = Object(deref(a)); break
    case "array": v = new Array(b); break
    case "object": v = {}; break
    default: throw new DOMException("invalid stored value","DataCloneError")
   }
   objects.push(v)
  }
  nodes.forEach(([kind,a,b,c,d],i) => {
   if (kind==="view") objects[i]=new views[a](deref(b),c,d)
  })
  nodes.forEach(([kind,a,b,c],i) => {
   const v=objects[i]
   if (kind==="map") for (const [k,x] of a) v.set(deref(k),deref(x))
   if (kind==="set") for (const x of a) v.add(deref(x))
   if (kind==="error" && c[0]!=="u") v.cause=deref(c)
   if (kind==="array" || kind==="object") for (const [k,x] of a)
    Object.defineProperty(v,k,{value:deref(x),writable:true,enumerable:true,configurable:true})
  })
  return deref(root)
 }
 return {encode,read}
})
