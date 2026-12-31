package main

import (
	"math"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

// Save layout and directories only. Shell output, commands, transport
// credentials and live reconnect addresses never go in session.json.
type savedTerminals struct {
	Visible, Last bool
	Current       int
	Sections      []savedTermSection
	Tabs          []savedTermTab `json:",omitempty"` // Before each split had its own tabs.
}
type savedTermSection struct {
	Start          float64 `json:",omitempty"`
	Active, Offset int
	Tabs           []savedTermPane
}
type savedTermTab struct {
	Active int
	Panes  []savedTermPane
}
type savedTermPane struct {
	ID         int
	Cols, Rows int `json:",omitempty"`
	Local      bool
	Dir        []byte
	Fraction   position `json:",omitempty"`
}

func (p *termPane) directory() string {
	remote := len(p.start.SSH) > 0
	if !remote && runtime.GOOS == "linux" && p.frame.ShellPID > 0 && p.failure == "" {
		if dir, err := os.Readlink("/proc/" + strconv.Itoa(p.frame.ShellPID) + "/cwd"); err == nil && filepath.IsAbs(dir) {
			return dir
		}
	}
	dir := p.frame.Directory
	if !remote {
		if dir = tb.LocalDirectory(dir, p.start.Dir); dir != "" {
			return dir
		}
		return p.start.Dir
	}
	if strings.HasPrefix(dir, "file:") {
		u, err := url.Parse(dir)
		if err != nil {
			return p.start.Dir
		}
		dir = u.Path
	}
	if path.IsAbs(dir) {
		return dir
	}
	return p.start.Dir
}

func (t *terminalPanel) save() *savedTerminals {
	if t == nil {
		return nil
	}
	s := &savedTerminals{Visible: t.visible, Last: t.last}
	if t.current != nil {
		s.Current = slices.Index(t.sections, t.current)
	}
	for _, section := range t.sections {
		st := savedTermSection{Active: slices.Index(section.tabs, section.active), Offset: section.offset, Start: section.start}
		for _, p := range section.tabs {
			pane := savedTermPane{ID: p.id, Cols: p.cols, Rows: p.rows, Local: len(p.start.SSH) == 0, Dir: []byte(p.directory())}
			if p.requested > 0 {
				pane.Fraction = p.row - position(math.Floor(float64(p.row)))
			}
			st.Tabs = append(st.Tabs, pane)
		}
		s.Sections = append(s.Sections, st)
	}
	return s
}

func (a *app) terminalPane(id int, dir string, local bool) *termPane {
	q := tb.Request{Op: "open", Dir: dir}
	if a.remote != nil && !local {
		// Keep remote shells off the window's ControlMaster so restart and Esc do not drop them.
		var args []string
		if len(a.remote.shared) > 0 {
			args = []string{"-S", "none"}
		}
		q.SSH = append(args, a.remote.args[1:]...)
	}
	return &termPane{id: id, start: q}
}

func (a *app) restoreTerminals(s *savedTerminals) {
	if s == nil || a.restricted() {
		return
	}
	t := &terminalPanel{visible: s.Visible, last: s.Last, restoring: true}
	ids := make(map[int]bool)
	sections, current := s.Sections, s.Current
	if len(sections) == 0 {
		// Old layouts grouped splits under a shared tab. Keep each
		// column together and select the previously visible shells.
		current = 0
		for i, old := range s.Tabs {
			for j, pane := range old.Panes {
				if j == len(sections) {
					sections = append(sections, savedTermSection{})
				}
				col := &sections[j]
				if i == s.Current {
					col.Active = len(col.Tabs)
					current = old.Active
				}
				col.Tabs = append(col.Tabs, pane)
			}
		}
	}
	for _, st := range sections {
		section := &termSection{offset: st.Offset, start: st.Start}
		for _, sp := range st.Tabs {
			if sp.ID <= 0 || ids[sp.ID] || !sp.Local && a.remote == nil {
				continue
			}
			ids[sp.ID] = true
			t.next = max(t.next, sp.ID)
			dir := string(sp.Dir)
			if !sp.Local && !path.IsAbs(dir) {
				dir = a.remote.root
			}
			// An older version could save any folder that a program reported.
			if sp.Local && (!filepath.IsAbs(dir) || !tb.Reachable(dir, a.localTerminalRoot())) {
				dir = a.localTerminalRoot()
			}
			p := a.terminalPane(sp.ID, dir, sp.Local)
			if sp.Cols > 0 && sp.Cols <= 2048 && sp.Rows > 0 && sp.Rows <= 1024 {
				p.cols, p.rows = sp.Cols, sp.Rows
			}
			// A live helper retains the logical anchor. The editor owns
			// the sub-row position, which a fresh shell clamps to zero.
			if sp.Fraction > 0 && sp.Fraction < 1 {
				p.row = sp.Fraction
			}
			if sp.Local {
				p.start.Fallback = a.localTerminalRoot()
			} else {
				p.start.Fallback = a.remote.root
			}
			section.tabs = append(section.tabs, p)
		}
		if len(section.tabs) == 0 {
			continue
		}
		section.active = section.tabs[clamp(st.Active, 0, len(section.tabs)-1)]
		t.sections = append(t.sections, section)
	}
	if len(t.sections) > 0 {
		t.current = t.sections[clamp(current, 0, len(t.sections)-1)]
		t.sections[0].start = 0
	} else if !t.visible || len(sections) > 0 {
		return
	}
	a.term = t
	if t.visible {
		a.ProblemsPanel, a.logs.visible = false, false
	}
}

func (a *app) localTerminalRoot() string {
	if a.remote == nil {
		return a.root
	}
	home, _ := os.UserHomeDir()
	return home
}
