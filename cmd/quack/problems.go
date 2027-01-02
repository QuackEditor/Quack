package main

import (
	"fmt"
	"maps"
	"math"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const (
	defaultProblemsShare = .25
	problemsBar          = panelHeaderHeight
	problemStep          = 24
	minEditorAbove       = 120 // left for the text when the panel is at its tallest
)

// Problems in the whole project, as far as its language servers report them.
// The last report of a file stays until the next one, so the list doesn't blink
// while a server checks an edit, or go away with an idle server.
type projectProblems struct {
	keepEmpty        bool                                         // explicitly opened in this session
	owner            map[string]string                            // the group that reported each of files
	files            map[string][]lspbridge.Diagnostic            // errors first
	published        map[string]map[string][]lspbridge.Diagnostic // by extension, then like files
	muted            bool                                         // leave out files, since servers are off
	shown            map[string][]lspbridge.Diagnostic            // all of them
	folders          map[string]int                               // highest severity among descendants
	folded           map[string]bool
	tabs             map[string]bool // files eligible for open-tab diagnostics
	row              position
	rows             []problemRow // nil after a change
	errors, warnings int
	copiedUntil      time.Time
	copiedRow        *problemRow
}

// A heading for each file, then its problems.
type problemRow struct {
	name             string
	item             *lspbridge.Diagnostic // nil in a heading
	errors, warnings int                   // in a heading
}

// Reports arrive faster than frames while a server loads the project.
type problemInbox struct {
	mu      sync.Mutex
	pending *lspbridge.ProjectReport
}

func (b *problemInbox) add(r *lspbridge.ProjectReport) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.pending == nil || r.Reset || r.Group != b.pending.Group {
		b.pending = r
		return
	}
	if b.pending.Files == nil {
		b.pending.Files = r.Files
		return
	}
	for name, items := range r.Files {
		b.pending.Files[name] = items
	}
}

func (b *problemInbox) take() *lspbridge.ProjectReport {
	b.mu.Lock()
	defer b.mu.Unlock()
	r := b.pending
	b.pending = nil
	return r
}

func (a *app) pollProblems() {
	a.syncProblemTabs()
	if r := a.lsp.project.take(); r != nil {
		if !a.prefs.WholeProjectDiagnostics {
			// A server can publish workspace results or reply after a tab closed.
			for name := range r.Files {
				if !a.session.problems.tabs[name] {
					delete(r.Files, name)
				}
			}
			if len(r.Files) == 0 && !r.Reset {
				return
			}
		}
		a.session.problems.update(r)
		if !r.Reset {
			a.closeEmptyProblems()
		}
		a.paint = true
	}
}

// A panel opened for diagnostics closes when they clear. Show Problems Panel
// and the Problems tab also support staying open without diagnostics.
func (a *app) closeEmptyProblems() {
	a.muteProblems()
	if !a.problems.keepEmpty && len(a.session.problems.shown) == 0 {
		a.ProblemsPanel = false
	}
}

func (p *projectProblems) update(r *lspbridge.ProjectReport) {
	if p.files == nil {
		p.files, p.folded = make(map[string][]lspbridge.Diagnostic), make(map[string]bool)
		p.owner = make(map[string]string)
	}
	if r.Reset {
		for name := range p.files {
			if p.owner[name] == r.Group {
				delete(p.files, name)
			}
		}
	}
	for name, items := range r.Files {
		if items = sortProblems(items); len(items) > 0 {
			p.files[name], p.owner[name] = items, r.Group
		} else {
			delete(p.files, name)
			delete(p.folded, name)
		}
	}
	p.layout()
}

// Replace what an extension has published. This never changes what servers say.
func (p *projectProblems) publish(id string, files map[string][]lspbridge.Diagnostic) (had bool) {
	if p.published == nil {
		p.published = make(map[string]map[string][]lspbridge.Diagnostic)
	}
	if p.folded == nil {
		p.folded = make(map[string]bool)
	}
	had = p.published[id] != nil
	delete(p.published, id)
	if len(files) > 0 {
		p.published[id] = files
	}
	p.layout()
	return had
}

