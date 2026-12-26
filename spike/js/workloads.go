package jsrt

import "os"

func workloads() map[string]string {
	scripts := map[string]string{
		"sum":    "(()=>{let n=0;for(let i=0;i<100000;i++)n+=i;return n})()",
		"sort":   "Array.from({length:10000},(_,i)=>i%71).sort((a,b)=>a-b)[0]",
		"regexp": "(()=>{let n=0;for(let i=0;i<10000;i++)n+=/abc[0-9]+/.test('abc42');return n})()",
		"dom":    "(()=>{let el=document.createElement();el.name='x';document.appendChild(el);let c=document.children;for(let i=0;i<10000;i++)c[0].name;return c.x.name})()",
	}
	for _, file := range []string{"jquery.js", "lodash.js"} {
		if data, err := os.ReadFile(file); err == nil {
			scripts[file] = "(function(module,window){" + string(data) + "\n}).call({}, {exports:{}}, {})"
		}
	}
	return scripts
}
