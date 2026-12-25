package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const (
	defaultProblemsShare = .25
	problemsBar          = 26
	problemRow           = 24
	minEditorAbove       = 120 // left for the text when the panel is at its tallest
)

// Errors come first, then file order. Leave out hints, as the editor does.
func sortProblems(items []lspbridge.Diagnostic) []lspbridge.Diagnostic {
	var list []lspbridge.Diagnostic
	for _, item := range items {
		if item.Severity == lspbridge.Error || item.Severity == lspbridge.Warning {
			list = append(list, item)
		}
	}
	slices.SortStableFunc(list, func(a, b lspbridge.Diagnostic) int {
		if a.Severity != b.Severity {
			return cmp.Compare(a.Severity, b.Severity)
		}
		if a.Range.Start.Line != b.Range.Start.Line {
			return cmp.Compare(a.Range.Start.Line, b.Range.Start.Line)
		}
		return cmp.Compare(a.Range.Start.Character, b.Range.Start.Character)
	})
	return list
}

func (a *app) showsProblems() bool {
	return a.session != nil && a.settings == nil && a.lspAvailable() && a.doc().root.len() <= lspbridge.MaxDocument
}

// The last report stays up while the server checks an edit, so neither the
// count nor the list blinks on every keystroke.
func (a *app) problems() []lspbridge.Diagnostic {
	if !a.showsProblems() {
		return nil
	}
	return a.doc().problems
}

func countProblems(items []lspbridge.Diagnostic) (errors, warnings int) {
	for i := range items {
		if items[i].Severity == lspbridge.Error {
			errors++
		} else {
			warnings++
		}
	}
	return errors, warnings
}

func plural(n int, name string) string {
	if n != 1 {
		name += "s"
	}
	return strconv.Itoa(n) + " " + name
}

func problemIcon(severity int) symbol {
	if severity == lspbridge.Warning {
		return iconWarning
	}
	return iconSmallClose
}

func (a *app) toggleProblems() {
	if !a.showsProblems() {
		a.message("Problems need a language server for this file")
		return
	}
	a.ProblemsPanel = !a.ProblemsPanel
	a.paint = true
}

func (a *app) problemsLimits() (space, least, most int) {
	space = a.contentBottom() - a.barHeight()
	least = problemsBar + 2*treePad + 2*problemRow
	return space, least, max(least, space-minEditorAbove)
}

func (a *app) problemsHeight() int {
	if a.session == nil || !a.ProblemsPanel || !a.showsProblems() {
		return 0
	}
	share := a.ProblemsShare
	if share <= 0 || share >= 1 {
		share = defaultProblemsShare
	}
	space, least, most := a.problemsLimits()
	return clamp(int(math.Round(share*float64(space))), least, most)
}

func (a *app) resizeProblems(height int) {
	space, least, most := a.problemsLimits()
	a.ProblemsShare = float64(clamp(height, least, most)) / float64(max(1, space))
}

// The text, its scrollbar and the Find bar end here. The sidebar goes on down
// to contentBottom.
func (a *app) editorBottom() int { return a.contentBottom() - a.problemsHeight() }

func (a *app) problemsPanel() box {
	if h := a.problemsHeight(); h > 0 {
		return box{a.Width, a.contentBottom() - h, a.w - a.Width, h}
	}
	return box{}
}

// Drag the panel's top edge to resize it.
func (a *app) problemsHandle() box {
	if b := a.problemsPanel(); b.h > 0 {
		return box{b.x + splitGrab + 1, b.y - splitGrab, b.w - splitGrab - 1, 2*splitGrab + 1}
	}
	return box{}
}

func (a *app) problemsClose() box {
	if b := a.problemsPanel(); b.h > 0 {
		return box{a.w - 31, b.y + 1, 24, problemsBar - 1}
	}
	return box{}
}

func (a *app) problemsList() scrollList {
	b := a.problemsPanel()
	if b.h == 0 {
		return scrollList{}
	}
	return scrollList{
		header: b.y, inset: problemsBar, pos: &a.doc().problemRow, stride: problemRow, pad: treePad,
		height: b.h - problemsBar, count: len(a.problems()), motion: &a.sideMotion,
	}
}

func (a *app) problemsTrack(s scrollList) box {
	if s.pos == nil || s.limit() == 0 {
		return box{}
	}
	return box{a.w - scrollW, s.top(), scrollW, s.height}
}

// The row at a point, or -1 over the heading, the scrollbar and empty space.
func (a *app) problemAt(x, y int) int {
	s := a.problemsList()
	if s.pos == nil || x <= a.Width+splitGrab || x >= a.w || y < max(s.top(), s.origin()) || y >= s.top()+s.height ||
		a.problemsHandle().has(x, y) || a.problemsTrack(s).has(x, y) {
		return -1
	}
	if i := s.index(y); i < s.count {
		return i
	}
	return -1
}

// The problem that the caret is at or just past on its line.
func (a *app) currentProblem(items []lspbridge.Diagnostic) int {
	d := a.doc()
	head := d.main().Head
	line := d.root.prefix(head).lines
	found, last := -1, -1
	for i := range items {
		start := items[i].Range.Start
		if start.Line != line {
			continue
		}
		if at, ok := lspOffset(d.root, start); ok && at <= head && at > last {
			found, last = i, at
		}
	}
	return found
}

