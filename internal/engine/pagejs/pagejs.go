// Package pagejs holds scripts evaluated by the browser engines.
package pagejs

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"time"

	"github.com/AriT93/bobo/internal/engine"
)

// FileSelection brackets the protocol call. Only the expected sizes and
// a temporary listener are visible in the page.
type FileSelection struct {
	Node   string
	Finish string
}

func WatchFiles(origin, doc, selector string, files []*engine.Upload) FileSelection {
	sizes := make([]int64, len(files))
	for i, u := range files {
		sizes[i] = u.Size()
	}
	key := rand.Text()
	args, _ := json.Marshal([]any{origin, doc, selector, sizes, key})
	node := `(([origin,doc,sel,sizes,key])=>{
 if(location.origin!==origin || window.__boboDoc!==doc) return null;
 const el=document.querySelector(sel);
 if(!el || el.tagName!=="INPUT" || el.type!=="file" || el.matches(":disabled") ||
 el.hasAttribute("webkitdirectory") || (sizes.length>1 && !el.multiple))return null;
 const matches=()=>el.files?.length===sizes.length && sizes.every((size,i)=>el.files[i].size===size);
 let observed;
 const record=e=>{
 if(e.target!==el)return;
 window.removeEventListener("input",record,true);
 observed=matches();
 };
 window[key]=accepted=>{
 window.removeEventListener("input",record,true);
 delete window[key];
 if(accepted===null)return false;
 if(accepted && (observed ?? matches()))return true;
 if(el.type==="file")el.value="";
 return false;
 };
 window.addEventListener("input",record,true);
 return el;
 })(` + string(args) + ")"
	// A successful protocol call can navigate away before we get here.
	finish, _ := json.Marshal([]string{origin, doc, key})
	return FileSelection{Node: node, Finish: `(([origin,doc,key])=>accepted=>{
 if(location.origin!==origin || window.__boboDoc!==doc)return accepted;
 return window[key]?.(accepted)===true;
 })(` + string(finish) + ")"}
}

const Activate = `((a) => {
 const [origin, doc, sel, value] = a;
 if (!doc || location.origin !== origin || window.__boboDoc !== doc) return "stale";
 const el = document.querySelector(sel);
 if (!el || el.matches(":disabled")) return "stale";
 if (value !== null) {
   if (el.tagName !== "SELECT") return "stale";
   const opt = Array.from(el.options).find(o => o.value === value && !o.disabled && !(o.parentElement.tagName === "OPTGROUP" && o.parentElement.disabled));
   if (!opt) return "stale";
   if (el.multiple) opt.selected = !opt.selected; else el.value = value;
   el.dispatchEvent(new Event("input", {bubbles:true}));
   el.dispatchEvent(new Event("change", {bubbles:true}));
 } else { el.click(); }
 return "ok";
})(`

const Submit = `((args) => {
 const [origin, doc, sel] = args;
 if (location.origin !== origin || window.__boboDoc !== doc) return "stale";
 const el = document.querySelector(sel);
 if (!el || el.matches(":disabled")) return "stale";
 if (el.form) {
   // form.elements also includes submitters associated by a form attribute.
   const btn = Array.from(el.form.elements).find(e =>
     (e.tagName === "BUTTON" || e.tagName === "INPUT") && e.type === "submit" && !e.matches(":disabled"));
   if (btn) btn.click();
   else HTMLFormElement.prototype.requestSubmit.call(el.form);
 } else {
   el.focus();
   for (const type of ["keydown", "keypress", "keyup"]) {
     el.dispatchEvent(new KeyboardEvent(type, {key:"Enter", code:"Enter", keyCode:13, which:13, bubbles:true, cancelable:true}));
   }
 }
 return "ok";
})(`

