package main

import (
	"strings"
	"testing"
)

func TestPythonCalls(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "work.py", `class Processor:
    def process(self, data: str = ""):
        result = _Result(Path(data))
        yield from chunks(result)
        raise ValueError("invalid")`, map[string]ink{
		"Processor": p.teal, "process": p.function, "self": p.purple, "str": p.teal, "result": p.fg,
		"_Result": p.teal, "Path": p.teal, "chunks": p.function, "ValueError": p.teal,
	})
	checkTokens(t, "work.py", `match obj:
    case int() as value:
        print(value)`, map[string]ink{"match": p.purple, "case": p.purple, "int": p.teal, "print": p.function})
	checkTokens(t, "work.py", `match = pattern
case = 1
parser.add_argument("out", type=Path)
foo = lambda x: x
run(foo)`, map[string]ink{"match": p.fg, "case": p.fg, "type": p.fg, "Path": p.teal, "foo": p.fg, "lambda": p.purple, "run": p.function})
	checkTokens(t, "module.py", "from . import helpers\nload = tempfile.NamedTemporaryFile", map[string]ink{"import": p.purple, "NamedTemporaryFile": p.fg})
	checkTokens(t, "calls.py", `re.match(pattern, value)
obj.set(value)
driver.type(text)
items.count(key)
foo(item)
lhs@rhs`, map[string]ink{"match": p.function, "set": p.function, "type": p.function, "count": p.function, "foo": p.function, "@": p.teal, "rhs": p.fg})
}

func TestPythonDraftNames(t *testing.T) {
	p := &themes[0]
	head := `"""Example:
class hidden: ...
"""
from .model import Widget as view
from datetime import datetime
import collections as col
type rows = list[str]
labels: TypeAlias = set[str]
class packet: ...
class HTTP_Client: ...
def Build() -> packet: ...
Callback = lambda x: x
ready = False
limit = MAX_SIZE
`
	d := document{root: tiny(head + strings.Repeat("# padding\n", 1000) + "pass")}
	line := d.root.lines() - 1
	state := d.syntaxAt(pythonCode, line, p)
	for _, tc := range []struct {
		text, name string
		want       ink
	}{
		{"render(view())", "view", p.teal},
		{"arg: datetime", "datetime", p.teal},
		{"col.deque()", "deque", p.teal},
		{"obj.deque()", "deque", p.function},
		{"packet()", "packet", p.teal},
		{"HTTP_Client()", "HTTP_Client", p.teal},
		{"rows()", "rows", p.teal},
		{"arg: labels", "labels", p.teal},
		{"Build()", "Build", p.function},
		{"apply(Build)", "Build", p.fg},
		{"Callback(item)", "Callback", p.function},
		{"apply(Callback)", "Callback", p.fg},
		{"hidden()", "hidden", p.function},
		{"if ready:", "ready", p.fg},
		{"use(limit)", "limit", p.fg},
	} {
		b := []byte(tc.text)
		found := false
		for len(b) > 0 {
			n, color := state.next(p, b, len(b) == len(tc.text))
			if string(b[:n]) == tc.name {
				found = true
				if color != tc.want {
					t.Errorf("%s: %s has color %x, want %x", tc.text, tc.name, color, tc.want)
				}
			}
			b = b[n:]
		}
		if !found {
			t.Errorf("%q missing in %q", tc.name, tc.text)
		}
	}
	d.root = d.root.replace(d.root.len(), d.root.len(), " ")
	if d.syntaxAt(pythonCode, line, p).names != state.names {
		t.Error("unrelated edit discarded name cache")
	}
	d.root = d.root.replace(0, len(head), "")
	if d.syntaxAt(pythonCode, d.root.lines()-1, p).names != nil {
		t.Error("stale Python declarations")
	}
}

func TestPythonFormattedStrings(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "log.py", `msg = fr"{{raw}} {Path(name).resolve()!r:>{width}} {items[1:stop]} {a != b} end"
text = f"""first
{render({'id': value})}
last"""
ok = True`, map[string]ink{
		`fr"{{raw}} `: p.green, "Path": p.teal, "name": p.fg, "resolve": p.function,
		"!r:>": p.green, "width": p.fg, "stop": p.fg, "!=": p.teal, `end"`: p.green, "render": p.function,
		"'id'": p.green, "value": p.fg, `last"""`: p.green, "True": p.gold,
	})
	checkTokens(t, "log.py", "broken = f'{value\nnext_call()\nnormal = '{literal}'", map[string]ink{
		"next_call": p.function, "{literal}": p.green,
	})
}

func TestPythonJumpAfterDocstring(t *testing.T) {
	p := &themes[0]
	d := document{root: tiny("def f():\n    \"\"\"\n" + strings.Repeat("    Example text.\n", 600) + "    \"\"\"\n    return Widget()")}
	s := d.syntaxAt(pythonCode, d.root.lines()-1, p)
	if _, c := s.next(p, []byte("return Widget()"), true); c != p.purple {
		t.Fatal("closing docstring started a new string")
	}
}
