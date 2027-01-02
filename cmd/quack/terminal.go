package main

import (
	"context"
	"encoding/gob"
	"errors"
	"io"
	"math"
	"net"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

type terminalPanel struct {
	reconnect         string
	sections          []*termSection
	current           *termSection
	divider           int // Index of the section to the right of a drag.
	visible, last     bool
	restoring         bool
	resumeThrough     int // Last tab ID inherited from the live helper.
	stagedWidth       int
	placementDeadline time.Time
	next              int
	send              chan tb.Request
	frames            chan tb.Frame
	stop, done        chan struct{}
	blink             time.Time
	dark              bool
	colors            [128]termContrast
}
type termSection struct {
	start  float64 // Left edge as a fraction of panel width, zero for equal splits.
	strip  box
	offset int
	tabs   []*termPane
	active *termPane
}
type termPane struct {
	folderKey                     string
	taskStatus                    string
	task                          string
	finished, changed             bool
	issues                        map[string][]lspbridge.Diagnostic
	header, close                 box
	id                            int
	area                          box
	start                         tb.Request
	running, shown                bool
	cols, rows, serial, requested int
	row                           position
	history, historyRows          int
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

func (t *terminalPanel) start(address string) {
	t.send = make(chan tb.Request, 256)
	t.frames = make(chan tb.Frame, 16)
	t.stop, t.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(t.done)
		var err error
		if address != "" {
			err = t.reattach(address)
		} else {
			err = t.connect()
		}
		if err != nil {
			t.post(tb.Frame{Error: "quack-term: " + err.Error()})
		}
	}()
}

func (t *terminalPanel) reattach(address string) error {
	c, err := net.DialTimeout("unix", address, 2*time.Second)
	if err != nil {
		return t.connect()
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	enc, dec, ok := terminalHandshake(c, c)
	if !ok {
		c.Close()
		return t.connect()
	}
	defer c.Close()
	c.SetDeadline(time.Time{})
	// Foreground Unix restarts exec in place. Reap the inherited child.
	if runtime.GOOS != "windows" {
		if pid, err := strconv.Atoi(filepath.Base(address)); err == nil && pid > 0 {
			if proc, err := os.FindProcess(pid); err == nil {
				go proc.Wait()
			}
		}
	}
	return t.exchange(c, enc, dec)
}

func terminalHandshake(in io.Writer, out io.Reader) (*gob.Encoder, *gob.Decoder, bool) {
	enc, dec := gob.NewEncoder(in), gob.NewDecoder(out)
	var v int
	return enc, dec, enc.Encode(tb.Version) == nil && dec.Decode(&v) == nil && v == tb.Version
}

func (t *terminalPanel) connect() error {
	exe, err := siblingHelper("quack-term")
	if err != nil {
		return errors.New("install the matching helper beside Quack")
	}
	cmd := backgroundCommand(context.Background(), exe, "--stdio")
	// The requested working directory belongs to the PTY child only.
	if runtime.GOOS == "windows" {
		cmd.Dir = filepath.Dir(exe)
	}
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return err
	}
	defer func() { go cmd.Wait() }()
	enc, dec, ok := terminalHandshake(in, out)
	if !ok {
		return errors.New("incompatible protocol")
	}
	return t.exchange(in, enc, dec)
}

func (t *terminalPanel) exchange(in io.Closer, enc *gob.Encoder, dec *gob.Decoder) error {
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer in.Close()
		for {
			select {
			case <-done:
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
		if f.Reconnect != "" {
			t.reconnect = f.Reconnect
			return nil
		}
		if !t.post(f) {
			return nil
		}
	}
}

// Called only after the project has saved successfully. Drain pending
// updates so a busy terminal can't block its own handoff acknowledgement.
func (t *terminalPanel) detach() string {
	if t == nil || t.send == nil {
		return ""
	}
	timeout := time.NewTimer(2 * time.Second)
	defer timeout.Stop()
	send := t.send
	for {
		select {
		case send <- tb.Request{Op: "detach"}:
			send = nil
		case <-t.frames:
		case <-t.done:
			return t.reconnect
		case <-timeout.C:
			return ""
		}
	}
}

func (a *app) clearTerminalDrag() {
	switch a.drag {
	case "termSelect", "termReport", "termSplit", "problemScroll":
		a.drag = ""
	}
}

func (a *app) stopTerminals() {
	if t := a.term; t != nil {
		if t.stop != nil {
			close(t.stop)
		}
		a.term = nil
		a.clearTerminalDrag()
		if a.focus == "terminal" && !a.quit {
			a.focus = "code"
		}
	}
}
func (a *app) termVisible() bool { return a.term != nil && a.term.visible }
func (a *app) terminalInput() *termPane {
	if !a.termVisible() || a.term.current == nil || a.focus != "terminal" || a.popupOrDialog() {
		return nil
	}
	return a.term.current.active
}
func (a *app) termSend(p *termPane, q tb.Request) bool {
	if p.failure != "" || a.term == nil {
		return false
	}
	if a.term.send == nil {
		if q.Op == "close" {
			return true
		}
		a.term.start("")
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
	if a.blockRestricted() {
		return
	}
	var folder *workspaceFolder
	if a.workspace != nil {
		if dir == "" {
			dir = a.activeFolder().key
		}
		var rel string
		folder, rel = a.folderFor(dir)
		if folder == nil || !a.canRunIn(folder) {
			return
		}
		dir = rel
	}
	if a.term != nil {
		select {
		case <-a.term.done:
			a.stopTerminals()
		default:
		}
	}
	if a.term == nil {
		a.term = &terminalPanel{}
	}
	t := a.term
	t.next++
	remote, root, key := a.remote, a.localTerminalRoot(), ""
	if folder != nil {
		remote, key = folder.ssh, folder.key
		if remote == nil {
			root = folder.Path
		} else if local {
			dir = ""
		}
	}
	if remote != nil && !local {
		if remote.sftp.Load() {
			a.message("Remote terminals are unavailable over SFTP")
			return
		}
		dir = path.Join(remote.root, filepath.ToSlash(dir))
	} else {
		dir = filepath.Join(root, dir)
	}
	p := newTermPane(t.next, dir, local, remote)
	p.folderKey = key
	section := t.current
	if split || section == nil {
		section = &termSection{}
		at := slices.Index(t.sections, t.current) + 1
		if len(t.sections) > 1 && t.sections[1].start > 0 {
			end := 1.0
			if at < len(t.sections) {
				end = t.sections[at].start
			}
			section.start = (t.current.start + end) / 2
		}
		t.sections = slices.Insert(t.sections, at, section)
	}
	section.tabs = append(section.tabs, p)
	section.active = p
	a.showTerminal(section)
}
func (a *app) showTerminal(section *termSection) {
	t := a.term
	t.visible, t.last = true, true
	t.current = section
	a.ProblemsPanel, a.logs.visible = false, false
	a.focus = "terminal"
	a.syncTerminalViews()
	a.paint = true
}
func (a *app) hideTerminal() {
	if !a.termVisible() {
		return
	}
	a.clearTerminalDrag()
	if a.term.current == nil {
		a.stopTerminals()
		a.paint = true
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
	for _, section := range t.sections {
		for _, p := range section.tabs {
			show := t.visible && p == section.active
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
func (a *app) closeTerminal(section *termSection, p *termPane) {
	t := a.term
	i := slices.Index(section.tabs, p)
	if i < 0 {
		return
	}
	a.clearTerminalDrag()
	a.termSend(p, tb.Request{Op: "close"})
	section.tabs = slices.Delete(section.tabs, i, i+1)
	if len(section.tabs) == 0 {
		j := slices.Index(t.sections, section)
		t.sections = slices.Delete(t.sections, j, j+1)
		if len(t.sections) > 0 {
			t.sections[0].start = 0
		}
		if len(t.sections) == 0 {
			a.stopTerminals()
			if t.visible {
				// Leave the dock open without retaining the helper or its channels.
				a.term = &terminalPanel{visible: true, last: true}
			}
		} else if t.current == section {
			t.current = t.sections[min(j, len(t.sections)-1)]
		}
	} else if section.active == p {
		section.active = section.tabs[min(i, len(section.tabs)-1)]
		a.syncTerminalViews()
	}
	a.paint = true
}

// A maximized window can present its normal frame before the compositor
// supplies the actual width. A temporary shrink permanently truncates
// termemu's live rows. Keep the helper connected but leave its grids alone
// until the panel has been laid out at the new window width.
func (a *app) terminalPlacementPending() bool {
	t := a.term
	if t.stagedWidth == 0 {
		return false
	}
	if a.windowWidth() == t.stagedWidth {
		return true
	}
	t.stagedWidth = 0
	t.placementDeadline = time.Time{}
	return false
}

// The first paint opens visible panes. Start the rest after the restart
// connection and font metrics are ready, even if the whole dock is hidden.
func (a *app) openSavedTerminals(visibleOnly bool) {
	t := a.term
	bar := a.terminalBar()
	if !t.visible {
		bar = box{a.Width, 0, a.w - a.Width, panelHeaderHeight}
	}
	t.layoutSections(bar)
	pending := false
	for _, section := range t.sections {
		b := section.strip
		b.h = a.savedPanelHeight() - 2*panelHeaderHeight - 1
		for _, p := range section.tabs {
			if p.running {
				continue
			}
			if t.send != nil && len(t.send) == cap(t.send) {
				return
			}
			shown := t.visible && p == section.active
			if visibleOnly && (!shown || b.w <= 0 || b.h <= 0) {
				pending = true
				continue
			}
			a.sizeTerminal(p, b, shown)
			pending = pending || !p.running && p.failure == ""
		}
	}
	t.restoring = pending
}

func (a *app) pollTerminals() {
	t := a.term
	if t.resumeThrough != 0 && a.win != nil && a.win.resizeUntil.After(t.placementDeadline) {
		t.placementDeadline = a.win.resizeUntil
	}
	if !t.placementDeadline.IsZero() && !time.Now().Before(t.placementDeadline) {
		t.resumeThrough = 0
		t.stagedWidth = 0
		t.placementDeadline = time.Time{}
		a.paint = true
	}
	if t.restoring && !a.terminalPlacementPending() {
		a.openSavedTerminals(false)
	}
	if !t.blink.IsZero() && time.Now().After(t.blink) {
		t.blink = time.Time{}
		t.dark = !t.dark
		a.paint = true
	}
	a.drainTerminalFrames()
}

func (a *app) drainTerminalFrames() {
	t := a.term
	defer func() {
		for _, section := range t.sections {
			for _, p := range section.tabs {
				if p.changed {
					a.session.problems.publish(taskProblemID(p.task), p.issues)
					p.changed = false
					a.paint = true
				}
			}
		}
	}()
	for range cap(t.frames) {
		select {
		case f := <-t.frames:
			for _, section := range t.sections {
				for _, p := range section.tabs {
					if f.ID != 0 && p.id != f.ID {
						continue
					}
					oldTitle := p.frame.Title
					switch {
					case f.TaskIssue != nil:
						a.taskProblem(p, *f.TaskIssue)
					case f.TaskDone:
						p.finished = true
						p.taskStatus = f.Title
						a.paint = true
					case f.MetadataOnly:
						p.frame.Title, p.frame.Directory, p.frame.ShellPID = f.Title, f.Directory, f.ShellPID
					case f.Error != "":
						p.failure = f.Error
					case f.Clipboard != "":
						if a.allowTerminalClipboard(p, f.ID) {
							copyText(f.Clipboard)
						}
					default:
						old := p.row
						p.update(f)
						if a.sideMotion.pos == &p.row && old != p.row {
							a.sideMotion.target += float64(p.row-old) * float64(a.lh)
						}
					}
					if p.shown || t.visible && oldTitle != p.frame.Title {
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
		// Scrollback frames preserve the top line. Keep the bottom line
		// fixed on height changes, just as the live grid does automatically.
		if p.requested > 0 && p.historyRows > 0 && p.row > 0 {
			p.row += position(p.historyRows - f.Rows)
		}
		p.historyRows = f.Rows
		p.row = max(0, min(p.row, position(f.History)))
		p.history = f.History
		p.requested = f.Offset
	}
	p.frame = f
}

func (a *app) sizeTerminal(p *termPane, b box, shown bool) {
	if a.terminalPlacementPending() {
		return
	}
	w, h := clamp((b.w-14-scrollW)/max(1, a.cw), 1, 2048), clamp(b.h/max(1, a.lh), 1, 1024)
	// Reconnect at the live grid, including background tabs. A compositor
	// can send several intermediate sizes even for an ordinary window.
	// Shrinking to any of them irreversibly clips termemu's active rows.
	if a.term.resumeThrough != 0 && p.id <= a.term.resumeThrough && p.cols > 0 {
		w, h = p.cols, p.rows
	}
	if !p.running || p.cols != w || p.rows != h {
		q := tb.Request{Op: "resize"}
		if !p.running {
			q = p.start
			q.Background = !shown
		}
		q.Cols, q.Rows, q.Serial = w, h, p.serial+1
		if a.termSend(p, q) {
			p.cols, p.rows, p.serial = w, h, q.Serial
			p.running, p.shown = true, shown
		}
	}
}

func (a *app) termLayout(p *termPane, b box) {
	p.area = b
	a.sizeTerminal(p, b, true)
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
