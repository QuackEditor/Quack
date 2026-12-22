package main

import (
	"strings"
	"testing"
)

func TestJavaScriptSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "loader.mjs", `#!/usr/bin/env node
import { load } from "lib";
class Timer {
  #start = 1_000.5e-2;
  elapsed() { return this.#start / 100 / 2; }
}
const pattern = /a[/>]b\/c/giu;
const clean = value => value?.trim();
const data = names.map(name => name.length);
export async function fetchAll() {
  /* await
     pending */ await load(0xffn, 0b101, .25, false);
  return Promise.resolve(null).catch(handle); // done
}`, map[string]ink{
		"#!/usr/bin/env node": p.muted, "import": p.purple, `"lib"`: p.green,
		"Timer": p.teal, "#start": p.teal, "1_000.5e-2": p.gold, "elapsed": p.function, "this": p.purple,
		"/a[/>]b\\/c/giu": p.green, "100": p.gold, "clean": p.fg, "trim": p.function, "data": p.fg, "map": p.function, "length": p.teal,
		"async": p.purple, "fetchAll": p.function, "pending */": p.muted, "0xffn": p.gold, "0b101": p.gold,
		".25": p.gold, "false": p.gold, "null": p.gold, "catch": p.function, "// done": p.muted,
	})
	checkTokens(t, "line.cjs", "const line = `prefix \\${literal} ${"+
		"format({ text: `nested ${user.name}` })}\ntail`; let done = true;", map[string]ink{
		"prefix": p.green, "literal": p.green, "format": p.function, "nested": p.green, "user": p.fg, "name": p.teal,
		"tail": p.green, "let": p.purple, "true": p.gold,
	})
}

func TestTypeScriptSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "cache.MTS", `@Injectable()
export interface record<T extends object> {
  readonly id: string;
  payload?: T | undefined;
}
type Key<T> = keyof T & string;
const value = lookup<Record<string, number>>(key) satisfies unknown;
class Store { private items = new Map<string, record<boolean>>(); }`, map[string]ink{
		"@Injectable": p.gold, "interface": p.purple, "record": p.teal, "extends": p.purple, "object": p.teal,
		"readonly": p.purple, "string": p.teal, "undefined": p.gold, "Key": p.teal, "keyof": p.purple,
		"lookup": p.function, "Record": p.teal, "number": p.teal, "satisfies": p.purple,
		"unknown": p.teal, "private": p.purple, "boolean": p.teal,
	})
}

func TestScriptBindingsAndCalls(t *testing.T) {
	p := &themes[0]
	for _, file := range []string{"view.js", "view.ts", "view.jsx", "view.tsx"} {
		checkTokens(t, file, `const foo = () => {}
let read = async value => value
button.onclick = () => foo()
function run() { return read?.(String(1)) }`, map[string]ink{
			"foo": p.fg, "read": p.fg, "onclick": p.teal, "run": p.function, "String": p.teal,
		})
		checkTokens(t, file, "foo(); read?.(value); obj.String(value)", map[string]ink{
			"foo": p.function, "read": p.function, "String": p.function,
		})
	}
	checkTokens(t, "photo.ts", `const number = (key: string) => Number(params.get(key))
const from: Path = t => t * scale
const work: Handler = async () => {}
const values = Array<Vec3>(2)
const cache = new Map<string, Vec3>()
const target = new ui.widgets.Panel().open()
const data = new this.ArrayType(10)`, map[string]ink{
		"number": p.fg, "Number": p.teal, "from": p.fg, "Path": p.teal, "work": p.fg, "Handler": p.teal,
		"Array": p.teal, "Map": p.teal, "ui": p.fg, "Panel": p.teal, "open": p.function, "this": p.purple, "ArrayType": p.teal,
	})
	checkTokens(t, "photo.ts", "number('lat'); object(fields); from(t); apply!?.<Vec3>(v)", map[string]ink{
		"number": p.function, "object": p.function, "from": p.function, "apply": p.function,
	})
}