// Forget the problems of extensions that are gone.
func (p *projectProblems) keep(installed func(string) bool) (changed bool) {
	n := len(p.published)
	maps.DeleteFunc(p.published, func(id string, _ map[string][]lspbridge.Diagnostic) bool {
		return !strings.HasPrefix(id, "task:") && !installed(id)
	})
	if changed = len(p.published) != n; changed {
		p.layout()
	}
	return changed
}

// A compiler often repeats what its language server says. Show that once.
func (p *projectProblems) merge() {
	p.shown = p.files
	if p.muted {
		p.shown = nil
	}
	if len(p.published) == 0 {
		return
	}
	if p.shown = maps.Clone(p.shown); p.shown == nil {
		p.shown = make(map[string][]lspbridge.Diagnostic)
	}
	type key struct {
		at      lspbridge.Position
		message string
	}
	for _, id := range slices.Sorted(maps.Keys(p.published)) {
		for name, items := range p.published[id] {
			list, seen := slices.Clone(p.shown[name]), make(map[key]bool)
			for _, v := range list {
				seen[key{v.Range.Start, v.Message}] = true
			}
			for _, v := range items {
				if k := (key{v.Range.Start, v.Message}); !seen[k] {
					seen[k] = true
					list = append(list, v)
				}
			}
			p.shown[name] = sortProblems(list)
		}
	}
}

// Files with errors come before those that only have warnings.
func (p *projectProblems) layout() {
	p.merge()
	p.copiedUntil, p.copiedRow = time.Time{}, nil
	p.rows, p.errors, p.warnings = nil, 0, 0
	var heads []problemRow
	for name, items := range p.shown {
		h := problemRow{name: name}
		h.errors, h.warnings = countProblems(items)
		p.errors += h.errors
		p.warnings += h.warnings
		heads = append(heads, h)
	}
	sort.Slice(heads, func(i, j int) bool {
		a, b := &heads[i], &heads[j]
		if (a.errors > 0) != (b.errors > 0) {
			return a.errors > 0
		}
		return comparePaths(a.name, b.name) < 0
	})
	clear(p.folders)
	for _, h := range heads {
		// Errors come first, so an already marked ancestor is final.
		for dir := gitParent(h.name); dir != "" && p.folders[dir] == 0; dir = gitParent(dir) {
			if p.folders == nil {
				p.folders = make(map[string]int)
			}
			p.folders[dir] = p.severity(h.name)
		}
		p.rows = append(p.rows, h)
		if p.folded[h.name] {
			continue
		}
		items := p.shown[h.name]
		for i := range items {
			p.rows = append(p.rows, problemRow{name: h.name, item: &items[i]})
		}
	}
}

func reportsOpen(t *tab) bool {
	return !t.Untitled && !t.Binary && !t.missing && t.diff == nil
}

// Track the set even in whole-project mode. Closing an unsaved tab means
// the server must check the file on disk again.
func (a *app) syncProblemTabs() {
	p, open, same := &a.session.problems, 0, true
	for _, t := range a.Tabs {
		if reportsOpen(t) {
			open++
			same = same && p.tabs[t.Name]
		}
	}
	if same && open == len(p.tabs) {
		return
	}
	prior := p.tabs
	p.tabs = make(map[string]bool, open)
	for _, t := range a.Tabs {
		if reportsOpen(t) {
			p.tabs[t.Name] = true
		}
	}
	if maps.Equal(prior, p.tabs) {
		return // two tabs share a name
	}
	if !a.prefs.WholeProjectDiagnostics {
		a.keepOpenProblems()
	}
	a.recheckProblems()
}

func (a *app) keepOpenProblems() {
	p := &a.session.problems
	before := len(p.files)
	for name := range p.files {
		if !p.tabs[name] {
			delete(p.files, name)
			delete(p.owner, name)
			delete(p.folded, name)
		}
	}
	if before != len(p.files) {
		p.layout()
		a.closeEmptyProblems()
		a.paint = true
	}
}

// Ask again after files change outside the editor. The helper looks for them
// before it answers. Leave an idle one alone.
func (a *app) recheckProblems() {
	if c := a.lsp; c != nil && c.ctx.Err() == nil && c.diagnostics.doc != nil && c.diagnostics.due.IsZero() {
		c.diagnostics.due = time.Now()
	}
}

