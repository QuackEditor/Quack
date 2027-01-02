package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Every change of a commit or Git Changes section on one page. A single
// Git process prints the whole tracked patch, however many files it touches.
const (
	overviewFileLines = 3000   // open a longer file to see the rest
	overviewLines     = 200000 // in total
	overviewText      = 2000   // bytes of a line, for minified files
)

type overviewLine struct {
	sign      byte // ' ', '+', '-', '@' for a hunk or ':' for a review note
	old, line int  // from one, zero on the other side's lines
	text      string
}

type overviewFile struct {
	stagedFile
	name           string
	disk           os.FileInfo // untracked contents shown in Git Changes
	lines          []overviewLine
	added, removed int
	comments       int
	left           int    // changed or context lines beyond the limits
	info           string // instead of lines
	folded         bool
}

// A screen row. Lines count from zero, the others are fixed parts of a file.
type overviewRow struct {
	file, line int
	from, to   int // the part of a wrapped line
	indent     int
}

const (
	overviewGap = -3 + iota
	overviewInfo
	overviewHead
)

// Where a line is on the page, whatever is folded or wrapped.
type overviewSpot struct{ file, line int }

func (s overviewSpot) before(o overviewSpot) bool {
	return s.file < o.file || s.file == o.file && s.line < o.line
}

type overviewResult struct {
	files []overviewFile
	err   error
}

type commitOverview struct {
	reviewMerge    func(*app)
	external       bool // read-only patch independent of the window’s local Git inspector
	title          string
	count          int
	kept           bool // held by a tab
	files          []overviewFile
	added, removed int
	note           string
	loading        chan overviewResult
	cancel         context.CancelFunc
	row            position
	rows           []overviewRow
	heads          []int // the row of each file's header
	hunks          []int // rows of @@ headings
	cols           int   // text cells in a row
	digits         int   // in the largest line number
	numbers        int   // the width of a line number
	picked         bool
	anchor, head   overviewSpot
}

func (o *commitOverview) busy() bool { return o != nil && o.loading != nil }

// Stop loading once nothing shows the page anymore.
func (o *commitOverview) release(tab bool) {
	if o != nil && (tab || !o.kept) {
		o.kept = false
		o.cancel()
	}
}

func (c *commitDetails) readOverview(ctx context.Context, root string) ([]overviewFile, error) {
	if len(c.ids) == 0 {
		return c.compareBlobs(ctx, root)
	}
	return overviewPatch(ctx, root, diffTree(), c.ids...)
}

func overviewPatch(ctx context.Context, root string, args []string, ids ...string) ([]overviewFile, error) {
	args = append(args, "--raw", "-z", "--patch", "--unified=3", "--inter-hunk-context=0", "--no-textconv", "--no-color", "--submodule=short")
	args = append(args, ids...)
	cmd := gitCommand(ctx, root, append(args, "--")...)
	out, err := startOutput(cmd)
	if err != nil {
		return nil, err
	}
	files, err := readPatch(out)
	if err != nil {
		cmd.Process.Kill()
		cmd.Wait()
		return nil, err
	}
	return files, cmd.Wait()
}

// Two versions of a file that have no commit in common.
func (c *commitDetails) compareBlobs(ctx context.Context, root string) (files []overviewFile, err error) {
	for _, name := range c.paths {
		f := overviewFile{name: name, stagedFile: c.files[name]}
		d, err := stagedDelta(ctx, root, f.stagedFile)
		if err != nil {
			if ctx.Err() != nil {
				return nil, err
			}
			f.info = strings.Split(err.Error(), " · ")[0]
			files = append(files, f)
			continue
		}
		data := makeReview(d)
		f.info = data.info
		shift := 0 // from a line's new number to its old one
		start := true
		for _, line := range data.lines {
			if line.sign == '@' {
				start = true
				continue
			}
			row := overviewLine{sign: line.sign, text: overviewCut([]byte(line.text))}
			switch line.sign {
			case '+':
				row.line = line.line + 1
				shift--
			case '-':
				row.old = line.line + 1
				shift++
			default:
				row.line, row.old = line.line+1, line.line+1+shift
			}
			if start {
				f.lines = append(f.lines, overviewLine{sign: '@', text: fmt.Sprintf("@@ line %d @@", line.line+1)})
				start = false
			}
			f.add(row, false)
		}
		files = append(files, f)
	}
	return files, nil
}