// Fill runs inside the page. Origin and document checks, focus, and
// insertion all happen in one JavaScript task, so no navigation can land
// between them: whichever document executes this verifies itself, and a
// replacement document fails the token check. The text arrives as a JSON
// string literal and is never part of a returned value.
const Fill = `((origin, doc, sel, text) => {
  if (location.origin !== origin) return "origin";
  if (window.__boboDoc !== doc) return "document";
  const el = document.querySelector(sel);
  if (!el || (el.tagName !== "INPUT" && el.tagName !== "TEXTAREA")) return "node";
  if (el.matches(":disabled") || el.readOnly) return "node";
  el.focus();
  if (document.activeElement !== el) return "focus";
  el.select();
  // execCommand fires real beforeinput/input events, so framework
  // listeners (React, Vue, ...) see the edit; it replaces the selection.
  const ok = typeof document.execCommand === "function" && (text === "" ? document.execCommand("delete") : document.execCommand("insertText", false, text));
  if (!ok) {
    const proto = el.tagName === "TEXTAREA" ? HTMLTextAreaElement.prototype : HTMLInputElement.prototype;
    Object.getOwnPropertyDescriptor(proto, "value").set.call(el, text);
    el.dispatchEvent(new Event("input", {bubbles: true}));
    el.dispatchEvent(new Event("change", {bubbles: true}));
  }
  return "ok";
})`

// ListFields tags every fillable control with a data-bobo-id attribute
// (re-using an existing tag) and returns a description of each one. It
// never reads password values.
const ListFields = `(() => {
  if (!window.__boboDoc) {
    const a = new Uint8Array(16);
    crypto.getRandomValues(a);
    Object.defineProperty(window, "__boboDoc", {value: Array.from(a, x => x.toString(16).padStart(2, "0")).join("")});
  }
  const doc = window.__boboDoc, origin = location.origin;
  const skip = new Set(["hidden","range","color"]);
  const forms = Array.from(document.forms);
  let next = (window.__boboNext || 0);
  const out = [];
  for (const el of document.querySelectorAll("input, textarea, select, button")) {
    const type = (["TEXTAREA", "SELECT"].includes(el.tagName) ? el.tagName : (el.getAttribute("type") || (el.tagName === "BUTTON" ? "submit" : "text"))).toLowerCase();
    if (skip.has(type)) continue;
    if (!el.hasAttribute("data-bobo-id")) el.setAttribute("data-bobo-id", String(++next));
    const r = el.getBoundingClientRect();
    const cs = getComputedStyle(el);
    const visible = r.width > 0 && r.height > 0 && cs.visibility !== "hidden" && cs.display !== "none";
    let label = "";
    if (el.labels && el.labels.length) {
      // A wrapping label also holds the control's own text: options or
      // a textarea's value. Leave those out.
      const copy = el.labels[0].cloneNode(true);
      copy.querySelectorAll("select, textarea, datalist, script, style").forEach(c => c.remove());
      label = copy.textContent;
    }
    if (!label) label = el.getAttribute("aria-label") || el.getAttribute("placeholder") || "";
    if (!label && el.getAttribute("aria-labelledby")) label = el.getAttribute("aria-labelledby").split(/\s+/).map(id => { const t = document.getElementById(id); return t ? (t.getAttribute("aria-label") || t.textContent) : ""; }).join(" ");
    if (!label.trim() && ["submit","button","reset","image"].includes(type)) {
      const icon = el.querySelector("[aria-label], img[alt], [title], svg title");
      label = (el.tagName === "BUTTON" ? el.textContent.trim() : "") || el.value || el.getAttribute("alt") || el.getAttribute("title") || (icon ? (icon.getAttribute("aria-label") || icon.getAttribute("alt") || icon.getAttribute("title") || icon.textContent) : "") || "";
    }
    const autocomplete = (el.getAttribute("autocomplete") || "").toLowerCase();
    const credential = el.maxLength === 1 || type === "password" || /(?:^|\s)(?:username|current-password|new-password|one-time-code)(?:$|\s)/.test(autocomplete) || /pass(?:word|wd)?|otp|totp|token|secret|user(?:name)?|login|auth.?code/i.test(el.name + " " + el.id);
    out.push({
      form: el.form ? forms.indexOf(el.form) : -1,
      selector: '[data-bobo-id="' + el.getAttribute("data-bobo-id") + '"]',
      type: type,
      name: el.getAttribute("name") || "",
      id: el.id || "",
      label: label.replace(/\s+/g, " ").trim().slice(0, 80),
      autocomplete: (el.getAttribute("autocomplete") || "").toLowerCase(),
      maxLength: el.maxLength > 0 ? el.maxLength : 0,
      visible: visible,
      disabled: el.matches(":disabled"),
      checked: el.checked === true,
      multiple: type === "file" && el.hasAttribute("multiple"),
      accept: type === "file" ? el.getAttribute("accept") || "" : "",
      webkitdirectory: type === "file" && el.hasAttribute("webkitdirectory"),
      value: credential || type === "file" ? "" : el.value,
      options: !credential && el.tagName === "SELECT" ? Array.from(el.options, o => ({label:o.label, value:o.value, disabled:o.disabled || (o.parentElement.tagName === "OPTGROUP" && o.parentElement.disabled), selected:o.selected})) : [],
      origin: origin,
      doc: doc,
    });
  }
  window.__boboNext = next;
  return JSON.stringify(out);
})()`

