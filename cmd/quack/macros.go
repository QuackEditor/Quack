package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Record editor operations, never raw shortcuts, shell commands or menu
// actions. A saved macro can only move the caret and edit the active draft.
type macroStep struct {
	Kind          string
	Key           string
	Ctrl, Shift   bool
	Text          string
	Left, Right   int
	Rows, Columns int
	Selection     int `json:",omitempty"`
}
type macroState struct {
	recording *document
	steps     []macroStep
	replay    *macroReplay
}
type macroReplay struct {
	doc     *document
	steps   []macroStep
	version uint64
	start   revision
	changed bool
}

func (a *app) recordMacro() {
	d := a.doc()
	if len(d.carets) != 1 {
		a.message("Use one cursor to record")
		return
	}
	a.macros = macroState{recording: d}
	a.notice = ""
	a.paint = true
}
func (a *app) stopMacro() {
	if a.macros.recording != nil {
		a.macros.recording = nil
		a.message("Macro recorded")
	}
}
func (a *app) captureMacro() func() {
	m := &a.macros
	d := m.recording
	if a.focus != "code" || a.dialog != "" || a.doc() != d || d.capture != nil || a.popupOpen() || len(d.carets) != 1 {
		return func() {}
	}
	before, version, n := d.main(), d.version, len(m.steps)
	d.capture = m
	return func() {
		d.capture = nil
		if m.recording != d || a.doc() != d || a.focus != "code" || len(d.carets) != 1 {
			return
		}
		if len(m.steps) > n {
			// Store both endpoints relative to the edit, even when a
			// command leaves the replacement selected.
			step := &m.steps[len(m.steps)-1]
			if step.Kind == "edit" {
				step.Columns -= d.main().Head
				step.Selection = d.main().Anchor - d.main().Head
			}
			return
		}
		after := d.main()
		if version != d.version || after == before {
			return
		}
		x, y := d.root.xy(before.Head, d.indent.size())
		xx, yy := d.root.xy(after.Head, d.indent.size())
		move := macroStep{Kind: "move", Rows: yy - y, Columns: xx - x, Shift: !after.empty()}
		if after.Head == d.root.end(yy) {
			move.Key = "End"
		} else if xx == 0 {
			move.Key = "Home"
		}
		m.steps = append(m.steps, move)
	}
}
func (d *document) recordEdit(op change) {
	c := d.main()
	step := macroStep{Kind: "edit", Text: op.text, Columns: op.a + len(op.text)}
	// A wrap acts on the next selection, not the recorded line.
	if !c.empty() && op.a == c.lo() && op.b == c.hi() && len(op.text) == c.hi()-c.lo()+2 && op.text[1:len(op.text)-1] == string(d.root.read(c.lo(), c.hi())) {
		step.Kind = "wrap"
		step.Text = op.text[:1] + op.text[len(op.text)-1:]
		step.Columns = 1
	}
	// Store distances in character units so replay cannot split UTF-8.
	if op.a != c.lo() || op.b != c.hi() {
		if op.a > c.lo() || op.b < c.hi() {
			return
		}
		for i := op.a; i < c.lo(); i = d.root.next(i) {
			step.Left++
		}
		for i := c.hi(); i < op.b; i = d.root.next(i) {
			step.Right++
		}
	}
	d.capture.steps = append(d.capture.steps, step)
}

func (a *app) playMacro(steps []macroStep) {
	d := a.doc()
	if len(steps) == 0 || a.macros.recording != nil {
		a.message("Record and stop a macro first")
		return
	}
	if len(d.carets) != 1 {
		a.message("Use one cursor to replay")
		return
	}
	d.snippet = nil
	a.macros.replay = &macroReplay{doc: d, steps: steps, version: d.version, start: d.snapshot()}
	a.advanceMacro()
}
func (a *app) advanceMacro() {
	m := a.macros.replay
	d := a.doc()
	if d != m.doc || d.version != m.version {
		a.macros.replay = nil
		return
	}
	deadline := time.Now().Add(3 * time.Millisecond)
	before := d.version
	for n := 0; n < 128 && len(m.steps) > 0 && time.Now().Before(deadline); n++ {
		step := m.steps[0]
		m.steps = m.steps[1:]
		c, t := d.main(), d.root
		switch step.Kind {
		case "navigate":
			a.navigate(event{key: step.Key, ctrl: step.Ctrl, shift: step.Shift})
		case "move":
			x, y := t.xy(c.Head, d.indent.size())
			y = clamp(y+step.Rows, 0, t.lines()-1)
			p := t.offset(y, max(0, x+step.Columns), d.indent.size())
			if step.Key == "Home" {
				p = t.start(y)
			} else if step.Key == "End" {
				p = t.end(y)
			}
			if !step.Shift {
				c.Anchor = p
			}
			d.set(cursor{c.Anchor, p})
		case "edit", "wrap":
			lo, hi := c.lo(), c.hi()
			if step.Kind == "wrap" {
				if len(step.Text) != 2 {
					continue
				}
				step.Text = step.Text[:1] + string(t.read(lo, hi)) + step.Text[1:]
			}
			for i := 0; i < step.Left && lo > 0; i++ {
				lo = t.prev(lo)
			}
			for i := 0; i < step.Right && hi < t.len(); i++ {
				hi = t.next(hi)
			}
			d.joinUndo = m.changed
			d.apply([]change{{lo, hi, step.Text}}, false)
			d.joinUndo = false
			if !m.changed {
				d.undo[len(d.undo)-1] = m.start
				m.changed = true
			}
			if step.Columns != 0 || step.Selection != 0 {
				head := d.boundary(max(lo, d.main().Head-step.Columns))
				d.set(cursor{d.boundary(head + step.Selection), head})
			}
		}
	}
	m.version = d.version
	if len(m.steps) == 0 {
		a.macros.replay = nil
	}
	if d.version != before {
		a.editDone()
	} else {
		a.reveal()
	}
}

func savedMacros() (map[string][]macroStep, error) {
	var saved map[string][]macroStep
	err := readConfig("macros.json", &saved)
	if saved == nil {
		saved = make(map[string][]macroStep)
	}
	return saved, err
}
func (a *app) saveMacro() {
	if len(a.macros.steps) == 0 || a.macros.recording != nil {
		a.message("Record and stop a macro first")
		return
	}
	a.askText("Save macro by name", "", func(name string) {
		name = strings.TrimSpace(name)
		if name == "" {
			return
		}
		saved, err := savedMacros()
		if err != nil {
			a.message(err.Error())
			return
		}
		saved[name] = a.macros.steps
		path, err := configFile("macros.json")
		if err == nil {
			err = os.MkdirAll(filepath.Dir(path), 0700)
		}
		if err == nil {
			err = atomicWrite(path, 0600, func(w io.Writer) error { return json.NewEncoder(w).Encode(saved) }, nil)
		}
		if err != nil {
			a.message(err.Error())
			return
		}
		a.message("Saved macro · " + name)
	})
}
func (a *app) pickMacro() {
	saved, err := savedMacros()
	if err != nil {
		a.message(err.Error())
		return
	}
	names := make([]string, 0, len(saved))
	for name := range saved {
		names = append(names, name)
	}
	sort.Strings(names)
	a.choices("Run saved macro", names, func(i int) { a.playMacro(saved[names[i]]) })
}