func (f *overviewFile) add(line overviewLine, full bool) {
	switch line.sign {
	case '+':
		f.added++
	case '-':
		f.removed++
	}
	if full || len(f.lines) >= overviewFileLines {
		f.left++
		return
	}
	f.lines = append(f.lines, line)
}

func overviewCut(b []byte) string {
	if n := len(b); n > 0 && b[n-1] == '\r' {
		b = b[:n-1]
	}
	if len(b) <= overviewText {
		return string(b)
	}
	n := overviewText
	for n > overviewText-utf8.UTFMax && !utf8.RuneStart(b[n]) {
		n--
	}
	return string(b[:n]) + "…"
}

// Git lists the files first, with exact names, then prints their patches in
// the same order. A changed file type takes two patches.
func readPatch(in io.Reader) ([]overviewFile, error) {
	r := gitReader{Reader: bufio.NewReaderSize(in, 64<<10)}
	invalid := errors.New("Invalid Git patch")
	var files []overviewFile
	var patches []int // the file each patch belongs to
	for {
		record := r.field()
		if record == "" && (r.err == io.EOF || r.err == nil) {
			break
		}
		change, name, code := r.change(record)
		if r.err != nil {
			return nil, invalid
		}
		f := overviewFile{stagedFile: change, name: filepath.FromSlash(name)}
		patches = append(patches, len(files))
		if code == 'T' {
			patches = append(patches, len(files))
		}
		files = append(files, f)
	}
	var f *overviewFile
	total, patch := 0, 0
	old, line, oldLeft, left := 0, 0, 0, 0
	for {
		b, err := r.ReadSlice('\n')
		text := b
		if err == bufio.ErrBufferFull {
			text = append([]byte(nil), b[:overviewText+3]...) // the sign, a CR and one more to show it was cut
			for err == bufio.ErrBufferFull {
				_, err = r.ReadSlice('\n')
			}
		} else if n := len(text); n > 0 && text[n-1] == '\n' {
			text = text[:n-1]
		}
		if err != nil && err != io.EOF {
			return nil, err
		}
		if err == io.EOF && len(b) == 0 {
			break
		}
		if f != nil && (oldLeft > 0 || left > 0) {
			// Counting is the only way to tell text from headers.
			row := overviewLine{sign: ' '}
			if len(text) > 0 {
				row.sign, row.text = text[0], overviewCut(text[1:])
			}
			switch row.sign {
			case '+':
				row.line = line
				line, left = line+1, left-1
			case '-':
				row.old = old
				old, oldLeft = old+1, oldLeft-1
			case ' ':
				row.old, row.line = old, line
				old, line, oldLeft, left = old+1, line+1, oldLeft-1, left-1
			case '\\':
				continue // no newline at the end of the file
			default:
				return nil, invalid
			}
			f.add(row, total >= overviewLines)
			total++
			continue
		}
		s := string(text)
		switch {
		case strings.HasPrefix(s, "diff --git "):
			if patch >= len(patches) {
				return nil, invalid
			}
			f = &files[patches[patch]]
			patch++
		case f == nil:
			return nil, invalid
		case strings.HasPrefix(s, "index ") && f.kind != gitDeleted && strings.Trim(f.after, "0") == "":
			// For a working file --raw gives zeros. The patch has its actual ID.
			_, ids, ok := strings.Cut(s, "..")
			if ok {
				f.after, _, _ = strings.Cut(ids, " ")
			}
		case strings.HasPrefix(s, "@@ "):
			var ok bool
			if old, oldLeft, line, left, ok = chunkRange(s); !ok {
				return nil, invalid
			}
			if total < overviewLines && len(f.lines) < overviewFileLines {
				f.lines = append(f.lines, overviewLine{sign: '@', text: overviewCut(text)})
			}
		case strings.HasPrefix(s, "Binary files "):
			f.info = "Binary file"
		}
	}
	for i := range files {
		f := &files[i]
		if len(f.lines) > 0 || f.info != "" {
			continue
		}
		switch {
		case f.left > 0: // the note about the rest says enough
		case f.from != "" && f.before == f.after:
			f.info = "Renamed without changes"
			if f.kind == gitCopied {
				f.info = "Copied without changes"
			}
		case f.oldMode != f.mode && f.before == f.after:
			f.info = "Mode changed · " + f.oldMode + " → " + f.mode
		case f.kind == gitAdded || f.kind == gitDeleted:
			f.info = "Empty file"
		default:
			f.info = "No text diff available"
		}
	}
	return files, nil
}

