package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestGoSignatureSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "view.go", `func (v *view) draw(x, y point, rows []*row, opts ...option) (box, result, error) {
	if visible { return box{}, result{}, nil }
}`, map[string]ink{
		"*view": p.teal, "draw": p.function, "x": p.fg, "y": p.fg, "point": p.teal,
		"rows": p.fg, "*row": p.teal, "opts": p.fg, "option": p.teal, "box": p.teal,
		"result": p.teal, "error": p.teal, "visible": p.fg,
	})
	checkTokens(t, "task.go", `func run(load func(*input, config) (answer, error), next step) *worker {`, map[string]ink{
		"run": p.function, "load": p.fg, "*input": p.teal, "config": p.teal,
		"answer": p.teal, "next": p.fg, "step": p.teal, "*worker": p.teal,
	})
}

func TestGoTypeExpressions(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "values.go", `type rows []item
const (
	first mode = iota
)
v := &view{data: []cell{}}
c := make(chan *job, 1)
d := new([count]record)
e := value.(*detail)
f := append([]entry(nil), rest...)
g := time.Duration(delay)
h := reader.Duration()
if ready { use(*ptr, a * b) }`, map[string]ink{
		"item": p.teal, "first": p.fg, "mode": p.teal, "view": p.teal, "data": p.fg,
		"cell": p.teal, "make": p.function, "*job": p.teal, "new": p.function,
		"count": p.fg, "record": p.teal, "*detail": p.teal, "entry": p.teal,
		"time": p.fg, "Duration": p.teal, "delay": p.fg, "ready": p.fg, "ptr": p.fg,
	})
	checkTokens(t, "calls.go", "reader.Duration(); C.SDL_GetWindowFlags(w); C.CString(name)", map[string]ink{
		"Duration": p.function, "SDL_GetWindowFlags": p.function, "CString": p.function,
	})
}

func TestGoPackageConversions(t *testing.T) {
	dir := t.TempDir()
	for file, src := range map[string]string{
		"types.go": "package ui\ntype offset int\ntype (\n point struct{ x int }\n unit float64\n)\n",
		"view.go":  "package ui\n// type fake int\nconst text = `type sample int`\nfunc render() { type hidden int }\n",
		"ext.go":   "package ui_test\ntype extra int\n",
	} {
		must(t, os.WriteFile(filepath.Join(dir, file), []byte(src), 0600))
	}
	names := readGoTypes(context.Background(), dir)["view.go"]
	if names == nil || len(*names) != 3 || !(*names)["unit"] {
		t.Fatal("package type names", names)
	}
	p := &themes[0]
	for src, want := range map[string]ink{
		"offset(max(x, y))": p.teal, "(*point).move": p.teal, "(*ref).x": p.fg,
		"offset()": p.function, "offset(a, b)": p.function, "obj.offset(x)": p.function,
		"func offset(x int)": p.function, "offset := other": p.fg,
	} {
		s := syntax{kind: goCode, goTypes: names}
		for i := 0; i < len(src); {
			n, c := s.next(p, []byte(src[i:]), i == 0)
			switch src[i : i+n] {
			case "offset", "point", "ref":
				if c != want {
					t.Errorf("%s: got %x want %x", src, c, want)
				}
			}
			i += n
		}
	}
}
