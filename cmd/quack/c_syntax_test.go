package main

import (
	"strings"
	"testing"
)

func TestCDeclarators(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "plugin.c", `static status (*callback)(const record *item, size_t length);
struct context *ctx;
union bits value;
event_t event;
guint64 * count;
result = invoke(*ptr) + a * b + q* filt->down;
if (enabled) { run(callback); }`, map[string]ink{
		"status": p.teal, "callback": p.fg, "record": p.teal, "item": p.fg, "length": p.fg,
		"context": p.teal, "ctx": p.fg, "bits": p.teal, "event_t": p.teal, "guint64": p.teal,
		"invoke": p.function, "ptr": p.fg, "q": p.fg, "enabled": p.fg, "run": p.function,
	})
	checkTokens(t, "calc.c", "total = left * right + lhs*rhs; mask = flags & bits;", map[string]ink{
		"left": p.fg, "right": p.fg, "lhs": p.fg, "rhs": p.fg, "flags": p.fg, "bits": p.fg,
	})
}

func TestCppTemplateCalls(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "work.cpp", `auto vector = std::make_unique<std::vector<int>>(3);
auto read = node.as<std::string>();
auto fn = parse<value_t>;
obj->set(value);
auto compare = lhs < limit && rhs > (x);
const Widget* const widget = nullptr;
enum class state { ready };
template<typename item, bool horizontal> struct panel {};
auto unfinished = convert<std::vector<int>;`, map[string]ink{
		"vector": p.fg, "make_unique": p.function, "as": p.function, "string": p.teal, "parse": p.fg, "value_t": p.teal,
		"set": p.function, "lhs": p.fg, "rhs": p.fg, "Widget": p.teal, "widget": p.fg,
		"class": p.purple, "state": p.teal, "item": p.teal, "horizontal": p.fg, "panel": p.teal, "convert": p.fg,
	})
}

func TestCDraftNames(t *testing.T) {
	p := &themes[0]
	for _, tc := range []struct {
		kind               syntaxKind
		declarations, line string
		want               map[string]ink
	}{
		{cCode, `/* typedef int hidden; */
typedef struct {
  int field;
} record;
typedef unsigned long count;
typedef count (*reader)(const record *);
struct stat stat;
int Read(record *item);`,
			"send((reader)cb, (count)n, sizeof(record), obj.count, stat.size, hidden, field, &Read);",
			map[string]ink{"reader": p.teal, "cb": p.fg, "count": p.teal, "record": p.teal, "stat": p.fg, "hidden": p.fg, "field": p.fg, "Read": p.fg}},
		{cppCode, `using std::invalid_argument;
using number = unsigned long;
class API_EXPORT Widget {};
template<class elem> struct box {};
const char *src = R"(
using hidden = int;
)";`,
			"auto x = Widget(number(3)); auto y = box<elem>(); throw invalid_argument(hidden);",
			map[string]ink{"Widget": p.teal, "number": p.teal, "box": p.teal, "elem": p.teal, "invalid_argument": p.teal, "hidden": p.fg}},
	} {
		d := document{root: tiny(tc.declarations + "\n" + strings.Repeat("// gap\n", 1500) + tc.line)}
		line := d.root.lines() - 1
		s := d.syntaxAt(tc.kind, line, p)
		names := s.names
		if names == nil {
			t.Fatal("missing declarations")
		}
		for row := []byte(tc.line); len(row) > 0; {
			member := s.lex.want == cMember
			n, color := s.next(p, row, len(row) == len(tc.line))
			word := string(row[:n])
			if want, ok := tc.want[word]; ok {
				if member {
					want = p.fg
				}
				if color != want {
					t.Errorf("%s in %q: got %x want %x", word, tc.line, color, want)
				}
			}
			row = row[n:]
		}
		d.root = d.root.replace(d.root.len(), d.root.len(), " ")
		if d.syntaxAt(tc.kind, line, p).names != names {
			t.Error("unrelated edit discarded name cache")
		}
		d.root = d.root.replace(0, len(tc.declarations), "")
		if got := d.syntaxAt(tc.kind, line, p).names; got != nil && ((*got)["Widget"] != 0 || (*got)["reader"] != 0) {
			t.Error("removed declarations still used")
		}
	}
}
