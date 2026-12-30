package main

import (
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"math"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

type terminalPanel struct {
	first         int
	tabs          []*termTab
	current       *termTab
	visible, last bool
	next          int
	send          chan tb.Request
	frames        chan tb.Frame
	stop, done    chan struct{}
	blink         time.Time
	dark          bool
}
type termTab struct {
	close  box
	header box
	panes  []*termPane
	active *termPane
}
type termPane struct {
	id                            int
	label                         string
	area                          box
	start                         tb.Request
	running, shown                bool
	cols, rows, serial, requested int
	row                           position
	history                       int
	frame                         tb.Frame
	lines                         [][]tb.Run
	failure                       string
	anchor, head                  termPoint
}
type termPoint struct{ x, y int }

func (t *terminalPanel) post(f tb.Frame) bool {
	select {
	case <-t.stop:
		return false
	case t.frames <- f:
		postWake()
		return true
	}
}

func (t *terminalPanel) run() {
	defer close(t.done)
	if err := t.connect(); err != nil {
		t.post(tb.Frame{Error: "quack-term: " + err.Error()})
	}
}

func (t *terminalPanel) connect() error {
	exe, err := siblingHelper("quack-term")
	if err != nil {
		return errors.New("install the matching helper beside Quack")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	cmd := backgroundCommand(ctx, exe, "--stdio")
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { in.Close(); _ = cmd.Wait() }()
	go func() {
		select {
		case <-t.stop:
			in.Close()
		case <-ctx.Done():
			return
		}
		select {
		case <-time.After(2 * time.Second):
			cancel()
		case <-ctx.Done():
		}
	}()
	enc, dec := gob.NewEncoder(in), gob.NewDecoder(out)
	var v int
	if enc.Encode(tb.Version) != nil || dec.Decode(&v) != nil || v != tb.Version {
		return errors.New("incompatible protocol")
	}
	go func() {
		defer in.Close()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.stop:
				return
			case q := <-t.send:
				if enc.Encode(q) != nil {
					return
				}
			}
		}
	}()
	for {
		var f tb.Frame
		if err := dec.Decode(&f); err != nil {
			return err
		}
		if !t.post(f) {
			return nil
		}
	}
}

func (a *app) stopTerminals() {
	if t := a.term; t != nil {
		close(t.stop)
		a.term = nil
		if a.focus == "terminal" {
			a.focus = "code"
		}
	}
}
func (a *app) termVisible() bool { return a.term != nil && a.term.visible }
func (a *app) terminalInput() *termPane {
	if !a.termVisible() || a.focus != "terminal" || a.popupOrDialog() {
		return nil
	}
	return a.term.current.active
}
func (a *app) termSend(p *termPane, q tb.Request) bool {
	if p.failure != "" || a.term == nil {
		return false
	}
	q.ID = p.id
	select {
	case a.term.send <- q:
		return true
	default:
		a.message("Terminal is busy")
		return false
	}
}
func (a *app) newTerminal(dir string, local, split bool) {
	if a.term != nil {
		select {
		case <-a.term.done:
			a.stopTerminals()
		default:
		}
	}
	if a.term == nil {
		t := &terminalPanel{send: make(chan tb.Request, 256), frames: make(chan tb.Frame, 16), stop: make(chan struct{}), done: make(chan struct{})}
		a.term = t
		go t.run()
	}
	t := a.term
	t.next++
	q := tb.Request{Op: "open", Dir: filepath.Join(a.root, dir)}
	label := "Local"
	if a.remote != nil {
		if local {
			q.Dir, _ = os.UserHomeDir()
		} else {
			q.Dir = path.Join(a.remote.root, filepath.ToSlash(dir))
			q.SSH = append(slices.Clone(a.remote.shared), a.remote.args[1:]...)
			label = "SSH"
		}
	}
	p := &termPane{id: t.next, start: q, label: fmt.Sprintf("%s %d", label, t.next)}
	tab := t.current
	if !split || tab == nil {
		tab = &termTab{}
		t.tabs = append(t.tabs, tab)
	}
	tab.panes = append(tab.panes, p)
	tab.active = p
	a.showTerminal(tab)
}
func (a *app) showTerminal(tab *termTab) {
	t := a.term
	t.visible, t.last = true, true
	t.current = tab
	a.ProblemsPanel, a.logs.visible = false, false
	a.focus = "terminal"
	a.syncTerminalViews()
	a.paint = true
}
func (a *app) hideTerminal() {
	if !a.termVisible() {
		return
	}
	a.term.visible = false
	a.syncTerminalViews()
	if a.focus == "terminal" {
		a.focus = "code"
	}
	a.paint = true
}
func (a *app) syncTerminalViews() {
	t := a.term
	for _, tab := range t.tabs {
		for _, p := range tab.panes {
			show := t.visible && tab == t.current
			if p.running && p.shown != show {
				op := "hide"
				if show {
					op = "show"
				}
				if a.termSend(p, tb.Request{Op: op}) {
					p.shown = show
				}
			}
		}
	}
}
func (a *app) toggleTerminalPanel() {
	if a.termVisible() {
		a.hideTerminal()
	} else if a.term != nil {
		a.showTerminal(a.term.current)
	} else {
		a.newTerminal("", false, false)
	}
}
func (a *app) closeTerminal(p *termPane) {
	t := a.term
	tab := t.current
	i := slices.Index(tab.panes, p)
	if i < 0 {
		return
	}
	if len(tab.panes) == 1 {
		a.closeTerminalTab(tab)
		return
	}
	if p.running {
		a.termSend(p, tb.Request{Op: "close"})
	}
	tab.panes = slices.Delete(tab.panes, i, i+1)
	tab.active = tab.panes[min(i, len(tab.panes)-1)]
	a.paint = true
}