// Errors come first, then file order. Leave out hints, as the editor does.
func sortProblems(items []lspbridge.Diagnostic) []lspbridge.Diagnostic {
	var list []lspbridge.Diagnostic
	for _, item := range items {
		if item.Severity == lspbridge.Error || item.Severity == lspbridge.Warning {
			list = append(list, item)
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		a, b := &list[i], &list[j]
		if a.Severity != b.Severity {
			return a.Severity < b.Severity
		}
		if a.Range.Start.Line != b.Range.Start.Line {
			return a.Range.Start.Line < b.Range.Start.Line
		}
		return a.Range.Start.Character < b.Range.Start.Character
	})
	return list
}

// Diagnostics belong to the project, even when the active tab has no document.
func (a *app) showsProblems() bool {
	if a.session == nil {
		return false
	}
	servers := a.muteProblems()
	if a.settings != nil || a.remote != nil {
		return false
	}
	return servers || len(a.session.problems.published) > 0
}

// Leave out what servers said before the user turned them off.
func (a *app) muteProblems() (servers bool) {
	p := &a.session.problems
	if servers = a.prefs.EnableLSP; p.muted == servers {
		p.muted = !servers
		p.layout()
	}
	return servers
}

// The sidebar and tabs use the most severe problem for the file.
func (p *projectProblems) severity(name string) int {
	if items := p.shown[name]; len(items) > 0 {
		return items[0].Severity
	}
	return 0
}

func (a *app) problemRows() []problemRow {
	if !a.showsProblems() {
		return nil
	}
	return a.session.problems.rows
}

