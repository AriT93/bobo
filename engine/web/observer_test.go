package web

import "testing"

func TestObservers(t *testing.T) {
	p := check(t, laidOut, `<style>body{margin:0} #s{height:100px; overflow:scroll} #in{height:50px; margin-top:300px} #r{width:40px; padding:5px}</style>
<div id=s><div id=in></div></div><div id=r><i id=c style="display:block; height:10px"></i></div><p style="height:2000px"></p><b id=end>x</b>
<script>
let log = [], $ = id => document.getElementById(id);
let io = new IntersectionObserver((l, o) => { for (let e of l) log.push(["io", e.target.id, e.isIntersecting, e.intersectionRatio].join(" ")) }, {threshold: [0, 0.5]});
let inner = new IntersectionObserver(l => { for (let e of l) log.push(["root", e.isIntersecting, e.rootBounds.height].join(" ")) }, {root: $("s"), rootMargin: "10% 0px"});
let ro = new ResizeObserver(l => { for (let e of l) log.push(["ro", e.target.id, e.contentRect.width, e.contentRect.x, e.borderBoxSize[0].blockSize].join(" ")) });
for (let n of ["scroll", "scrollend"]) for (let x of [document, $("s")]) x.addEventListener(n, e => { if (e.target == x) log.push(n + " " + (x.id || "document")) });
function take() { let s = log.join("; "); log = []; return s }
</script>`,
		`[inner.rootMargin, inner.root.id, inner.thresholds, io.root, io.thresholds].join("|")`, "10% 0px 10% 0px|s|0||0,0.5",
		`["1em", "1px 1px 1px 1px 1px"].map(m => { try { new IntersectionObserver(() => {}, {rootMargin: m}) } catch (e) { return e.name } }).join()`, "SyntaxError,SyntaxError",
		`try { new IntersectionObserver(() => {}, {threshold: 2}) } catch (e) { e.name }`, "RangeError")
	step := func(src, want string) {
		t.Helper()
		p.eval(src)
		p.settle()
		if got := p.eval(`take()`); got != want {
			t.Errorf("%s\n gave %q\n want %q", src, got, want)
		}
	}
	step(`io.observe($("in")); io.observe($("end")); inner.observe($("in")); ro.observe($("r"))`,
		"ro r 40 5 20; io in false 0; io end false 0; root false 120")
	step(`$("s").scrollTop = 0`, "")
	step(`$("s").scrollTop = 250; $("s").scrollTop = 240`, "scroll s; scrollend s; io in true 0.8; root true 120")
	step(`$("end").scrollIntoView()`, "scroll document; scrollend document; io in false 0; io end true 1")
	step(`scrollTo(0, 0); io.disconnect(); inner.disconnect()`, "scroll document; scrollend document")
	step(`$("c").style.height = "30px"`, "ro r 40 5 40")
	step(`$("r").style.display = "none"`, "ro r 0 0 0")
	step(`ro.unobserve($("r")); $("r").style.display = ""`, "")
	// What a callback changes is told at once below, and else in the next frame
	// with an error.
	step(`onerror = m => { log.push(m); return true };
		let once = new ResizeObserver(l => { log.push(l.map(e => e.target.id).join()); if (l[0].target.id == "r" && $("c").style.height != "40px") { $("c").style.height = "40px"; } });
		once.observe($("r")); once.observe($("c"))`,
		"r,c; c; ResizeObserver loop completed with undelivered notifications.; r")
}

func TestObserverForever(t *testing.T) {
	p := open(t, nil, `<div id=a style="height:1px"></div><script>
let n = 0, a = document.getElementById("a");
onerror = () => true;
new ResizeObserver(() => { n++; a.style.height = n + 1 + "px" }).observe(a);
</script>`, laidOut)
	for p.eval(`n > 5`) != "true" {
	}
}