// Read "@@ -old,count +new,count @@ …". A count of one is left out.
func chunkRange(s string) (old, oldCount, line, count int, ok bool) {
	fields := strings.Fields(s)
	if len(fields) < 4 {
		return
	}
	side := func(s string, sign byte) (int, int, bool) {
		if s == "" || s[0] != sign {
			return 0, 0, false
		}
		at, n, many := strings.Cut(s[1:], ",")
		start, err := strconv.Atoi(at)
		size := 1
		if many && err == nil {
			size, err = strconv.Atoi(n)
		}
		return start, size, err == nil && start >= 0 && size >= 0
	}
	old, oldCount, ok = side(fields[1], '-')
	if ok {
		line, count, ok = side(fields[2], '+')
	}
	return
}

// The overview on screen, if any.
func (a *app) overview() *commitOverview {
	if a.session == nil || a.revision != nil {
		return nil
	}
	if a.review != nil {
		return a.review.page
	}
	if v := a.inspection(); v != nil {
		if v.selected >= 0 || v.restoring != nil {
			return nil
		}
		return v.overview
	}
	// A kept tab shows its page without the commit too.
	if t := a.current(); t != nil && t.diff != nil {
		return t.diff.page
	}
	return nil
}

// Show the commit as a whole. It loads once and keeps its place while files
// are open.
func (a *app) showOverview(v *commitInspector) {
	v.note, v.labelAt = "", time.Time{}
	if len(v.paths) == 0 {
		return
	}
	if i := a.keptOverview(v.ref); i >= 0 {
		d := a.Tabs[i].diff
		if d.page != nil {
			v.overview = d.page
		}
		defer func() {
			v.overview.kept = true
			d.page, d.details = v.overview, v.commitDetails
			if i != a.Active {
				a.selectKept(i)
			}
		}()
	}
	if v.overview != nil {
		return
	}
	details := v.commitDetails
	v.overview = loadOverview(a.root, v.left+" → "+v.right, len(v.paths), details.readOverview)
	v.overview.row, v.scroll = v.scroll, 0
	v.labelAt = gitProgressDeadline()
	a.hold.wait(v.labelAt)
}

func loadOverview(root, title string, count int, read func(context.Context, string) ([]overviewFile, error)) *commitOverview {
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	ch := make(chan overviewResult, 1)
	go func() {
		defer cancel()
		files, err := read(ctx, root)
		ch <- overviewResult{files, err}
	}()
	return &commitOverview{title: title, count: count, loading: ch, cancel: cancel}
}

const noChangesLabel = "No changes"

func (a *app) pollOverview(o *commitOverview) {
	if !o.busy() {
		return
	}
	select {
	case r := <-o.loading:
		o.loading, o.files = nil, r.files
		if r.err == nil {
			o.count = len(o.files)
			if o.count == 0 {
				o.note = noChangesLabel
			}
		} else {
			o.note = "Could not read the changes · " + strings.Join(strings.Fields(r.err.Error()), " ")
		}
		for i := range o.files {
			o.added += o.files[i].added
			o.removed += o.files[i].removed
		}
		a.paint = true
	default:
	}
}

const overviewNumberPad = 8

func overviewTitle(label string) string { return "Changes (" + label + ")" }

