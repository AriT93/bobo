package wpt

import "github.com/AriT93/bobo/engine/web"

type testdriverOperation struct {
	Kind   string            `json:"kind"`
	Key    string            `json:"key"`
	Code   string            `json:"code"`
	Down   bool              `json:"down"`
	Action web.PointerAction `json:"action"`
	X      float64           `json:"x"`
	Y      float64           `json:"y"`
	Button int16             `json:"button"`
	Ctrl   bool              `json:"ctrl"`
	Shift  bool              `json:"shift"`
	Alt    bool              `json:"alt"`
	Meta   bool              `json:"meta"`
}

// testdriverVendor is private to the WPT page runner. It translates the
// WebDriver subset used by these suites into the host-only engine input API.
const testdriverVendor = `(() => {
  const native = op => window.__wptInput(JSON.stringify(op));
  const point = (element, coords) => {
    const r = element.getBoundingClientRect();
    return {x: r.left + r.width / 2 + (coords?.x ?? 0), y: r.top + r.height / 2 + (coords?.y ?? 0)};
  };
  const pointer = (action, x, y, button=0) => native({kind:"pointer", action, x, y, button, ...modifiers});
  const keyNames = new Map([
    [0xE000,["Unidentified","" ]],[0xE001,["Cancel","" ]],[0xE002,["Help","" ]],
    [0xE003,["Backspace","Backspace"]],[0xE004,["Tab","Tab"]],[0xE005,["Clear","" ]],
    [0xE006,["Enter","Enter"]],[0xE007,["Enter","Enter"]],[0xE008,["Shift","ShiftLeft"]],
    [0xE009,["Control","ControlLeft"]],[0xE00A,["Alt","AltLeft"]],[0xE00B,["Pause","Pause"]],
    [0xE00C,["Escape","Escape"]],[0xE00D,[" ","Space"]],[0xE00E,["PageUp","PageUp"]],
    [0xE00F,["PageDown","PageDown"]],[0xE010,["End","End"]],[0xE011,["Home","Home"]],
    [0xE012,["ArrowLeft","ArrowLeft"]],[0xE013,["ArrowUp","ArrowUp"]],
    [0xE014,["ArrowRight","ArrowRight"]],[0xE015,["ArrowDown","ArrowDown"]],
    [0xE016,["Insert","Insert"]],[0xE017,["Delete","Delete"]],
    [0xE018,[";","Semicolon"]],[0xE019,["=","Equal"]]
  ]);
  for (let i=0;i<10;i++) keyNames.set(0xE01A+i,[String(i),"Numpad"+i]);
  for (const [cp,key,code] of [[0xE024,"*","NumpadMultiply"],[0xE025,"+","NumpadAdd"],
    [0xE026,",","NumpadComma"],[0xE027,"-","NumpadSubtract"],[0xE028,".","NumpadDecimal"],
    [0xE029,"/","NumpadDivide"]]) keyNames.set(cp,[key,code]);
  for (let i=1;i<=12;i++) keyNames.set(0xE030+i,["F"+i,"F"+i]);
  keyNames.set(0xE03D,["Meta","MetaLeft"]); keyNames.set(0xE040,["ZenkakuHankaku",""]);
  for (const [cp,key,code] of [[0xE050,"Shift","ShiftLeft"],[0xE051,"Control","ControlLeft"],
    [0xE052,"Alt","AltLeft"],[0xE053,"Meta","MetaLeft"],[0xE054,"PageUp","Numpad9"],
    [0xE055,"PageDown","Numpad3"],[0xE056,"End","Numpad1"],[0xE057,"Home","Numpad7"],
    [0xE058,"ArrowLeft","Numpad4"],[0xE059,"ArrowUp","Numpad8"],
    [0xE05A,"ArrowRight","Numpad6"],[0xE05B,"ArrowDown","Numpad2"],
    [0xE05C,"Insert","Numpad0"],[0xE05D,"Delete","NumpadDecimal"]]) keyNames.set(cp,[key,code]);
  const key = (value, down, mods={}) => {
    const cp = value.codePointAt(0);
    const special = value.length === 1 && keyNames.get(cp);
    const name = special ? special[0] : value;
    const code = special ? special[1] : (value.length === 1 && /^[a-z]$/i.test(value) ? "Key"+value.toUpperCase() : "Unidentified");
    return native({kind:"key", key:name, code, down, ...mods});
  };
  const modifiers = {ctrl:false,shift:false,alt:false,meta:false};
  const modifierFor = value => ({"Shift":"shift","Control":"ctrl","Alt":"alt","Meta":"meta"})[value];
  const modifierValues = {Shift:"\uE008",Control:"\uE009",Alt:"\uE00A",Meta:"\uE03D"};
  const transition = async (value, down) => {
    const special = value.length === 1 && keyNames.get(value.codePointAt(0));
    const name = special ? special[0] : value, mod = modifierFor(name);
    if (mod && down) modifiers[mod]=true;
    await key(value,down,{ctrl:modifiers.ctrl,shift:modifiers.shift,alt:modifiers.alt,meta:modifiers.meta});
    if (mod && !down) modifiers[mod]=false;
  };
  const button = b => b === 2 ? 2 : b === 1 ? 1 : 0;
  const vendor = window.test_driver_internal;
  vendor.click = async (element, coords) => {
    // test_driver.click has already scrolled the element into view and passes
    // the in-view center in viewport coordinates. Element-relative offsets
    // only apply to pointerMove in action_sequence.
    const p = coords ? {x:coords.x, y:coords.y} : point(element);
    await pointer(0,p.x,p.y); await pointer(1,p.x,p.y); await pointer(2,p.x,p.y);
  };
  vendor.send_keys = async (element, keys) => {
    element.focus();
    for (const value of keys) {
      if (value === String.fromCodePoint(0xE000)) {
        await releaseModifiers();
        continue;
      }
      const special = value.length === 1 && keyNames.get(value.codePointAt(0));
      const mod = special && modifierFor(special[0]);
      if (mod) await transition(value,true); else { await transition(value,true); await transition(value,false); }
    }
    await releaseModifiers();
  };
  const releaseModifiers = async () => {
    for (const [mod,value] of Object.entries(modifierValues)) if (modifiers[modifierFor(mod)]) await transition(value,false);
  };
  vendor.action_sequence = async sources => {
    const count = Math.max(0,...sources.map(s => (s.actions||[]).length));
    let x=0,y=0;
    for (let tick=0;tick<count;tick++) {
      let wait=0;
      for (const source of sources) {
        const a = source.actions?.[tick]; if (!a) continue;
        if (a.type === "pause") { wait=Math.max(wait,a.duration||0); continue; }
        if (source.type === "key") {
          if (a.type === "keyDown" || a.type === "keyUp") await transition(a.value,a.type === "keyDown");
        } else if (source.type === "pointer") {
          if (a.type === "pointerMove") {
            if (a.origin && a.origin !== "viewport" && a.origin !== "pointer") {
              const p = point(a.origin,{x:a.x||0,y:a.y||0}); x=p.x; y=p.y;
            } else if (a.origin === "pointer") { x += a.x||0; y += a.y||0; }
            else { x=a.x||0; y=a.y||0; }
            await pointer(0,x,y);
          } else if (a.type === "pointerDown") await pointer(1,x,y,button(a.button));
          else if (a.type === "pointerUp") await pointer(2,x,y,button(a.button));
        }
      }
      if (wait > 0) await new Promise(resolve => setTimeout(resolve,wait));
    }
  };
})();`
