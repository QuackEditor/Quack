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
	"sort"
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
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err = cmd.Start(); err != nil {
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

// A file's header also takes the lower half of the empty row above it. The
// first one has the list's padding there instead.
func (a *app) overviewRise() int { return a.lh / 2 }

func (a *app) overviewText() int { // where the text of a line starts
	return a.Width + 2*(a.overview().numbers+2*overviewNumberPad) + 20
}

func (a *app) overviewList() scrollList {
	o := a.overview()
	if o.digits == 0 && o.loading == nil {
		most := 99
		for _, f := range o.files {
			for i := len(f.lines) - 1; i >= 0; i-- {
				// Numbers grow, so the last line of each side has the largest.
				most = max(most, f.lines[i].old, f.lines[i].line)
				if f.lines[i].sign == ' ' {
					break
				}
			}
		}
		o.digits = len(strconv.Itoa(most))
	}
	o.numbers = o.digits * a.width(&a.small, "0")
	cols := max(8, (a.w-a.overviewText()-scrollW-4)/max(1, a.cw))
	if o.loading == nil && o.cols != cols {
		o.layout(cols, a.Wraps)
	}
	top := a.barHeight() + revisionBar
	return scrollList{header: top, pos: &o.row, stride: a.lh, pad: a.overviewRise(), height: a.editorBottom() - a.findBarHeight() - top, count: len(o.rows), motion: &a.wheel}
}

// Lay out the rows again after a resize or a fold, keeping the line at the
// top of the page in place.
func (o *commitOverview) layout(cols int, wraps map[string]bool) {
	var top overviewSpot
	part := o.row - position(int(o.row))
	keep := len(o.rows) > 0 && int(o.row) < len(o.rows)
	if keep {
		r := o.rows[int(o.row)]
		top = overviewSpot{r.file, r.line}
	}
	o.cols, o.rows, o.heads = cols, o.rows[:0], o.heads[:0]
	o.hunks = o.hunks[:0]
	for i := range o.files {
		f := &o.files[i]
		if i > 0 {
			o.rows = append(o.rows, overviewRow{file: i, line: overviewGap})
		}
		o.heads = append(o.heads, len(o.rows))
		o.rows = append(o.rows, overviewRow{file: i, line: overviewHead})
		if f.folded {
			continue
		}
		if f.info != "" {
			o.rows = append(o.rows, overviewRow{file: i, line: overviewInfo})
		}
		kind := syntaxFor(f.name)
		rules := wrapRules{cols: cols, tab: 4, code: !kind.prose()}
		wrap, set := wraps[f.name]
		wrap = wrap || !set // like other comparisons
		for n := range f.lines {
			text := f.lines[n].text
			row := overviewRow{file: i, line: n, to: len(text)}
			if f.lines[n].sign == '@' {
				o.hunks = append(o.hunks, len(o.rows))
			}
			// A tab takes at most four cells.
			if !wrap && f.lines[n].sign != ':' || f.lines[n].sign == '@' || len(text)+3*strings.Count(text, "\t") <= cols {
				o.rows = append(o.rows, row)
				continue
			}
			b := []byte(text)
			indent := 0
			for from := 0; from < len(b); {
				row.from, row.indent = from, indent
				from += max(1, rules.cut(b[from:], indent))
				row.to = min(from, len(b))
				o.rows = append(o.rows, row)
				indent = rules.continuation(b)
			}
		}
		if f.left > 0 {
			o.rows = append(o.rows, overviewRow{file: i, line: len(f.lines)})
		}
	}
	if keep {
		o.row = position(o.find(top)) + part
	}
}

// The first row at a place, or after it when it is folded away.
func (o *commitOverview) find(at overviewSpot) int {
	return sort.Search(len(o.rows), func(i int) bool {
		return !(overviewSpot{o.rows[i].file, o.rows[i].line}).before(at)
	})
}

// The header pinned to the top belongs to the file under it. The next one
// pushes it out.
func (a *app) pinnedFile(s scrollList) (file, y int) {
	o := a.overview()
	at := func(i int) int { return s.origin() + o.heads[i]*s.stride - a.overviewRise() }
	i := sort.Search(len(o.heads), func(i int) bool { return at(i) > s.top() }) - 1
	if i < 0 {
		return -1, 0
	}
	y = s.top()
	if i+1 < len(o.heads) {
		y = min(y, at(i+1)-s.stride-a.overviewRise())
	}
	return i, y
}

// In Git Changes the next hunk or the gap before the next file pushes
// the current hunk heading up behind the pinned file header.
func (a *app) pinnedHunk(s scrollList) (row, y int) {
	if a.review == nil {
		return -1, 0
	}
	o := a.review.page
	top := s.top() + a.overviewRise() + s.stride
	at := s.index(top)
	next := sort.Search(len(o.hunks), func(i int) bool { return o.hunks[i] > at })
	if next == 0 {
		return -1, 0
	}
	row = o.hunks[next-1]
	end := len(o.rows)
	if next < len(o.hunks) {
		end = o.hunks[next]
	}
	if file := o.rows[row].file + 1; file < len(o.heads) {
		end = min(end, o.heads[file]-1)
	}
	if at >= end {
		return -1, 0
	}
	return row, min(top, s.origin()+(end-1)*s.stride)
}

// The row under the pointer. A pinned header covers the row behind it.
func (a *app) overviewAt(x, y int) (overviewRow, bool) {
	o := a.overview()
	if o == nil || o.loading != nil || x <= a.Width+splitGrab || x >= a.w-scrollW {
		return overviewRow{}, false
	}
	s := a.overviewList()
	if y < s.top() || y >= s.top()+s.height {
		return overviewRow{}, false
	}
	if file, top := a.pinnedFile(s); file >= 0 && y < top+s.stride+a.overviewRise() {
		return overviewRow{file: file, line: overviewHead}, true
	}
	if i, top := a.pinnedHunk(s); i >= 0 && y >= top && y < top+s.stride {
		return o.rows[i], true
	}
	if i := s.index(y); i >= 0 && i < len(o.rows) {
		r := o.rows[i]
		if r.line == overviewGap && y >= s.origin()+(i+1)*s.stride-a.overviewRise() {
			r.line = overviewHead
		}
		return r, true
	}
	return overviewRow{}, false
}

func (a *app) drawOverviewHead(file, y, h int, over bool) {
	f := &a.overview().files[file]
	x, w := a.Width, a.w-a.Width
	bg := a.top
	if over {
		bg = bg.mix(a.fg, 14)
	}
	a.fill(x, y, w, h, bg)
	if y > a.barHeight()+revisionBar { // the bar above has a line already
		a.topLine(x, y, w, a.border)
	}
	a.bottomLine(x, y+h, w, a.border)
	mid := y + h/2
	a.icon(foldIcon(!f.folded), x+14, mid, a.dim)
	a.fileIcon(x+28, mid, f.name)
	right := a.w - scrollW - 8
	if b, action := a.overviewStageButton(f, overviewHead, y, h); b.w > 0 {
		a.drawOverviewStage(b, action, over)
		right = b.x - 10
	}
	count := func(sign string, n int, color ink) {
		if n > 0 {
			label := sign + strconv.Itoa(n)
			right -= a.width(&a.small, label)
			a.note(right, mid+4, label, color)
			right -= 6
		}
	}
	if f.comments > 0 && right-x > 280 {
		label := plural(f.comments, "comment")
		right -= a.width(&a.small, label)
		a.note(right, mid+4, label, a.blue)
		right -= 12
	}
	count("−", f.removed, a.red)
	count("+", f.added, a.gitNew)
	badge := f.kind.badge()
	right -= a.width(&a.small, badge)
	a.note(right, mid+4, badge, a.gitColor(f.kind))
	a.patchLabel(overviewSpot{file, overviewHead}, &a.files, f.heading(), x+52, mid, mid+a.fileBaseline, max(0, right-x-62), a.fg)
}

func (a *app) drawOverviewHunk(o *commitOverview, r overviewRow, y int, over bool) {
	f := &o.files[r.file]
	at := overviewSpot{r.file, r.line}
	a.fill(a.Width, y, a.w-a.Width, a.lh, a.blue.opacity(20))
	if o.selected(at) {
		a.fill(a.Width, y, a.w-a.Width, a.lh, a.selection)
	}
	right := a.w - scrollW
	if b, action := a.overviewStageButton(f, r.line, y, a.lh); b.w > 0 {
		a.drawOverviewStage(b, action, over)
		right = b.x - 8
	}
	text, mid := a.overviewText(), y+a.lh/2
	a.patchLabel(at, &a.small, f.lines[r.line].text, text, mid, mid+4, max(0, right-text), a.dim)
}

const reviewMergeLabel = "Review Merge…"

func (a *app) overviewMergeButton(o *commitOverview) box {
	if o.reviewMerge == nil {
		return box{}
	}
	b := a.revisionClose()
	width := a.width(&a.small, reviewMergeLabel) + 18
	if b.x-a.Width < width+90 {
		width = panelHeaderHeight
	}
	if b.x-a.Width < width+8 {
		return box{}
	}
	b.x, b.w = b.x-width, width
	return b
}

func (a *app) drawOverview(o *commitOverview) {
	s := a.overviewList()
	x, w := a.Width, a.w-a.Width
	heading := a.beginPanelHeader(a.comparisonHeader())
	mid := heading.mid
	right := a.revisionClose().x
	if b := a.overviewMergeButton(o); b.w > 0 {
		right = b.x
		if b.w == panelHeaderHeight {
			a.toolIcon(b, iconMerge, a.overTool(b), false)
		} else {
			a.toolButton(b, reviewMergeLabel, false, a.overTool(b))
		}
	}
	room := max(0, min(w/2, right-x-revisionInset-8))
	at := a.revisionTitle(a.Width+revisionInset, mid+4, a.fitName(&a.small, o.title, room)) + 12
	label := changedFilesLabel(o.count)
	if at+a.width(&a.small, label) < right-90 {
		at = a.note(at, mid+4, label, a.fg) + 12
		if o.added > 0 {
			at = a.note(at, mid+4, "+"+strconv.Itoa(o.added), a.gitNew) + 6
		}
		if o.removed > 0 {
			a.note(at, mid+4, "−"+strconv.Itoa(o.removed), a.red)
		}
	}
	heading.finishWithClose()
	if o.loading != nil {
		if v := a.inspection(); (v == nil || v.labelAt.IsZero()) && (a.review == nil || a.review.labelAt.IsZero()) {
			a.drawEditorLoading()
		}
		return
	}
	if o.note == noChangesLabel {
		a.emptyPanelLabel(x, s.top(), w, o.note)
		return
	}
	if o.note != "" {
		a.note(x+18, s.top()+26, a.fitName(&a.small, o.note, w-36), a.dim)
		return
	}
	s.bound()
	over, hovering := overviewRow{}, false
	if a.drag == "" && !a.popupOpen() && !a.confirming() {
		over, hovering = a.overviewAt(a.mx, a.my)
	}
	hovered := func(file int) bool { return hovering && over.line == overviewHead && over.file == file }
	pane := box{x, s.top(), w, s.height}
	a.clip = pane
	a.shiftY = s.shift(a.scale)
	number := func(right, y, n int, color ink) {
		if n > 0 {
			num := strconv.Itoa(n)
			a.noteRight(right, y, num, color)
		}
	}
	text := a.overviewText()
	pinned, pinY := a.pinnedHunk(s)
	for i := s.index(s.top() - 1); i < len(o.rows); i++ {
		y := s.origin() + i*s.stride
		if y-a.overviewRise() >= s.top()+s.height {
			break
		}
		r := o.rows[i]
		f := &o.files[r.file]
		note := y + a.lh/2 + 4
		switch {
		case r.line == overviewHead:
			a.drawOverviewHead(r.file, y-a.overviewRise(), s.stride+a.overviewRise(), hovered(r.file))
			continue
		case r.line == overviewInfo:
			a.note(x+28, note, f.info, a.dim)
			continue
		case r.line == len(f.lines) && f.left > 0:
			a.note(text, note, fmt.Sprintf("%d more lines · open the file to see them", f.left), a.dim)
			continue
		case r.line == overviewGap || r.line >= len(f.lines):
			continue
		}
		line := &f.lines[r.line]
		selected := o.selected(overviewSpot{r.file, r.line})
		if line.sign == '@' {
			if i != pinned {
				a.drawOverviewHunk(o, r, y, hovering && over == r)
			}
			continue
		}
		if line.sign == ':' {
			a.fill(x, y, w, s.stride, a.blue.opacity(19))
			a.fill(text-12, y, 2, s.stride, a.blue)
			if r.from == 0 {
				a.note(x+overviewNumberPad, note, "Review", a.blue)
			}
			if selected {
				a.fill(x, y, w, s.stride, a.selection)
			}
			a.clip.x, a.clip.w = text, max(0, a.w-text-scrollW)
			a.patchText(overviewSpot{r.file, r.line}, false, []byte(line.text), r.from, r.to, text, text, y, 4, plainCode)
			a.clip = pane
			continue
		}
		color := a.dim
		switch line.sign {
		case '-':
			color = a.red
		case '+':
			color = a.gitNew
		}
		if line.sign != ' ' {
			a.fill(x, y, w, s.stride, color.opacity(32))
		}
		if selected {
			a.fill(x, y, w, s.stride, a.selection)
		}
		if r.from == 0 {
			number(x+overviewNumberPad+o.numbers, note, line.old, color)
			number(x+3*overviewNumberPad+2*o.numbers, note, line.line, color)
			if line.sign != ' ' {
				a.note(text-14, note, string(line.sign), color)
			}
		}
		left := text + r.indent*a.cw
		a.clip.x, a.clip.w = left, max(0, a.w-left-scrollW)
		a.patchText(overviewSpot{r.file, r.line}, false, []byte(line.text), r.from, r.to, left, left, y, 4, syntaxFor(f.name))
		a.clip = pane
	}
	a.shiftY = scrollShift{}
	if pinned >= 0 {
		r := o.rows[pinned]
		a.fill(x, pinY, w, s.stride, a.bg)
		a.drawOverviewHunk(o, r, pinY, hovering && over == r)
	}
	if file, y := a.pinnedFile(s); file >= 0 {
		a.drawOverviewHead(file, y, s.stride+a.overviewRise(), hovered(file))
	}
	a.drawScrollbar(s, a.w, a.drag == "overviewScroll" || a.mx >= a.w-scrollW)
	a.full()
}

func (o *commitOverview) selected(at overviewSpot) bool {
	lo, hi := o.anchor, o.head
	if hi.before(lo) {
		lo, hi = hi, lo
	}
	return o.picked && !at.before(lo) && !hi.before(at)
}

func (o *commitOverview) selection() string {
	var text strings.Builder
	for i := range o.files {
		f := &o.files[i]
		if f.folded {
			continue
		}
		for n, line := range f.lines {
			if line.sign != '@' && line.sign != ':' && o.selected(overviewSpot{i, n}) {
				text.WriteString(line.text)
				text.WriteByte('\n')
			}
		}
	}
	return text.String()
}

func (a *app) foldOverview(o *commitOverview, file int) {
	a.stopScroll()
	o.files[file].folded = !o.files[file].folded
	o.layout(o.cols, a.Wraps)
	// The header may have been pinned over its lines.
	o.row = min(o.row, position(o.heads[file]))
	a.paint = true
}

// Open a file from its header, or from a line at that line.
func (a *app) openOverview(o *commitOverview, r overviewRow) {
	if o.external {
		if r.line == overviewHead {
			a.foldOverview(o, r.file)
		}
		return
	}
	f := &o.files[r.file]
	line := 0
	if r.line >= 0 && len(f.lines) > 0 {
		// A removed line has no number of its own in the new version.
		for n := min(r.line, len(f.lines)-1); n < len(f.lines) && line == 0; n++ {
			line = f.lines[n].line
		}
	}
	if a.review != nil {
		a.openChangeFromOverview(f.name, line)
		return
	}
	if a.inspection() == nil {
		a.openKept(a.current())
	}
	v := a.inspection()
	i := sort.SearchStrings(v.paths, f.name)
	if i >= len(v.paths) || v.paths[i] != f.name {
		return
	}
	v.line = line
	a.inspectFile(v, i)
}

func (a *app) overviewMouse(e event) bool {
	o := a.overview()
	if o == nil || a.drag != "" && a.drag != "overviewSelect" || e.kind == evWheel {
		return false
	}
	if a.drag == "overviewSelect" {
		if e.kind == evUp {
			a.drag = ""
		} else if e.kind == evMouse && len(o.rows) > 0 {
			s := a.overviewList()
			i := clamp(s.index(e.y), 0, len(o.rows)-1)
			o.head = overviewSpot{o.rows[i].file, o.rows[i].line}
			a.revealRow(s, i, 0)
			a.paint = true
		}
		return true
	}
	if e.x <= a.Width+splitGrab || e.y < a.barHeight() || e.y >= a.editorBottom() || a.problemsHandle().has(e.x, e.y) {
		return false
	}
	r, ok := a.overviewAt(e.x, e.y)
	stage := ok && a.overviewStageAt(o, r, e.x, e.y)
	review := a.overviewMergeButton(o).has(e.x, e.y)
	if e.kind == evMouse {
		if a.win != nil {
			icon := cursorArrow
			if review || stage || ok && r.line == overviewHead || a.revisionClose().has(e.x, e.y) {
				icon = cursorHand
			}
			a.win.pointer(icon)
		}
		a.paint = true
		return true
	}
	if e.kind != evDown {
		return false
	}
	a.focus, a.paint = "code", true
	if e.button != 1 {
		return true
	}
	s := a.overviewList()
	switch {
	case a.revisionClose().has(e.x, e.y):
		a.closePreview()
	case review:
		o.reviewMerge(a)
	case o.busy():
		return true
	case e.x >= a.w-scrollW && e.y >= s.top():
		a.startDrag(s, e.y, "overviewScroll")
	case !ok:
		o.picked = false
	case stage:
		// The next file or hunk can move under a second click.
		if e.clicks < 2 {
			a.stageOverview(&o.files[r.file], r.line)
		}
	case r.line == overviewHead:
		if e.x < a.Width+28 {
			a.foldOverview(o, r.file)
		} else {
			a.openOverview(o, r)
		}
	case e.clicks == 2:
		a.openOverview(o, r)
	default:
		at := overviewSpot{r.file, r.line}
		if !e.shift || !o.picked {
			o.anchor = at
		}
		o.head, o.picked = at, true
		a.drag = "overviewSelect"
	}
	return true
}

func (a *app) overviewKey(e event) bool {
	o := a.overview()
	if o == nil || o.loading != nil || len(o.rows) == 0 || e.alt {
		return false
	}
	s := a.overviewList()
	if a.focus == "tree" && !e.ctrl {
		// The sidebar keeps the arrows for its files.
		if e.key != "PageUp" && e.key != "PageDown" && e.key != "Home" && e.key != "End" && e.key != "F7" {
			return false
		}
	} else if a.focus != "code" {
		return false
	}
	switch {
	case e.ctrl && !e.shift && e.key == "C" && o.picked:
		if text := o.selection(); text != "" && !copyText(text) {
			a.copyFailed("the text")
		}
	case e.ctrl && !e.shift && e.key == "A":
		o.anchor, o.head, o.picked = overviewSpot{}, overviewSpot{len(o.files), 0}, true
	case e.key == "F7":
		a.stepOverview(e.shift)
	default:
		if !a.scrollPageKey(e, s, 2) {
			return false
		}
	}
	a.paint = true
	return true
}

// Bring the next chunk under the pinned header.
func (a *app) stepOverview(reverse bool) {
	o, s := a.overview(), a.overviewList()
	at := int(s.destination())/s.stride + 1
	step := 1
	if reverse {
		step = -1
	}
	for i := at + step; i >= 0 && i < len(o.rows); i += step {
		r := o.rows[i]
		if r.line >= 0 && r.line < len(o.files[r.file].lines) && o.files[r.file].lines[r.line].sign == '@' {
			a.scrollTo(s, float64((i-1)*s.stride))
			return
		}
	}
}

func overviewTitle(label string) string { return "Changes (" + label + ")" }

// The overview of the open commit has a tab of its own beside the file open
// from it, unless a kept tab holds it already.
func (a *app) overviewName() string {
	v := a.inspection()
	if v == nil || !v.overviewOpen() || a.keptOverview(v.ref) >= 0 {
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

// Leaving the commit for another tab keeps what was open from it. Both tabs
// stay temporary until they are kept or another commit takes their place.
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
	if v.overviewOpen() && a.keptOverview(v.ref) < 0 {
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
		t.diff.page.release(true)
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
	a.dropStashed(func(t *tab) bool { return !t.diff.ref.same(ref) })
	a.beginInspection(path, line, ref)
}

// Select the overview while a file is open from the commit, which stays.
func (a *app) returnToOverview(v *commitInspector) {
	if v.overview == nil {
		a.showOverview(v)
	}
	a.stashCommit()
	if i := a.keptOverview(v.ref); i >= 0 {
		a.switchTab(i)
		return
	}
	a.closeInspectedFile(v)
}
