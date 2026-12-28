async (key, op, a, script) => {
  const element = 'element-6066-11e4-a52e-4f735466cecf'
  const state = window[key] ??= {nodes: new Map(), ids: new WeakMap()}
  const fail = error => ({error})
  const ref = node => {
    if (!state.ids.has(node)) {
      const id = key + '-' + state.nodes.size
      state.ids.set(node, id)
      state.nodes.set(id, node)
    }
    return {[element]: state.ids.get(node)}
  }
  const get = id => {
    const node = state.nodes.get(id)
    if (!node && !String(id).startsWith(key + '-')) throw fail('no such element')
    if (!node || !node.isConnected || node.ownerDocument !== document) throw fail('stale element reference')
    return node
  }
  const unpack = value => {
    if (value && typeof value === 'object') {
      if (element in value) return get(value[element])
      for (const k of Object.keys(value)) value[k] = unpack(value[k])
    }
    return value
  }
  const result = value => JSON.stringify({value: value ?? null}, (_, v) =>
    v instanceof Element ? ref(v) : v === undefined ? null : v)
  if (op.startsWith('execute/')) {
    let args
    try { args = unpack(a.args) } catch (e) { return e }
    if (op === 'execute/async') {
      return new Promise((resolve, reject) => {
        args.push(resolve)
        const ret = script.apply(window, args)
        if (ret && typeof ret.then === 'function') ret.then(resolve, reject)
      }).then(result)
    }
    return result(await script.apply(window, args))
  }
  let node
  try { node = a.id ? get(a.id) : document } catch (e) { return e }
  if (op === 'element' || op === 'elements') {
    let nodes
    try {
      switch (a.using) {
      case 'css selector': nodes = node.querySelectorAll(a.value); break
      case 'tag name': nodes = node.getElementsByTagName(a.value); break
      case 'xpath': {
        const list = document.evaluate(a.value, node, null, 7, null)
        nodes = Array.from({length: list.snapshotLength}, (_, i) => list.snapshotItem(i))
        if (nodes.some(n => !(n instanceof Element))) return fail('invalid selector')
        break
      }
      default:
        nodes = Array.from(node.querySelectorAll('a')).filter(n => a.using === 'link text'
          ? n.innerText.trim() === a.value : n.innerText.includes(a.value))
      }
    } catch { return fail('invalid selector') }
    return result(op === 'element' ? nodes[0] : Array.from(nodes))
  }
  const name = a.name
  const disabled = node.matches(':disabled')
  switch (op) {
  case 'frame':
    if (!node.contentWindow) return fail('no such frame')
    for (let i = 0; i < window.length; i++) if (window[i] === node.contentWindow) return result(i)
    return fail('no such frame')
  case 'name': return result(node.localName)
  case 'text': return result(node.innerText ?? node.textContent)
  case 'attribute':
    if (' checked disabled selected readonly required multiple hidden autofocus async defer controls loop muted open reversed ismap novalidate formnovalidate autoplay '.includes(' '+name.toLowerCase()+' '))
      return result(node.hasAttribute(name) ? 'true' : null)
    return result(node.getAttribute(name))
  case 'property': return result(node[name])
  case 'css': return result(getComputedStyle(node).getPropertyValue(name))
  case 'rect': {
    const r = node.getBoundingClientRect()
    return result({x:r.x+window.scrollX,y:r.y+window.scrollY,width:r.width,height:r.height})
  }
  case 'enabled': return result(!disabled)
  case 'selected': return result(node.localName === 'option' ? node.selected : !!node.checked)
  }
  if (disabled || node.hidden || getComputedStyle(node).display === 'none') return fail('element not interactable')
  if (op === 'click') {
    node.click()
    return result(null)
  }
  const editable = node.isContentEditable
  if (!editable && (!['input','textarea'].includes(node.localName) || node.readOnly ||
    ['checkbox','radio','button','submit','reset','hidden','file'].includes(node.type)))
    return fail(op === 'clear' ? 'invalid element state' : 'element not interactable')
  node.focus()
  const field = editable ? 'textContent' : 'value'
  if (op === 'clear') {
    node[field] = ''
    node.dispatchEvent(new Event('input',{bubbles:true}))
    node.dispatchEvent(new Event('change',{bubbles:true}))
    node.blur()
    return result(null)
  }
  for (const char of a.text) {
    const key = ({'\ue003':'Backspace','\ue007':'Enter','\ue006':'Enter','\ue004':'Tab','\ue00d':' '})[char] ?? char
    if (node.dispatchEvent(new KeyboardEvent('keydown',{key,bubbles:true,cancelable:true}))) {
      if (key === 'Enter' && node.localName === 'input') node.form?.requestSubmit()
      else if (key !== 'Tab') {
        node[field] = key === 'Backspace' ? node[field].slice(0,-1) : node[field] + (key === 'Enter' ? '\n' : key)
        node.dispatchEvent(new Event('input',{bubbles:true}))
      }
    }
    node.dispatchEvent(new KeyboardEvent('keyup',{key,bubbles:true}))
  }
  return result(null)
}