func (a *app) closeTerminalTab(tab *termTab) {
	t := a.term
	i := slices.Index(t.tabs, tab)
	if i < 0 {
		return
	}
	for _, p := range tab.panes {
		if p.running {
			a.termSend(p, tb.Request{Op: "close"})
		}
	}
	t.tabs = slices.Delete(t.tabs, i, i+1)
	if len(t.tabs) == 0 {
		a.stopTerminals()
	} else if t.current == tab {
		a.showTerminal(t.tabs[min(i, len(t.tabs)-1)])
	}
	a.paint = true
}
func (a *app) pollTerminals() {
	t := a.term
	if !t.blink.IsZero() && time.Now().After(t.blink) {
		t.blink = time.Time{}
		t.dark = !t.dark
		a.paint = true
	}
	for range cap(t.frames) {
		select {
		case f := <-t.frames:
			for _, tab := range t.tabs {
				for _, p := range tab.panes {
					if f.ID != 0 && p.id != f.ID {
						continue
					}
					switch {
					case f.Error != "":
						p.failure = f.Error
					case f.Clipboard != "":
						copyText(f.Clipboard)
					default:
						old := p.row
						p.update(f)
						if a.sideMotion.pos == &p.row && old != p.row {
							a.sideMotion.target += float64(p.row-old) * float64(a.lh)
						}
					}
					if p.shown {
						a.paint = true
					}
				}
			}
		default:
			return
		}
	}
}

func (p *termPane) update(f tb.Frame) {
	n := f.Rows + 2*tb.Overscan
	if len(p.lines) != n {
		p.lines = make([][]tb.Run, n)
	}
	for _, l := range f.Lines {
		if l.Y >= 0 && l.Y < n {
			p.lines[l.Y] = l.Runs
		}
	}
	f.Lines = nil
	if f.Serial == p.serial {
		// Apply only the change in anchor coordinates. The user may
		// have continued scrolling since the helper received the request.
		oldBase := p.history - p.requested
		p.row += position(f.History - f.Offset - oldBase)
		p.row = max(0, min(p.row, position(f.History)))
		p.history = f.History
		p.requested = f.Offset
	}
	p.frame = f
}

func (a *app) termLayout(p *termPane, b box) {
	p.area = b
	w, h := clamp((b.w-14-scrollW)/max(1, a.cw), 1, 2048), clamp(b.h/max(1, a.lh), 1, 1024)
	if p.cols != w || p.rows != h {
		q := tb.Request{Op: "resize"}
		if !p.running {
			q = p.start
		}
		q.Cols, q.Rows, q.Serial = w, h, p.serial+1
		if a.termSend(p, q) {
			p.cols, p.rows, p.serial = w, h, q.Serial
			p.running, p.shown = true, true
		}
	}
	// Only the acknowledged history length matches the current scroll position.
	back := clamp(p.history-p.firstVisible(a.lh, a.scale), 0, p.history)
	if back != p.requested && a.termSend(p, tb.Request{Op: "view", Serial: p.serial + 1, Offset: back}) {
		p.requested = back
		p.serial++
	}
}

// Scroll animation can settle just below a row boundary. Anchor the first
// row that actually paints a physical pixel, keeping the fractional offset.
func (p *termPane) firstVisible(height int, dpi scale) int {
	y := float64(p.row)
	step := float64(height) * float64(dpi)
	if math.Round(y*step) == math.Round(math.Ceil(y)*step) {
		return int(math.Ceil(y))
	}
	return int(y)
}
