// Random keys and properties for bobo. main.go runs this inside a container:
// some of these keys run shell commands and write files.
import { always, now, next } from "@antithesishq/bombadil";
import { ActionGenerator, branch, leaf } from "@antithesishq/bombadil/actions";
import { ActionTemplate, extract as termExtract } from "@antithesishq/bombadil/terminal";

export {
  exitSuccess,
  noReplacementChars,
} from "@antithesishq/bombadil/terminal/defaults";

// Escape a literal string so it can be used as a Regexp that generates exactly that string.
function lit(s: string): string {
  let out = "";
  for (const ch of s) {
    const c = ch.codePointAt(0)!;
    if (c < 32 || c === 127) {
      out += "\\x" + c.toString(16).padStart(2, "0");
    } else if ("\\.*+?^${}()|[]".includes(ch)) {
      out += "\\" + ch;
    } else {
      out += ch;
    }
  }
  return out;
}

const ENTER = "\r";
const ESC = "\x1b";
const TAB = "\t";
const BS = "\x7f";
const CTRL_T = "\x14";

// Weighted keys: bobo's real keys, mostly reading-mode navigation.
const navKeys: [number, string][] = [
  [6, "j"], [6, "k"], [4, " "], [3, "b"], [2, "g"], [2, "G"],
  [2, "/"], [2, "n"], [2, "N"], [3, TAB], [7, ENTER], [2, "f"],
  [2, "r"], [2, "v"], [1, "V"], [2, "y"], [2, "o"], [2, "z"],
  [1, "Z"], [1, "d"], [1, "u"], [28, ESC], [1, CTRL_T], [1, ":"],
  [2, "?"], [2, "i"], [1, "[["], [1, "]]"], [1, "H"], [1, "L"],
  [1, "+"], [1, "-"], [1, "="], [1, "c"], [1, "\\"], [1, "I"],
  [1, BS], [1, "|"], [1, "*"], [1, "!"], [1, "O"], [1, "x"],
  [1, "m"], [1, "w"], [1, "e"], [1, "s"], [1, "t"], [1, "."],
  [1, "]"], [1, "["], [2, "1"], [2, "2"], [2, "3"], [1, "0"],
  [1, "9"], [1, "4"], [1, "5"],
  [1, ","],
];

const leaders: [number, string][] = [
  [3, ",pc"], [3, ",pt"], [2, ",pa"], [2, ",oc"], [2, ",gl"],
  [2, ",ps"], [2, ",gd"], [2, ",od"], [1, ",oi"], [1, ",ap"],
  [1, ",ed"], [1, ",ei"], [1, ",eo"], [1, ",ab"], [1, ",oo"],
  [1, ",ol"], [1, ",p,"], [1, ",g,"],
];

const texts: [number, string][] = [
  [2, "hello world"], [1, "héllo ☃ 日本語"], [1, "ünïcödé "],
  [1, "https://example.com/"], [1, "search term\r"], [1, "0123456789"],
  [1, "a\tb"], [1, "x y z"],
];

const rareKeys: [number, string][] = [[1, "q"], [1, "\x03"]];

export const actions = new ActionGenerator(() => {
  const sep = (s: string) => leaf({ TypeText: { Regexp: lit(s) } } as ActionTemplate);
  return branch([
    [7000, branch(navKeys.map(([w, k]) => [w, sep(k)] as [number, any]))],
    [1500, branch(leaders.map(([w, k]) => [w, sep(k)] as [number, any]))],
    [1000, branch(texts.map(([w, k]) => [w, sep(k)] as [number, any]))],
    [300, leaf({ Resize: { rows: [5, 50], columns: [20, 160] } } as ActionTemplate)],
    [1, branch(rareKeys.map(([w, k]) => [w, sep(k)] as [number, any]))],
  ]);
});

// Screen text helpers.
const screenText = (s: any): string => {
  let t = "";
  const rows = s.grid.size.rows;
  for (let i = 0; i < rows; i++) t += s.grid.rowText(i) + "\n";
  return t;
};

const crashed = termExtract((state) => {
  const t = screenText(state);
  return (
    t.includes("panic:") ||
    t.includes("goroutine ") ||
    t.includes("runtime error") ||
    t.includes("fatal error")
  );
});

const blank = termExtract((state) => {
  if (state.exitStatus != null) return false;
  const rows = state.grid.size.rows;
  for (let i = 0; i < rows; i++) {
    if (state.grid.rowText(i).trim() !== "") return false;
  }
  return true;
});

export const noCrashText = always(() => !crashed.current);

// Not three fully blank screens in a row (while the process is still running).
const blank3 = now(() => blank.current)
  .and(next(() => blank.current))
  .and(next(() => next(() => blank.current)));
export const notBlankRun = always(blank3.not());