func TestScriptLongTemplateJump(t *testing.T) {
	p := &themes[0]
	const shader = "const source = `${enabled ? `\n"
	const body = "  vec3 value = normalize(direction);\n"
	d := document{root: tiny(shader + strings.Repeat(body, 300) + "${render()}\n` : ''}\n`\nconst draw = () => {}")}
	if s := d.syntaxAt(tsCode, 304, p); s.js.mode != jsBody {
		t.Fatal("jump past template left following code in a string")
	}
	d.syntax = nil
	if s := d.syntaxAt(tsCode, 302, p); s.js.mode != templateText || s.js.depth != 1 {
		t.Fatal("jump into nested template lost its enclosing interpolation")
	}
}

func TestJSXSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "Panel.jsx", `export function Panel({ items }) {
  return <>
    <main className="card">
      It's #1 &amp; // text
      {/* from
        items */}
      {items.map(item => <UI.Button
          data-id={item.id} {...opts}
          onClick={() => { select({ key: item.key }); }}
        ><Icon name='duck' />{item.label}</UI.Button>)}
    </main>
  </>;
}
const after = true;`, map[string]ink{
		"<>": p.purple, "<main": p.purple, "className": p.teal, `"card"`: p.green, "It's #1": p.fg,
		"&amp;": p.gold, "// text": p.fg, "items */": p.muted, "map": p.function, "<UI.Button": p.function,
		"data-id": p.teal, "opts": p.fg, "onClick": p.teal, "select": p.function, "<Icon": p.function,
		"'duck'": p.green, "label": p.teal, "</UI.Button": p.function, "</main>": p.purple,
		"</>": p.purple, "const": p.purple, "true": p.gold,
	})
	checkTokens(t, "Counter.tsx", `const id = <T,>(arg: T) => arg;
const fn = <U extends object>(v: U) => v;
const [count, set] = useState<number>(0);
const small = count<limit && limit > 0;
const view = <List<Item> items={rows}>
  {small ? <Header title={`+"`Count ${count + 1}`"+`} /> : null}
</List>;
export default view;`, map[string]ink{
		"id": p.fg, "arg": p.fg, "fn": p.fg, "extends": p.purple, "useState": p.function, "number": p.teal,
		"limit": p.fg, "<List": p.function, "<Item>": p.teal, "items": p.teal, "<Header": p.function,
		"title": p.teal, "Count": p.green, "1": p.gold, "null": p.gold, "default": p.purple,
	})
}

func TestEmbeddedScripts(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "doc.html", "<script>let n = 7; // note</script><em>OK</em>", map[string]ink{
		"let": p.purple, "7": p.gold, "// note": p.muted, "</script>": p.purple, "OK": p.fg,
	})
	checkTokens(t, "doc.md", "~~~JSX\nreturn <Bar text='hello' />;\n~~~\n"+
		"~~~typescript\ninterface Item { label: string }\n~~~\n# End", map[string]ink{
		"<Bar": p.function, "text": p.teal, "interface": p.purple, "string": p.teal, "# End": p.blue,
	})
}

func TestScriptContext(t *testing.T) {
	p := &themes[0]
	d := document{root: tiny("const box = <Box>\n{rows.map(n => (\n<Item text={`row ${\nn + 1\n}`} />\n))}\n</Box>\nconst x = 1")}
	for line, mode := range map[int]jsMode{1: jsxText, 2: jsBody, 3: jsBody, 5: jsBody, 6: jsxText, 7: jsBody} {
		s := d.syntaxAt(tsxCode, line, p)
		if s.js.mode != mode || line == 7 && s.js.depth != 0 {
			t.Errorf("row %d: %+v", line, s.js)
		}
	}
	d.root = d.root.replace(0, d.root.start(1), "/*\n")
	if s := d.syntaxAt(tsxCode, 6, p); !s.js.comment {
		t.Fatal("edit left stale JSX state")
	}
	checkTokens(t, "deep.jsx", "const d="+strings.Repeat("<a>", 100)+strings.Repeat("</a>", 100)+"; return 42", map[string]ink{"return": p.purple, "42": p.gold})
}