// FieldsWithToken is ListFields for a document that the caller names.
func FieldsWithToken(token string) string {
	return `(() => { if (!window.__boboDoc) Object.defineProperty(window,"__boboDoc",{value:` + jsString(token) + `});return ` + ListFields + `})()`
}

// textHashJS hashes the visible text so a change can be seen without
// copying the text out of the page.
const textHashJS = `(() => {
 const t = document.body ? document.body.innerText : "";
 let h = 0;
 for (let i = 0; i < t.length; i++) h = (Math.imul(h, 31) + t.charCodeAt(i)) | 0;
 return t.length + ":" + h;
})()`

// RouteAndText gives the URL, the document's time origin and the text
// hash, one per line. The time origin is new for every document, so a
// reload shows up even before its navigation event is seen.
const RouteAndText = `location.href + "\n" + performance.timeOrigin + "\n" + ` + textHashJS

const SettleState = `(() => {
 const roots = [...document.querySelectorAll('#root,#app,#__next,[data-reactroot]')];
 return {
   ready: document.readyState === 'complete' && !!window.__boboLoadTime,
   load: window.__boboLoadTime || 0,
   mutation: window.__boboTextMutationAt || 0,
   now: performance.now(),
   pendingRoot: !!window.__boboPendingHydrationRoot || (document.scripts.length > 0 && roots.some(r => !r.innerText.trim())),
   requests: window.__boboPendingRequests || 0,
   requestDone: window.__boboRequestDoneAt || 0
 };
})()`

const copyFields = ` const root = document.documentElement;
 const clone = root ? root.cloneNode(true) : null;
 if (clone) {
   clone.querySelectorAll('input[type="password" i]').forEach(el => el.removeAttribute("value"));
   // Copy typed and chosen values into the snapshot so page view shows
   // them. fields already blanks credential values.
   for (const f of fields) {
     const live = document.querySelector(f.selector), copy = clone.querySelector(f.selector);
     if (!live || !copy) continue;
     if (f.type === "file") copy.removeAttribute("value");
     else if (f.type === "checkbox" || f.type === "radio") copy.toggleAttribute("checked", f.checked);
     else if (f.type === "select") copy.querySelectorAll("option").forEach((o, i) => { if (live.options[i] && live.options[i].selected !== live.options[i].defaultSelected) o.toggleAttribute("selected", live.options[i].selected); });
     else if (f.type === "textarea") { if (copy.textContent !== f.value) copy.textContent = f.value; }
     else if (!["password","submit","button","reset","image"].includes(f.type) && (copy.getAttribute("value") || "") !== f.value) copy.setAttribute("value", f.value);
   }
 `

const copyLabels = `
   // Keep rendered anchor labels for pagination. innerText alone falls
   // back to textContent on elements with display:none.
   const anchors = root.querySelectorAll("a[href]");
   clone.querySelectorAll("a[href]").forEach((copy, i) => {
     const anchor = anchors[i];
     if (typeof anchor.innerText !== "string") {
       copy.removeAttribute("data-bobo-link-label");
       return;
     }
     const rendered = anchor.getClientRects().length > 0 || getComputedStyle(anchor).display === "contents";
     const label = rendered ? anchor.innerText : "";
     if (label === anchor.textContent) copy.removeAttribute("data-bobo-link-label");
     else copy.setAttribute("data-bobo-link-label", label);
   });
`

