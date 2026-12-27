((n, load, P) => {
 const {DOMException, Uint8Array, ArrayBuffer, WeakMap, Set, of} = P
 const ranges = new WeakMap
 const bad = () => { throw new DOMException("invalid key", "DataError") }
 const key = (x, seen = new Set, depth = 0, budget = {left:65536}) => {
  if (depth > 12 || (budget.left -= 16) < 0) bad()
  let Kind, Text
  if (typeof x === "number" && !Number.isNaN(x)) Kind=1, Text=String(x)
  else if (x instanceof Date && !Number.isNaN(x.getTime())) Kind=2, Text=String(x.getTime())
  else if (typeof x === "string") {
   Kind=3; Text=""
   if (x.length*4 > budget.left) bad()
   for(let i=0;i<x.length;i++) Text+=x.charCodeAt(i).toString(16).padStart(4,"0")
  } else if (x instanceof ArrayBuffer || ArrayBuffer.isView(x)) {
   Kind=4; Text=""
   let view
   try {view=ArrayBuffer.isView(x)?new Uint8Array(x.buffer,x.byteOffset,x.byteLength):new Uint8Array(x)} catch {bad()}
   if (view.length*2 > budget.left) bad()
   for (const b of view) Text+=b.toString(16).padStart(2,"0")
  } else if (Array.isArray(x)) {
   if (seen.has(x) || x.length>1024) bad()
   seen.add(x)
   const Items=[]
   for(let i=0;i<x.length;i++){
    if(!Object.hasOwn(x,i)) bad()
    Items.push(key(x[i],seen,depth+1,budget))
   }
   seen.delete(x)
   return {Kind:5,Items}
  } else bad()
  if ((budget.left-=Text.length)<0) bad()
  return {Kind,Text}
 }
 const decode = k => {
  if (!k) return undefined
  const {Kind, Text=""} = k
  if (Kind===1) return Number(Text)
  if (Kind===2) return new Date(Number(Text))
  if (Kind===5) return (k.Items??[]).map(decode)
  if (Kind===4) return Uint8Array.from(Text.match(/../g)??[],s=>parseInt(s,16)).buffer
  let s=""
  for(let i=0;i<Text.length;i+=4) s+=String.fromCharCode(parseInt(Text.slice(i,i+4),16))
  return s
 }
 const cmp = (a,b) => {
  if (a.Kind!==b.Kind) return Math.sign(a.Kind-b.Kind)
  if (a.Kind===5) {
   const x=a.Items??[], y=b.Items??[]
   for(let i=0;i<Math.min(x.length,y.length);i++){const c=cmp(x[i],y[i]);if(c)return c}
   return Math.sign(x.length-y.length)
  }
  const x=a.Kind<3?Number(a.Text):a.Text??"", y=b.Kind<3?Number(b.Text):b.Text??""
  return x<y?-1:x>y?1:0
 }
 const range = (Lower, Upper, LowerOpen, UpperOpen) => {
  if (Lower&&Upper&&(cmp(Lower,Upper)>0||cmp(Lower,Upper)===0&&(LowerOpen||UpperOpen))) bad()
  const o=Object.create(IDBKeyRange.prototype)
  ranges.set(o,{Lower,Upper,LowerOpen:!!LowerOpen,UpperOpen:!!UpperOpen})
  return o
 }
 class IDBKeyRange {
  constructor(){throw new TypeError("Illegal constructor")}
  static only(x){if(!arguments.length)throw new TypeError();const k=key(x);return range(k,k,false,false)}
  static lowerBound(x,open=false){if(!arguments.length)throw new TypeError();return range(key(x),null,open,true)}
  static upperBound(x,open=false){if(!arguments.length)throw new TypeError();return range(null,key(x),true,open)}
  static bound(a,b,low=false,high=false){if(arguments.length<2)throw new TypeError();return range(key(a),key(b),low,high)}
  get lower(){return decode(of(ranges,this).Lower)}
  get upper(){return decode(of(ranges,this).Upper)}
  get lowerOpen(){return of(ranges,this).LowerOpen}
  get upperOpen(){return of(ranges,this).UpperOpen}
  includes(x){
   if(!arguments.length)throw new TypeError()
   const {Lower,Upper,LowerOpen,UpperOpen}=of(ranges,this),k=key(x)
   return (!Lower||cmp(k,Lower)>=(LowerOpen?1:0))&&(!Upper||cmp(k,Upper)<=(UpperOpen?-1:0))
  }
 }
 const query = (x,required=false) => {
  if(x==null&&!required)return {}
  return ranges.get(x)??ranges.get(IDBKeyRange.only(x))
 }
 return {IDBKeyRange:P.finish(IDBKeyRange),key,decode,cmp,query}
})