func (a *app) problemCounts() (errors, warnings int) {
	if !a.showsProblems() {
		return 0, 0
	}
	return a.session.problems.errors, a.session.problems.warnings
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

func (a *app) showProblemsPanel() {
	a.zen = false
	a.hideTerminal()
	if a.term != nil {
		a.term.last = false
	}
	a.LastOutput = false
	a.logs.visible, a.ProblemsPanel = false, true
	a.problems.keepEmpty, a.paint = true, true
}

func (a *app) showOutputPanel(visible bool) {
	if visible {
		a.zen = false
	}
	a.hideTerminal()
	if visible && a.term != nil {
		a.term.last = false
	}
	a.LastProblems = !visible && a.ProblemsPanel
	a.LastOutput = visible || a.logs.visible
	a.logs.visible, a.ProblemsPanel = visible, false
	a.problems.keepEmpty, a.paint = false, true
}

func (a *app) toggleProblems() {
	if a.termVisible() || a.logs.visible || a.problemsHeight() == 0 {
		a.showProblemsPanel()
		a.problems.keepEmpty = len(a.problemRows()) == 0
	} else {
		a.showOutputPanel(false)
	}
}

func (a *app) problemsLimits() (space, least, most int) {
	space = a.contentBottom() - a.barHeight()
	least = problemsBar + 2*treePad + 2*problemStep
	most = max(least, space-minEditorAbove)
	if a.termVisible() {
		// Allow a wrapped prompt to redraw without scrolling its first
		// rows into history when the dock is dragged to its minimum.
		least = clamp(2*panelHeaderHeight+1+4*a.lh, least, most)
	} else if a.hasPanelToolbar() {
		least = min(most, least+problemsBar+1)
	}
	return space, least, most
}

func (a *app) problemsHeight() int {
	if a.zen {
		return 0
	}
	if a.session == nil || a.settings != nil || !a.termVisible() && !a.logs.visible && !a.ProblemsPanel {
		return 0
	}
	if !a.termVisible() && !a.logs.visible && !a.problems.keepEmpty && (!a.showsProblems() || len(a.session.problems.shown) == 0) {
		return 0
	}
	if a.web.panelHeight > 0 {
		return a.web.panelHeight
	}
	return a.savedPanelHeight()
}

func (a *app) savedPanelHeight() int {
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

// Dragging the panel's top edge resizes it, and so does the rest of its header.
func (a *app) problemsHandle() box {
	if b := a.problemsPanel(); b.h > 0 {
		return box{b.x + splitGrab + 1, b.y - splitGrab, b.w - splitGrab - 1, 2*splitGrab + 1}
	}
	return box{}
}

func (a *app) problemsHeader() box {
	b := a.problemsPanel()
	b.h = min(b.h, problemsBar)
	return b
}

func (a *app) hasPanelToolbar() bool {
	if a.logs.visible {
		return a.logs.current != nil
	}
	if a.session == nil || !a.ProblemsPanel || a.termVisible() {
		return false
	}
	n, w := a.problemCounts()
	return n+w > 0
}

func (a *app) panelToolbar(header box) box {
	if !a.hasPanelToolbar() {
		return box{}
	}
	header.y += header.h
	return header
}

// Only the first row is a resize handle. Both rows contain buttons.
func (a *app) panelToolsAt(x, y int) bool {
	h := a.problemsHeader()
	return h.has(x, y) || y >= h.y+h.h && y < h.y+2*h.h && a.panelToolbar(h).has(x, y)
}

func (a *app) problemsClose() box {
	return panelClose(a.problemsHeader())
}

const problemCountGap = 14

type problemLabels [2]string

func problemCountLabels(errors, warnings int, verbose bool) (labels problemLabels) {
	for i, n := range [2]int{errors, warnings} {
		if n > 0 {
			if verbose {
				labels[i] = plural(n, [2]string{"error", "warning"}[i])
			} else {
				labels[i] = strconv.Itoa(n)
			}
		}
	}
	return labels
}

func (a *app) problemCountsWidth(labels problemLabels) int {
	w := 0
	for _, label := range labels {
		if label != "" {
			w += 19 + problemCountGap + a.width(&a.small, label)
		}
	}
	return w
}

func (a *app) overProblemsButton(x, y int) bool {
	return a.panelToolsAt(x, y) && !a.onSplit(x) && a.panelTools().hit(x, y)
}

// File headings stay in panel order even when their diagnostics are folded.
func (p *projectProblems) text() string {
	var out strings.Builder
	for _, row := range p.rows {
		if row.item != nil {
			continue
		}
		p.writeFile(&out, row.name)
	}
	return out.String()
}

func (p *projectProblems) writeFile(out *strings.Builder, name string) {
	for _, item := range p.shown[name] {
		writeProblem(out, name, &item)
		out.WriteByte('\n')
	}
}

func writeProblem(out *strings.Builder, name string, item *lspbridge.Diagnostic) {
	at := item.Range.Start
	severity := "error"
	if item.Severity == lspbridge.Warning {
		severity = "warning"
	}
	fmt.Fprintf(out, "%s:%d:%d: %s", filepath.ToSlash(name), at.Line+1, at.Character+1, severity)
	if origin := problemOrigin(item); origin != "" {
		fmt.Fprintf(out, " [%s]", origin)
	}
	fmt.Fprintf(out, ": %s", item.Message)
}

func (a *app) problemCopyButton(y int) box {
	return box{a.Width + splitGrab + 1, y, problemStep, problemStep}
}

func (a *app) copyProblems(text string, row *problemRow) {
	p := &a.session.problems
	if copyText(text) {
		p.copiedUntil, p.copiedRow = time.Now().Add(time.Second), row
	} else {
		p.copiedUntil, p.copiedRow = time.Time{}, nil
		a.message("Could not copy problems")
	}
	a.paint = true
}

func (a *app) tickProblemCopy(now time.Time) {
	if a.session == nil {
		return
	}
	p := &a.session.problems
	if !p.copiedUntil.IsZero() && !now.Before(p.copiedUntil) {
		p.copiedUntil, p.copiedRow = time.Time{}, nil
		a.paint = true
	}
}

func (a *app) drawProblemCopy(button box, copied bool) {
	over := a.overTool(button)
	a.toolFace(button, over, false)
	icon, color := a.copyIcon(over, copied)
	a.iconIn(button, icon, color)
}

func (a *app) panelListInset() int {
	if a.hasPanelToolbar() {
		return 2*problemsBar + 1
	}
	return problemsBar
}

func (a *app) problemsList() scrollList {
	if a.termVisible() {
		if a.term.current == nil {
			return scrollList{}
		}
		return a.termScroll(a.term.current.active)
	}
	b := a.problemsPanel()
	if b.h == 0 {
		return scrollList{}
	}
	if a.logs.visible {
		return a.outputList(b)
	}
	inset := a.panelListInset()
	return scrollList{
		header: b.y, inset: inset, pos: &a.session.problems.row, stride: problemStep, pad: treePad,
		height: b.h - inset, count: len(a.problemRows()), motion: &a.sideMotion,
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
	if a.termVisible() || a.session != nil && a.logs.visible {
		return -1
	}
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

// The row of the problem that the caret is at or just past on its line.
func (a *app) currentProblem(rows []problemRow) int {
	d, name := a.doc(), a.activeName()
	if d == nil || d.readOnly || d.binary() {
		return -1
	}
	head := d.main().Head
	line := d.root.prefix(head).lines
	found, last := -1, -1
	for i, r := range rows {
		if r.item == nil || r.name != name || r.item.Range.Start.Line != line {
			continue
		}
		if at, ok := lspOffset(d.root, r.item.Range.Start); ok && at <= head && at > last {
			found, last = i, at
		}
	}
	return found
}

// Fold a file or go to a problem.
func (a *app) openProblem(i int) {
	rows := a.problemRows()
	if i < 0 || i >= len(rows) {
		return
	}
	r := rows[i]
	if r.item == nil {
		p := &a.session.problems
		p.folded[r.name] = !p.folded[r.name]
		p.layout()
		return
	}
	from, start := a.location(), r.item.Range.Start
	if r.name != a.activeName() || a.doc() == nil || a.revision != nil {
		if !a.projectFile(r.name) {
			a.message("This file is outside the project or missing")
			return
		}
		a.openMode(r.name, true)
		if a.doc() == nil || a.activeName() != r.name {
			return
		}
	}
	// The line can be gone or shorter if the server hasn't seen an edit yet.
	a.goTo(jumpTarget{line: start.Line + 1, column: 1, symbol: &start}, from)
	a.focus = "code"
}

func (a *app) problemsResizeAt(x, y int) bool {
	return (a.problemsHandle().has(x, y) || a.problemsHeader().has(x, y)) && !a.overProblemsButton(x, y)
}

// Returns whether the panel took the press. The caller clears any scroll
// motion before it calls after.
func (a *app) problemsPress(e event, doubleClick bool) (after func(), ok bool) {
	if a.problemsResizeAt(e.x, e.y) {
		if e.button == 1 && doubleClick {
			a.ProblemsShare = defaultProblemsShare
			a.resizeWebTab()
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
	if a.panelToolsAt(e.x, e.y) {
		a.pressPanelTools(e)
		return nil, true
	}
	s := a.problemsList()
	switch {
	case a.problemsTrack(s).has(e.x, e.y):
		return func() { a.startDrag(s, e.y, "problemScroll") }, true
	case a.logs.visible:
		if a.logs.current == nil {
			return nil, true
		}
		a.drag = "outputSelect"
		a.logs.anchor = a.outputHit(s, e.x, e.y)
		a.logs.head = a.logs.anchor
	default:
		if i := a.problemAt(e.x, e.y); i >= 0 {
			p := &a.session.problems
			r := &p.rows[i]
			y := s.origin() + i*s.stride
			button := a.problemCopyButton(y)
			if r.item == nil {
				button = a.problemFileLayout(*r, y, a.w-a.problemsTrack(s).w).button
			}
			if button.has(e.x, e.y) {
				var out strings.Builder
				if r.item == nil {
					p.writeFile(&out, r.name)
				} else {
					writeProblem(&out, r.name, r.item)
				}
				a.copyProblems(out.String(), r)
				return nil, true
			}
			return func() { a.openProblem(i) }, true
		}
	}
	return nil, true
}

type problemSummary struct {
	files  string
	counts problemLabels
}

func (a *app) problemSummaryLayout(bar box) (problemSummary, box) {
	button := panelClose(bar)
	n, w := a.problemCounts()
	s := problemSummary{files: "in " + plural(len(a.problems.shown), "file"), counts: problemCountLabels(n, w, true)}
	available := button.x - bar.x
	filesWidth := problemCountGap + a.width(&a.small, s.files)
	countsWidth := a.problemCountsWidth(s.counts)
	if countsWidth+filesWidth > available {
		s.counts = problemCountLabels(n, w, false)
		countsWidth = a.problemCountsWidth(s.counts)
	}
	if countsWidth+filesWidth > available {
		s.files, filesWidth = "", 0
	}
	if countsWidth > available {
		return problemSummary{}, button
	}
	button.x = min(button.x, bar.x+countsWidth+filesWidth+4)
	return s, button
}

func (a *app) drawPanelToolbar(bar box, tools panelTools) {
	mid := bar.y + bar.h/2
	a.clipBand(bar, a.drawY(bar.y), a.drawY(bar.y+bar.h))
	a.fillBox(bar, a.pane)
	if a.logs.visible {
		if tools.prev.w > 0 {
			a.toolIcon(tools.prev, iconLeft, a.overTool(tools.prev), false)
			a.toolIcon(tools.next, iconRight, a.overTool(tools.next), false)
		}
		if tools.pick.w > 0 {
			a.dropdownButton(tools.pick, a.logs.current.icon, a.logs.current.label)
		}
		if tools.clear.w > 0 {
			a.toolIcon(tools.clear, iconTrash, a.overTool(tools.clear), false)
		}
	} else {
		x := a.drawProblemCounts(bar.x+problemCountGap, mid, tools.summary.counts)
		if files := tools.summary.files; files != "" {
			a.note(x, mid+4, files, a.dim)
		}
	}
	if tools.copy.w > 0 && (a.logs.visible || a.overTool(bar)) {
		a.drawProblemCopy(tools.copy, !a.problems.copiedUntil.IsZero() && a.problems.copiedRow == nil)
	}
	a.clip = a.problemsPanel()
	a.topLine(bar.x, bar.y+bar.h, bar.w, a.border)
}

func (a *app) drawProblems() {
	b := a.problemsPanel()
	if b.h == 0 {
		return
	}
	rows := a.problemRows()
	a.full()
	if !a.termVisible() {
		a.fillBox(b, a.bg)
	} else {
		a.fillBox(b, a.pane)
	}
	header := a.problemsHeader()
	a.anchorPanel(header)
	h := a.beginPanelHeader(b)
	tools := a.drawPanelTools()
	h.finishWithClose()
	a.topLine(b.x, b.y, b.w, a.border)

	if a.termVisible() {
		a.drawTerminals(b, panelTabPad)
		return
	}
	if bar := a.panelToolbar(header); bar.h > 0 {
		a.drawPanelToolbar(bar, tools)
	}
	s := a.problemsList()
	divider := a.drawY(s.top())
	s.bound()
	track := a.problemsTrack(s)
	right := a.w - track.w
	a.clipBand(box{b.x, s.top(), right - b.x, s.height}, divider, a.px(b.y+b.h))
	free := a.drag == "" && !a.popupOpen() && !a.confirming()
	if s.count == 0 {
		label := "No problems found"
		if a.logs.visible {
			label = "No output"
		}
		a.emptyPanelLabel(b.x, s.top(), right-b.x, label)
	} else {
		scroll := s.shift(a.scale)
		a.shiftY.logical += scroll.logical
		a.shiftY.physical += scroll.physical
		if a.logs.visible {
			a.drawOutput(b, s)
		} else {
			a.drawProblemRows(rows, b, s, right, free)
		}
	}
	a.shiftY = scrollShift{}
	a.full()
	if track.w > 0 {
		inset := a.px(s.arrowHeight() / 2)
		active := a.drag == "problemScroll" || free && track.has(a.mx, a.my)
		a.drawScrollbarAt(s, a.w, active, divider+inset, a.px(b.y+b.h)-inset)
	}
}

func (a *app) drawProblemRows(rows []problemRow, b box, s scrollList, right int, free bool) {
	hovered := -1
	if free {
		hovered = a.problemAt(a.mx, a.my)
	}
	current := a.currentProblem(rows)
	for i := s.index(s.top() - 1); i < s.count; i++ {
		y := s.origin() + i*s.stride
		if y >= s.top()+s.height {
			break
		}
		row := box{b.x, y, right - b.x, s.stride}
		if rows[i].item == nil {
			a.drawProblemFile(&rows[i], row, i == hovered)
		} else {
			a.drawProblem(&rows[i], row, i == current, i == hovered)
		}
	}
}

func (a *app) drawProblemCounts(x, mid int, labels problemLabels) int {
	for i, severity := range [2]int{lspbridge.Error, lspbridge.Warning} {
		if labels[i] != "" {
			color := a.diagnosticColor(severity)
			a.badge(x+7, mid, 7, problemIcon(severity), color)
			x = a.note(x+19, mid+4, labels[i], color) + problemCountGap
		}
	}
	return x
}

type problemFileLabel struct {
	base, dir           string
	left, dirX, countsX int
	button              box
}

func (a *app) problemFileLayout(r problemRow, y, right int) problemFileLabel {
	left := a.Width + 28 + tabLabel - tabIcon
	counts := a.problemCountsWidth(problemCountLabels(r.errors, r.warnings, false))
	room := max(0, right-12-problemStep-counts-14-left)
	base := a.fitName(&a.small, filepath.Base(r.name), room)
	end := left + a.width(&a.small, base)
	l := problemFileLabel{base: base, left: left, dirX: end + 8}
	if dir := filepath.Dir(r.name); dir != "." {
		if space := left + room - l.dirX; space > 30 {
			l.dir = a.fitName(&a.small, filepath.ToSlash(dir), space)
			end = l.dirX + a.width(&a.small, l.dir)
		}
	}
	l.countsX = end + 14
	if x := l.countsX + counts; x+problemStep <= right {
		l.button = box{x, y, problemStep, problemStep}
	}
	return l
}

func (a *app) drawProblemFile(r *problemRow, row box, over bool) {
	if over {
		a.fillBox(row, a.hover)
	}
	mid := row.y + row.h/2
	a.icon(foldIcon(!a.session.problems.folded[r.name]), row.x+15, mid, a.dim)
	a.fileIcon(row.x+28, mid, r.name)
	l := a.problemFileLayout(*r, row.y, row.x+row.w)
	a.note(l.left, mid+4, l.base, a.fg)
	a.note(l.dirX, mid+4, l.dir, a.dim)
	a.drawProblemCounts(l.countsX, mid, problemCountLabels(r.errors, r.warnings, false))
	if over && l.button.w > 0 {
		a.drawProblemCopy(l.button, a.session.problems.copiedRow == r)
	}
}

func (a *app) drawProblem(r *problemRow, row box, current, over bool) {
	item := r.item
	color := a.diagnosticColor(item.Severity)
	if current {
		a.fillBox(row, a.active)
		a.fill(row.x, row.y, 2, row.h, a.blue)
	} else if over {
		a.fillBox(row, a.hover)
	}
	mid := row.y + row.h/2
	if over {
		a.drawProblemCopy(a.problemCopyButton(row.y), a.session.problems.copiedRow == r)
	}
	a.badge(row.x+36, mid, 7, problemIcon(item.Severity), color)
	where := fmt.Sprintf("Ln %d", item.Range.Start.Line+1)
	right := row.x + row.w - 12
	right -= a.width(&a.small, where)
	a.note(right, mid+4, where, a.dim)
	left := row.x + 53
	room := right - 16 - left
	message := strings.Join(strings.Fields(item.Message), " ")
	origin := problemOrigin(item)
	// The message matters more than the tool that reported it.
	if w := a.width(&a.small, origin); origin != "" && w <= room/3 && a.width(&a.small, message)+w+12 <= room {
		end := a.note(left, mid+4, message, color)
		a.note(end+12, mid+4, origin, a.dim)
		return
	}
	a.note(left, mid+4, a.fitLabel(&a.small, message, max(0, room), ellipsisEnd), color)
}

func problemOrigin(item *lspbridge.Diagnostic) string {
	return strings.TrimSpace(item.Source + " " + item.Code)
}
