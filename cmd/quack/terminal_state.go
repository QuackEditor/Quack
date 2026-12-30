package main

import (
	"fmt"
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
	Visible, Last  bool
	Current, First int
	Tabs           []savedTermTab
}
type savedTermTab struct {
	Active int
	Panes  []savedTermPane
}
type savedTermPane struct {
	ID       int
	Local    bool
	Dir      []byte
	Fraction position `json:",omitempty"`
}

func (p *termPane) directory() string {
	remote := len(p.start.SSH) > 0
	if !remote && runtime.GOOS == "linux" && p.frame.ShellPID > 0 && p.failure == "" {
		if dir, err := os.Readlink("/proc/" + strconv.Itoa(p.frame.ShellPID) + "/cwd"); err == nil && filepath.IsAbs(dir) {
			return dir
		}
	}
	dir := p.frame.Directory
	if strings.HasPrefix(dir, "file:") {
		u, err := url.Parse(dir)
		if err != nil {
			return p.start.Dir
		}
		dir = u.Path
		if !remote && runtime.GOOS == "windows" {
			dir = filepath.FromSlash(strings.TrimPrefix(dir, "/"))
		}
	}
	if remote && path.IsAbs(dir) || !remote && filepath.IsAbs(dir) {
		return dir
	}
	return p.start.Dir
}

func (t *terminalPanel) save() *savedTerminals {
	if t == nil || len(t.tabs) == 0 {
		return nil
	}
	s := &savedTerminals{Visible: t.visible, Last: t.last, Current: slices.Index(t.tabs, t.current), First: t.first}
	for _, tab := range t.tabs {
		st := savedTermTab{Active: slices.Index(tab.panes, tab.active)}
		for _, p := range tab.panes {
			pane := savedTermPane{ID: p.id, Local: len(p.start.SSH) == 0, Dir: []byte(p.directory())}
			if p.requested > 0 {
				pane.Fraction = p.row - position(math.Floor(float64(p.row)))
			}
			st.Panes = append(st.Panes, pane)
		}
		s.Tabs = append(s.Tabs, st)
	}
	return s
}

func (a *app) terminalPane(id int, dir string, local bool) *termPane {
	q := tb.Request{Op: "open", Dir: dir}
	label := "Local"
	if a.remote != nil && !local {
		q.SSH = append(slices.Clone(a.remote.shared), a.remote.args[1:]...)
		label = "SSH"
	}
	return &termPane{id: id, start: q, label: fmt.Sprintf("%s %d", label, id)}
}

func (a *app) restoreTerminals(s *savedTerminals) {
	if s == nil {
		return
	}
	t := &terminalPanel{visible: s.Visible, last: s.Last, first: s.First}
	ids := make(map[int]bool)
	for _, st := range s.Tabs {
		tab := &termTab{}
		for _, sp := range st.Panes {
			if sp.ID <= 0 || ids[sp.ID] || !sp.Local && a.remote == nil {
				continue
			}
			ids[sp.ID] = true
			t.next = max(t.next, sp.ID)
			dir := string(sp.Dir)
			if !sp.Local && !path.IsAbs(dir) {
				dir = a.remote.root
			}
			if sp.Local && !filepath.IsAbs(dir) {
				dir = a.localTerminalRoot()
			}
			p := a.terminalPane(sp.ID, dir, sp.Local)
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
			tab.panes = append(tab.panes, p)
		}
		if len(tab.panes) == 0 {
			continue
		}
		tab.active = tab.panes[clamp(st.Active, 0, len(tab.panes)-1)]
		t.tabs = append(t.tabs, tab)
	}
	if len(t.tabs) == 0 {
		return
	}
	t.current = t.tabs[clamp(s.Current, 0, len(t.tabs)-1)]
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