const Capture = `(() => {
 const fields = JSON.parse(` + ListFields + `);` + copyFields + copyLabels + ` }
 const nav = performance.getEntriesByType("navigation")[0];
 return JSON.stringify({Fields:fields, HTML:clone ? clone.outerHTML : "", URL:location.href, Title:document.title, HTTPStatus:(nav && nav.responseStatus) || 0});
 })()`

const Instrumentation = `(() => {
  window.__boboLoadTime = 0;
  window.__boboTextMutationAt = performance.now();
  window.__boboIntersectionObserverCreated = false;
  const observer = new MutationObserver(records => {
    if (records.some(r => r.type === "characterData" ||
      [...r.addedNodes, ...r.removedNodes].some(n => n.nodeType === 3 || (n.textContent || "").trim()))) {
      window.__boboTextMutationAt = performance.now();
    }
  });
  observer.observe(document, {subtree:true, childList:true, characterData:true});
  window.addEventListener("load", () => {
    window.__boboLoadTime = performance.now();
    const roots = [...document.querySelectorAll('#root,#app,#__next,[data-reactroot]')];
    window.__boboPendingHydrationRoot = document.scripts.length > 0 && roots.some(r => !r.innerText.trim());
  }, {once:true});
  // Count fetch and XHR requests in flight, so a page that renders after
  // its data arrives is not taken as settled while it shows "Loading".
  window.__boboPendingRequests = 0;
  window.__boboRequestDoneAt = 0;
  const started = () => { window.__boboPendingRequests++; };
  const finished = () => {
    window.__boboPendingRequests = Math.max(0, window.__boboPendingRequests - 1);
    window.__boboRequestDoneAt = performance.now();
  };
  if (window.fetch) {
    const nativeFetch = window.fetch;
    window.fetch = function(...args) {
      // keepalive requests are beacons (analytics, logging): they never
      // change the page, so do not wait for them.
      const init = args[1] || {};
      const req = args[0] instanceof Request ? args[0] : null;
      if (init.keepalive || (req && req.keepalive)) {
        return nativeFetch.apply(this, args);
      }
      started();
      let p;
      try { p = nativeFetch.apply(this, args); } catch (e) { finished(); throw e; }
      // Count until the body is read too: most apps render after .json().
      return p.then(r => {
        const clone = r.clone();
        clone.arrayBuffer().then(finished, finished);
        return r;
      }, e => { finished(); throw e; });
    };
  }
  if (window.XMLHttpRequest) {
    const send = XMLHttpRequest.prototype.send;
    XMLHttpRequest.prototype.send = function(...args) {
      started();
      this.addEventListener("loadend", finished, {once:true});
      try { return send.apply(this, args); } catch (e) { finished(); throw e; }
    };
  }
  if (window.IntersectionObserver) {
    const NativeObserver = window.IntersectionObserver;
    window.IntersectionObserver = new Proxy(NativeObserver, {
      construct(target, args, newTarget) {
        window.__boboIntersectionObserverCreated = true;
        return Reflect.construct(target, args, newTarget);
      }
    });
  }
})()`

func jsString(s string) string {
	j, _ := json.Marshal(s)
	return string(j)
}

func ValidSelector(sel string) string {
	return `(() => { try { document.querySelector(` + jsString(sel) + `); return true } catch (e) { return false } })()`
}

func Selector(sel string) string {
	return `document.querySelector(` + jsString(sel) + `) !== null`
}

type State struct {
	Ready       bool    `json:"ready"`
	Load        float64 `json:"load"`
	Mutation    float64 `json:"mutation"`
	Now         float64 `json:"now"`
	PendingRoot bool    `json:"pendingRoot"`
	Requests    int     `json:"requests"`
	RequestDone float64 `json:"requestDone"`
}

func (state State) Stable(settle time.Duration, loading bool) bool {
	const quiet = 400 * time.Millisecond
	grace := min(1500*time.Millisecond, settle)
	const navigationWindow = 200 * time.Millisecond
	if state.Ready {
		quietFor := state.Now - state.Mutation
		loadGraceElapsed := state.Now-state.Load >= float64(grace/time.Millisecond)
		quietElapsed := quietFor >= float64(quiet/time.Millisecond)

		navigationWindowElapsed := state.Now-state.Load >= float64(navigationWindow/time.Millisecond)
		// A fetch or XHR in flight, or one that just finished, may still
		// render: wait for it and for the render that follows.
		if state.Requests > 0 || (state.RequestDone > 0 && state.Now-state.RequestDone < float64(quiet/time.Millisecond)) {
			loading = true
		}
		if !loading && !state.PendingRoot && state.Mutation <= state.Load && navigationWindowElapsed {
			return true
		}
		if !loading && state.PendingRoot && loadGraceElapsed && quietElapsed {
			return true
		}
		if !loading && !state.PendingRoot && quietElapsed && navigationWindowElapsed {
			return true
		}
	}
	return false
}