// The temporary overview gives up its slot when a file is selected.
func (a *app) overviewName() string {
	v := a.inspection()
	if v == nil || v.selected >= 0 || !v.overviewOpen() || a.keptOverview(v.ref) >= 0 {
		return ""
	}
	if v.id == "" && v.ref.Range == nil && v.ref.From == "" && v.ref.ID != "" {
		return overviewTitle(v.ref.ID[:min(7, len(v.ref.ID))]) // still loading
	}
	if v.left == "" && v.right == "" && v.id == "" {
		return "Changes"
	}
	label, _ := v.diffLabel()
	return overviewTitle(label)
}

// A commit opened for one of its files has no overview until it is asked for.
func (v *commitInspector) overviewOpen() bool {
	return v.overview != nil || v.selected < 0 && v.path == ""
}

func (a *app) overviewSelected() bool {
	if a.review != nil {
		return a.review.page != nil
	}
	v := a.inspection()
	return v != nil && v.selected < 0 && !a.showingKept()
}

func (a *app) overOverviewTab(x, y int) bool {
	return a.tabRow.profile.contains(a.overviewTab, x, y) && !a.tabRow.profile.contains(a.guest, x, y)
}

func (a *app) drawOverviewTab() {
	b := a.overviewTab
	if b.w == 0 {
		return
	}
	on := a.overviewSelected()
	over := !a.popupOpen() && !a.confirming() && a.drag == "" && a.overOverviewTab(a.mx, a.my)
	clip := a.clip
	a.clip = b
	text := a.tabFace(a.tabRow.profile, b, a.bg, tabLook{selected: on, hover: over})
	b = a.tabRow.profile.content(b)
	mid := b.y + b.h/2
	a.icon(iconGitDiff, b.x+tabIcon+7, mid, text)
	close := tabArea{box: b}.closeBox()
	if close.w == 0 {
		a.clip = clip
		return
	}
	if on || over {
		a.closeButton(close, over && a.overTool(close))
	}
	x := b.x + tabLabel
	a.label(&a.italic, x, mid+a.fileBaseline, a.fitName(&a.italic, a.overviewName(), close.x-x), text)
	a.clip = clip
}

func (a *app) overviewPress(e event) {
	v := a.inspection()
	switch {
	case e.button == 2 || e.button == 1 && a.tabClose(a.overviewTab).has(e.x, e.y):
		if v != nil {
			a.leaveInspection()
		}
	case e.button == 1:
		if v != nil && !a.overviewSelected() {
			a.returnToOverview(v)
		}
		a.focus = "code"
		if v != nil && e.clicks == 2 {
			a.keepDiff()
		}
	}
}

func (a *app) keptOverview(ref commitRef) int {
	if a.session == nil {
		return -1
	}
	return slices.IndexFunc(a.Tabs, func(t *tab) bool { return t.diff.whole() && t.diff.ref.same(ref) })
}

// Turn the overview into a tab that stays while another commit opens.
func (a *app) keepOverview(v *commitInspector) {
	o := a.overview()
	if o == nil || v.ref.ID == "" {
		return
	}
	defer a.remember(a.location())
	label, commit := v.diffLabel()
	o.kept, v.keep = true, false
	a.Tabs = append(a.Tabs, &tab{Name: overviewTitle(label), Untitled: true, diff: &keptDiff{label: label, commit: commit, details: v.commitDetails, ref: v.ref, page: o}})
	a.overviewTab = box{}
	a.selectKept(len(a.Tabs) - 1)
	a.checkpointSoon()
}

// The second click on a commit in the log keeps the overview the first one
// opened, or will once the commit has loaded.
func (a *app) keepCommit(id string) {
	v := a.inspection()
	if v == nil || v.ref.ID != id {
		return
	}
	if v.loading != nil {
		v.keep = true
	} else {
		a.keepDiff()
	}
}

