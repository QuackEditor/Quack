package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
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
	// While one key is recorded. It can make several edits, like Vim's repeat.
	start   *cursor // the caret before the first edit
	open    bool    // the last step still needs the caret after its edit
	skipped bool    // an edit could not be stored
}

// Line and word commands choose their range from the text around the caret,
// so a macro runs them again instead of repeating what they changed.
// These names are stored in macros.json.
const (
	macroComment   = "Toggle Line Comment"
	macroIndent    = "Indent Lines"
	macroUnindent  = "Unindent Lines"
	macroWordLeft  = "Delete Word Left"
	macroWordRight = "Delete Word Right"
	macroVim       = "Vim " // and the keys of a d or c command
)

var macroKills = map[string]string{
	"K":         "Kill Line",
	"D":         "Kill Word Right",
	"Backspace": "Kill Word Left",
}

var errNoVimRange = errors.New("Macro stopped, nothing to change here")

var macroLineCommands = map[commandID]string{
	selectLines:   "Select Line",
	deleteLines:   "Delete Line",
	joinLines:     "Join Lines",
	moveUp:        "Move Line Up",
	moveDown:      "Move Line Down",
	duplicateUp:   "Duplicate Line Up",
	duplicateDown: "Duplicate Line Down",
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
	d.capture, m.start, m.open, m.skipped = m, &before, false, false
	return func() {
		d.capture = nil
		if m.recording != d || a.doc() != d || a.focus != "code" || len(d.carets) != 1 {
			return
		}
		if len(m.steps) > n {
			m.endEdit(d.main())
			if m.skipped {
				a.message("Change not recorded in the macro")
			}
			return
		}
		after := d.main()
		if version != d.version {
			a.message("Change not recorded in the macro")
			return
		}
		if after == before {
			return
		}
		m.steps = append(m.steps, d.macroMove(before, after))
	}
}
func (d *document) macroMove(before, after cursor) macroStep {
	x, y := d.root.xy(before.Head, d.indent.size())
	xx, yy := d.root.xy(after.Head, d.indent.size())
	move := macroStep{Kind: "move", Rows: yy - y, Columns: xx - x, Shift: !after.empty()}
	if after.Head == d.root.end(yy) {
		move.Key = "End"
	} else if xx == 0 {
		move.Key = "Home"
	}
	return move
}

// Store both endpoints relative to the edit, even when a command leaves the
// replacement selected.
func (m *macroState) endEdit(c cursor) {
	if m.open {
		step := &m.steps[len(m.steps)-1]
		step.Columns -= c.Head
		step.Selection = c.Anchor - c.Head
		m.open = false
	}
}

// Recording pauses until the command is done, so its edit is not stored too.
func (d *document) recordCommand(name string) func() {
	m := d.capture
	if m == nil || name == "" {
		return func() {}
	}
	m.endEdit(d.main())
	m.steps = append(m.steps, macroStep{Kind: "command", Text: name})
	d.capture, m.start = nil, nil
	return func() { d.capture = m }
}
func (d *document) runMacroCommand(name string) error {
	switch name {
	case macroComment:
		return d.lineEdit(false, true)
	case macroIndent, macroUnindent:
		return d.lineEdit(name == macroUnindent, false)
	case macroWordLeft, macroWordRight:
		d.erase(name == macroWordLeft, true)
		return nil
	}
	if keys, ok := strings.CutPrefix(name, macroVim); ok {
		c, ok := parseVim(keys, false)
		if !ok || c.op != "d" && c.op != "c" {
			return nil
		}
		sel, line, ok := c.span(d, d.main().Head)
		if !ok {
			return errNoVimRange
		}
		if c.op == "c" || line || !sel.empty() {
			d.vimErase(c, []cursor{sel}, line)
		}
		return nil
	}
	for key, s := range macroKills {
		if s == name {
			if c := emacsRange(d.root, d.main(), key); !c.empty() {
				d.applyCarets([]change{{c.lo(), c.hi(), ""}}, false)
			}
			return nil
		}
	}
	for id, s := range macroLineCommands {
		if s == name {
			return d.lineCommand(id)
		}
	}
	return nil
}

// The keys that parseVim reads back, such as "Vim d2w" for 2dw and "Vim d$"
// for D. A count before 0 has no meaning and would read as another number.
func (c vimCommand) macroName() string {
	count := ""
	if c.explicit && c.motion != "0" {
		count = strconv.Itoa(c.count)
	}
	return macroVim + c.op + count + c.motion
}
func (d *document) recordEdit(op change) {
	c, m := d.main(), d.capture
	m.endEdit(c)
	start := m.start
	m.start = nil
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
			m.skipped = true
			return
		}
		for i := op.a; i < c.lo(); i = d.root.next(i) {
			step.Left++
		}
		for i := c.hi(); i < op.b; i = d.root.next(i) {
			step.Right++
		}
	}
	if start != nil && *start != c && start.empty() && c.empty() {
		m.steps = append(m.steps, d.macroMove(*start, c))
	}
	m.steps = append(m.steps, step)
	m.open = step.Kind == "edit"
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
		c, t, version := d.main(), d.root, d.version
		switch step.Kind {
		case "command":
			// Typing just before or after the replay is its own undo step.
			d.joinUndo = m.changed
			d.lastType = time.Time{}
			if err := d.runMacroCommand(step.Text); err != nil {
				a.message(err.Error())
				if err == errNoVimRange {
					m.steps = nil // as Vim does, or the next text goes to a wrong place
				}
			}
			d.joinUndo = false
			d.lastType = time.Time{}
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
			if step.Columns != 0 || step.Selection != 0 {
				head := d.boundary(max(lo, d.main().Head-step.Columns))
				d.set(cursor{d.boundary(head + step.Selection), head})
			}
		}
		if !m.changed && d.version != version {
			// Keep the tree of this undo step. A line command can finish
			// indexing, which the tree from the start of the replay lacks.
			d.undo[len(d.undo)-1].carets = m.start.carets
			m.changed = true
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