func (a *app) openProblem(i int) {
	items := a.problems()
	if i < 0 || i >= len(items) {
		return
	}
	start := items[i].Range.Start
	// The line can be gone or shorter if the server hasn't seen an edit yet.
	a.goTo(jumpTarget{line: start.Line + 1, column: 1, symbol: &start}, a.location())
	a.focus = "code"
}

// Returns whether the panel took the press. The caller clears any scroll
// motion before it calls after.
func (a *app) problemsPress(e event, doubleClick bool) (after func(), ok bool) {
	if a.problemsHandle().has(e.x, e.y) {
		if e.button == 1 && doubleClick {
			a.ProblemsShare = defaultProblemsShare
		} else if e.button == 1 {
			a.drag, a.grab = "problemSplit", e.y-a.problemsPanel().y
		}
		return nil, true
	}
	if !a.problemsPanel().has(e.x, e.y) {
		return nil, false
	}
	if e.button != 1 {
		return nil, true
	}
	s := a.problemsList()
	switch {
	case a.problemsClose().has(e.x, e.y):
		a.toggleProblems()
	case a.problemsTrack(s).has(e.x, e.y):
		return func() { a.startDrag(s, e.y, "problemScroll") }, true
	default:
		if i := a.problemAt(e.x, e.y); i >= 0 {
			return func() { a.openProblem(i) }, true
		}
	}
	return nil, true
}

func (a *app) drawProblems() {
	b := a.problemsPanel()
	if b.h == 0 {
		return
	}
	items := a.problems()
	a.full()
	a.fillBox(b, a.pane)
	a.fill(b.x, b.y, b.w, problemsBar, a.top)
	a.fill(b.x, b.y, b.w, 1, a.thumb)
	a.fill(b.x, b.y+problemsBar-1, b.w, 1, a.border)
	mid := b.y + problemsBar/2
	closing := a.problemsClose()
	a.clip = box{b.x, b.y, closing.x - b.x, problemsBar}
	x := a.note(b.x+14, mid+4, "Problems", a.fg) + 16
	errors, warnings := countProblems(items)
	for _, n := range []struct{ severity, count int }{{lspbridge.Error, errors}, {lspbridge.Warning, warnings}} {
		if n.count > 0 {
			color := a.diagnosticColor(n.severity)
			a.badge(x+7, mid, 7, problemIcon(n.severity), color)
			x = a.note(x+19, mid+4, strconv.Itoa(n.count), color) + 14
		}
	}
	a.full()
	a.closeButton(closing, a.overTool(closing))

	s := a.problemsList()
	if s.count == 0 {
		a.note(b.x+14, s.top()+treePad+s.stride/2+4, "No problems in this file", a.dim)
		return
	}
	s.bound()
	track := a.problemsTrack(s)
	free := a.drag == "" && !a.popupOpen() && !a.confirming()
	hovered := -1
	if free {
		hovered = a.problemAt(a.mx, a.my)
	}
	current := a.currentProblem(items)
	right := a.w
	if track.w > 0 {
		right = track.x
	}
	pane := box{b.x, s.top(), right - b.x, s.height}
	a.clip = pane
	a.shiftY = s.shift(a.scale)
	for i := s.index(s.top() - 1); i < s.count; i++ {
		y := s.origin() + i*s.stride
		if y >= s.top()+s.height {
			break
		}
		a.drawProblem(&items[i], box{b.x, y, right - b.x, s.stride}, i == current, i == hovered)
	}
	a.shiftY = scrollShift{}
	a.full()
	a.drawScrollbar(s, a.w, a.drag == "problemScroll" || free && track.has(a.mx, a.my))
}

func (a *app) drawProblem(item *lspbridge.Diagnostic, row box, current, over bool) {
	color := a.diagnosticColor(item.Severity)
	if current {
		a.fillBox(row, a.active)
		a.fill(row.x, row.y, 2, row.h, a.blue)
	} else if over {
		a.fillBox(row, a.hover)
	}
	mid := row.y + row.h/2
	a.badge(row.x+21, mid, 7, problemIcon(item.Severity), color)
	start := item.Range.Start
	where := fmt.Sprintf("Ln %d, Col %d", start.Line+1, a.problemColumn(start)+1)
	right := row.x + row.w - 12
	right -= a.width(&a.small, where)
	a.note(right, mid+4, where, a.dim)
	left := row.x + 38
	room := right - 16 - left
	message := strings.Join(strings.Fields(item.Message), " ")
	origin := item.Source
	if item.Code != "" {
		origin = strings.TrimSpace(origin + " " + item.Code)
	}
	// The message matters more than the tool that reported it.
	if w := a.width(&a.small, origin); origin != "" && w <= room/3 && a.width(&a.small, message)+w+12 <= room {
		end := a.note(left, mid+4, message, color)
		a.note(end+12, mid+4, origin, a.dim)
		return
	}
	a.note(left, mid+4, a.fitLabel(&a.small, message, max(0, room), ellipsisEnd), color)
}

// Match the column in the status bar, which counts tabs by their width.
func (a *app) problemColumn(p lspbridge.Position) int {
	d := a.doc()
	if at, ok := lspOffset(d.root, p); ok {
		x, _ := d.root.xy(at, d.indent.size())
		return x
	}
	return p.Character
}