// Selecting a kept overview opens its commit in the sidebar.
func (a *app) openKeptOverview(t *tab) {
	d, v := t.diff, a.inspection()
	if v == nil || !v.shows(d) {
		full := a.sidebarHistory()
		if d.page == nil {
			a.beginInspection("", 0, d.ref)
			v = a.inspection()
			v.idle, v.scroll, v.restoring = true, d.row, t
			a.focus = "code"
			return
		}
		v = &commitInspector{commitDetails: d.details, ref: d.ref, cancel: func() {}, overview: d.page}
		a.history.inspect = v
		if full {
			a.graphMoved = true
			a.keepSelected(a.history)
		}
	}
	a.closeInspectedFile(v)
	a.focus = "code"
}

// Only the visible preview gets a tab when leaving the commit. The cached
// overview remains available for Back while a file is selected.
func (a *app) stashCommit() (name string) {
	v := a.inspection()
	if v == nil || v.ref.ID == "" || v.restoring != nil || v.id == "" && (v.ref.Range != nil || v.ref.From != "") {
		return ""
	}
	loaded := *v
	if v.id == "" {
		loaded.id, loaded.parent = v.ref.ID, v.ref.Parent
	}
	label, commit := loaded.diffLabel()
	add := func(d *keptDiff) {
		d.label, d.commit, d.details, d.ref = label, commit, v.commitDetails, v.ref
		t := &tab{Untitled: true, Preview: true, diff: d}
		t.Name = d.path + " (" + label + ")"
		if d.whole() {
			t.Name = overviewTitle(label)
		}
		for _, other := range a.Tabs {
			t.Used = max(t.Used, other.Used+1)
		}
		a.Tabs = append(a.Tabs, t)
		name = t.Name
	}
	path := a.guestFile()
	if v.selected < 0 && v.overviewOpen() && a.keptOverview(v.ref) < 0 {
		if v.overview != nil {
			v.overview.kept = true
		}
		add(&keptDiff{page: v.overview, row: v.scroll})
	}
	if path != "" && a.keptTab(v, path) < 0 {
		add(&keptDiff{path: strings.Clone(path), revisionPreview: a.revision, row: v.scroll})
	}
	if name != "" {
		// They take over from the tabs after the strip in a single frame.
		a.guest, a.overviewTab, a.tabRow.guest = box{}, box{}, closingGuest{}
		a.tabRow.swapPreview = true
	}
	return name
}

// Close temporary tabs of commits without selecting another one on screen.
func (a *app) dropStashed(drop func(*tab) bool) {
	active, at := a.current(), a.Active
	var tabs []*tab
	for _, t := range a.Tabs {
		if t.diff == nil || t.diff.merge || t.diff.changes != nil || !t.Preview || t.Pinned || !drop(t) {
			tabs = append(tabs, t)
			continue
		}
		a.forgetUntitled(t)
		if v := a.inspection(); v != nil && v.overview != nil && v.overview == t.diff.page {
			// The inspector still owns the page, including any pending load.
			v.overview.kept = false
		} else {
			t.diff.page.release(true)
		}
		if p := t.diff.revisionPreview; p != nil && a.revision == p {
			a.closeRevision()
		}
	}
	if len(tabs) == len(a.Tabs) {
		return
	}
	a.Tabs, a.tabRow.swapPreview, a.paint = tabs, true, true
	if a.Active = slices.Index(tabs, active); a.Active < 0 {
		a.Active = max(0, a.lastUsed(nil, at))
		if t := a.current(); t != nil && t.diff == nil {
			a.loadTab(t)
			a.bindEditor()
		}
	}
	a.checkpointSoon()
}

// Open another commit in place of the temporary one.
func (a *app) replaceInspection(path string, line int, ref commitRef) {
	a.dropStashed(func(t *tab) bool { return !t.diff.ref.same(ref) || t.diff.path != path })
	a.beginInspection(path, line, ref)
}

// Returning to the overview replaces the file preview in the same slot.
func (a *app) returnToOverview(v *commitInspector) {
	a.dropStashed(func(t *tab) bool { return !t.diff.whole() })
	a.closeInspectedFile(v)
	a.stashCommit()
	if i := a.keptOverview(v.ref); i >= 0 {
		a.selectKept(i)
	}
}