const scrollState = `JSON.stringify({length:document.body ? document.body.innerText.length : 0,y:scrollY,height:document.documentElement.scrollHeight,view:innerHeight})`
const lazyEvidence = `(() => {
 const lazy = [...document.querySelectorAll('img[loading="lazy"],iframe[loading="lazy"]')]
   .some(el => el.getBoundingClientRect().top > innerHeight);
 return String(lazy || !!window.__boboIntersectionObserverCreated);
})()`

// Scroll events fire on the next rendering frame, so a fixed short sleep can
// read the height before the page's scroll handlers run (seen on a loaded CI
// machine). This resolves after our scroll listener, which runs after the
// page's, plus one task for their microtasks. It gives up after 250ms if no
// scroll event comes.
const firstScroll = `new Promise(resolve => {
 const done = () => setTimeout(() => resolve("true"), 0);
 addEventListener('scroll', done, {once: true});
 setTimeout(() => resolve("false"), 250);
 window.scrollBy(0, Math.max(300, Math.floor(innerHeight * 0.8)));
})`

// A scroll step ends when the page has rendered twice and a task has run, so
// that observers have been told and could change the page. A page that does not
// render has 250ms.
const scroll = `new Promise(resolve => {
 const done = () => resolve("true");
 setTimeout(done, 250);
 window.scrollBy(0, Math.max(300, Math.floor(innerHeight * 0.8)));
 requestAnimationFrame(() => requestAnimationFrame(() => setTimeout(done, 0)));
})`
const resetScroll = `(() => { scrollTo(0,0); return "" })()`

// ScrollLazyContent gives short pages a small, bounded chance to load content
// guarded by intersection observers or infinite-scroll handlers. eval returns
// the string that a script or its promise gives. evidence tells that the page
// waits for scrolling, if the caller knows.
func ScrollLazyContent(ctx context.Context, evidence bool, eval func(ctx context.Context, src string) (string, error)) {
	const maxSteps = 8
	whole := ctx
	ctx, cancel := context.WithTimeout(ctx, 1800*time.Millisecond)
	defer cancel()
	type position struct{ Length, Y, Height, View float64 }
	readState := func() (p position, err error) {
		text, err := eval(ctx, scrollState)
		if err == nil {
			err = json.Unmarshal([]byte(text), &p)
		}
		return p, err
	}
	state, err := readState()
	if err != nil || state.Length >= 1200 || state.Y+state.View >= state.Height {
		return
	}
	if !evidence {
		text, err := eval(ctx, lazyEvidence)
		if err != nil {
			return
		}
		evidence = text == "true"
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(whole), time.Second)
		defer cancel()
		_, _ = eval(ctx, resetScroll)
	}()
	if !evidence {
		startHeight := state.Height
		if _, err = eval(ctx, firstScroll); err != nil {
			return
		}
		if state, err = readState(); err != nil || state.Height <= startHeight {
			return
		}
	}
	for i := 0; i < maxSteps; i++ {
		if state.Y+state.View >= state.Height || ctx.Err() != nil {
			return
		}
		if _, err := eval(ctx, scroll); err != nil {
			return
		}
		if state, err = readState(); err != nil {
			return
		}
	}
}

// CaptureControls copies live values and link labels, but only when a page has
// controls.
func CaptureControls(token string) string {
	return `(() => {
 const fields = JSON.parse(` + FieldsWithToken(token) + `);
 if (!fields.length) return "";
 ` + copyFields + copyLabels + `
 clone.querySelectorAll("script").forEach(el=>{
   if ((el.getAttribute("type") || "").trim().toLowerCase() !== "application/ld+json") el.remove();
 });
 }
 return JSON.stringify({Fields:fields,HTML:clone.outerHTML});
 })()`
}
