package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Only the latest save can represent the editable file. Check its bytes on
// the history worker because another tool or a checkout may have changed it.
func loadTimeline(ctx context.Context, root string, remote *sshProject, dir, name string) ([]historyCommit, error) {
	if dir == "" {
		return nil, nil
	}
	files := filepath.Dir(dir)
	lock, err := lockTimeline(files)
	if err != nil {
		return nil, err
	}
	if err = importTimeline(files, timelineFull(root, name)); err != nil {
		lock.Close()
		return nil, err
	}
	rows, err := localTimeline(dir, name)
	lock.Close()
	for i := range rows {
		if rows[i].file.event != "" {
			continue
		}
		if err == nil && !rows[i].file.original && matchesSavedFile(ctx, root, remote, rows[i].file) {
			rows[i].file.current = true
			rows[i].subject = "Current"
		}
		break
	}
	return rows, err
}

func matchesSavedFile(ctx context.Context, root string, remote *sshProject, f *fileVersion) bool {
	saved, err := readSnapshot(f.blob)
	if err != nil {
		return false
	}
	if remote != nil {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		var b bytes.Buffer
		_, err := remote.receive(ctx, f.path, int64(len(saved)), &b)
		return err == nil && bytes.Equal(saved, b.Bytes())
	}
	path := filepath.Join(root, f.path)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(saved)) {
		return false
	}
	file, err := os.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, info.Size()+1))
	return err == nil && bytes.Equal(saved, data)
}

func localTimeline(dir, name string) ([]historyCommit, error) {
	list, err := timelineEntries(dir, true)
	var rows []historyCommit
	var previous snapshot
	var prior string
	deleted := false
	for _, v := range list {
		if v.event != "" {
			if previous.path == "" {
				continue
			}
			f := &fileVersion{local: true, event: v.event, path: name, before: previous.path, blob: previous.path, plus: -1}
			title := "Deleted"
			switch v.event {
			case timelineDelete:
				f.plus, f.minus = 0, previous.lines
				deleted = true
			case timelineRename:
				label, err := os.ReadFile(v.path)
				if err != nil || len(label) == 0 {
					continue
				}
				title = "Renamed · " + string(label)
			case timelineRestore:
				title = "Restored"
				// Older recovery markers had no detail. A preceding
				// deletion still identifies the empty baseline.
				detail, _ := os.ReadFile(v.path)
				if string(detail) == "recovery" || len(detail) == 0 && deleted {
					f.before, f.plus = "", previous.lines
				} else if prior != "" {
					// Restore and Save rewrote an existing file.
					f.before, f.plus, f.minus = prior, previous.added, previous.removed
				}
				deleted = false
			}
			id := fmt.Sprintf("%s-%d", v.event[1:], v.when)
			rows = append(rows, historyCommit{file: f, id: id, subject: title, when: v.when / 1e9})
			continue
		}
		f := &fileVersion{local: true, path: name, blob: v.path, before: previous.path, plus: v.added, minus: v.removed}
		if previous.path == "" {
			// A first capture (including a Trash backup) has no local
			// predecessor. Its size isn't a count of edited lines.
			f.plus, f.minus = -1, -1
		}
		label := "Saved"
		if v.original != 0 && previous.path == "" {
			f.original = true
			label = "Original version"
		}
		prior, previous = previous.path, v
		rows = append(rows, historyCommit{file: f, id: fmt.Sprintf("save-%d", v.when), subject: label, when: v.when / 1e9})
	}
	slices.Reverse(rows)
	return rows, err
}

func (h *gitHistory) filterTimeline() {
	id := ""
	if h.selected >= 0 && h.selected < len(h.rows) {
		id = h.rows[h.selected].id
	}
	h.rows = h.rows[:0]
	h.selected = -1
	for _, c := range h.timelineRows {
		if c.file == h.originalBase && h.originalIdentical {
			continue
		}
		if c.file.local && h.hideLocal || !c.file.local && h.hideGit {
			continue
		}
		h.rows = append(h.rows, c)
	}
	slices.SortStableFunc(h.rows, func(a, b historyCommit) int {
		// Current opens the live document. Its snapshot may predate
		// more recent events and commits.
		if a.file.current != b.file.current {
			if a.file.current {
				return -1
			}
			return 1
		}
		if a.when > b.when {
			return -1
		}
		if a.when < b.when {
			return 1
		}
		return 0
	})
	if id != "" {
		h.selected = slices.IndexFunc(h.rows, func(c historyCommit) bool { return c.id == id })
	}
	h.total = len(h.rows)
	h.layoutTimeline(time.Now())
}

func (a *app) pollTimeline() {
	if a.session == nil {
		return
	}
	w := a.timeline
	if w != nil && w.failed.Swap(false) {
		a.notify(iconWarning, "Could not update local history")
	}
	h := a.history
	if h != nil && h.file != "" && h.localResult == nil && !h.loading && h.inspect == nil && a.treeMenu == nil &&
		(w != nil && w.changed.Swap(false) || h.localRefresh) {
		h.localRefresh = false
		// Reload just the local rows without disturbing a draft comparison.
		dir, name := a.timelineDir(h.file), h.file
		root, rel, remote, e := a.fileTarget(name)
		if e != nil || !a.prefs.timelineEligible(rel, remote != nil) {
			return
		}
		h.localResult = make(chan historyBatch, 1)
		result := h.localResult
		go func() {
			rows, err := loadTimeline(context.Background(), root, remote, dir, rel)
			for _, row := range rows {
				row.file.path = name
			}
			result <- historyBatch{rows: rows, err: err}
			postWake()
		}()
	}
	if h != nil && h.localResult != nil {
		select {
		case b := <-h.localResult:
			h.localResult = nil
			if b.err != nil {
				a.notify(iconWarning, b.err.Error())
				return
			}
			h.timelineRows = slices.DeleteFunc(h.timelineRows, func(c historyCommit) bool { return c.file.local })
			h.timelineRows = append(b.rows, h.timelineRows...)
			a.linkOriginal(h)
			h.filterTimeline()
			a.paint = true
		default:
		}
	}
}

func (a *app) timelineFilterButton() box {
	b := a.timelineCloseButton()
	b.x -= b.w
	return b
}

func (a *app) timelineCloseButton() box {
	if a.history == nil || a.history.file == "" || a.history.inspect != nil || a.sidebarResults() != nil {
		return box{}
	}
	return a.gitHeaderButton(a.commitPane().header)
}

func (a *app) timelineMenu(e event) {
	h := a.history
	toggle := func(local bool) {
		if a.history != h {
			return
		}
		if local {
			h.hideLocal = !h.hideLocal
			if h.hideLocal {
				h.hideGit = false
			}
		} else {
			h.hideGit = !h.hideGit
			if h.hideGit {
				h.hideLocal = false
			}
		}
		h.filterTimeline()
		h.row = 0
		a.dismissCommitHint()
		a.paint = true
	}
	b := a.timelineFilterButton()
	e.y = b.y + b.h
	a.showRevisionMenu(e, checkChoice(!h.hideLocal, "Local saves", func() { toggle(true) }), checkChoice(!h.hideGit, "Git commits", func() { toggle(false) }), choice(iconGear, "Timeline settings", a.timelineSettings))
}

func (a *app) timelineSettings() {
	p := a.prefs
	number := func(label string, value *int, low, high int) menuAction {
		return choice(iconEditor, label+" · "+strconv.Itoa(*value), func() {
			a.askText(label, strconv.Itoa(*value), func(s string) {
				n, err := strconv.Atoi(strings.TrimSpace(s))
				if err != nil || n < low || n > high {
					a.message(fmt.Sprintf("Enter a number from %d to %d", low, high))
					return
				}
				*value = n
				a.applyPreferences(p)
			})
		})
	}
	a.syncMenu(choice(iconTimeline, "Timeline", nil),
		number("Versions per file", &p.TimelineVersions, 1, 100000),
		number("Maximum file size in MiB", &p.TimelineSize, 1, 32),
		number("Global limit in MiB (0 disables)", &p.TimelineBudget, 0, 1<<30),
		choice(iconFilter, "Excluded file patterns", func() {
			a.askText("Excluded patterns, separated by commas", p.TimelineExclude, func(s string) { p.TimelineExclude = s; a.applyPreferences(p) })
		}),
		checkChoice(p.TimelineSSH, "Keep local history for SSH files", func() { p.TimelineSSH = !p.TimelineSSH; a.applyPreferences(p) }))
}

func (a *app) drawTimelineRow(c *historyCommit, mid, right int) {
	f := c.file
	if f.current {
		if right > 26 {
			a.icon(iconFile, 16, mid, a.dim)
		}
		if right > 37 {
			a.note(31, mid+4, a.fitLabel(&a.small, c.subject, right-37, ellipsisEnd), a.fg)
		}
		return
	}
	stamp := time.Unix(c.when, 0)
	format := "02 Jan 15:04:05"
	if right < 290 {
		format = "02 Jan 15:04"
	}
	if stamp.Year() != time.Now().Year() {
		format = "02 Jan 06 15:04"
	}
	right = a.noteRight(right-6, mid+4, stamp.Format(format), a.dim) - 8
	if f.plus >= 0 && right > 55 {
		if f.minus > 0 {
			right = a.noteRight(right, mid+4, "−"+strconv.Itoa(f.minus), a.red) - 5
		}
		if f.plus > 0 {
			right = a.noteRight(right, mid+4, "+"+strconv.Itoa(f.plus), a.green) - 6
		}
	}
	glyph, tint, title := iconSave, a.dim, c.subject
	switch f.event {
	case timelineRename:
		glyph = iconRename
	case timelineDelete:
		glyph = iconTrash
	case timelineRestore:
		glyph = iconUndo
	default:
		if !f.local {
			glyph, tint = iconTimelineCommit, a.laneColor(c.lane)
		}
	}
	if right > 26 {
		a.icon(glyph, 16, mid, tint)
	}
	x := 31
	if !f.local && right-x >= a.width(&a.small, c.id[:7]) {
		x = a.note(x, mid+4, c.id[:7], tint) + 5
	}
	if right > x {
		at := ellipsisEnd
		if f.local {
			at = ellipsisMiddle
		}
		a.note(x, mid+4, a.fitLabel(&a.small, title, right-x, at), a.fg)
	}
}

// Keep section headings out of the selectable history and revision indexes.
type timelineLayout struct {
	display   []timelineItem
	entryRows []int
	nextDay   time.Time
}
type timelineItem struct {
	entry   int
	heading string
}

func (h *gitHistory) layoutTimeline(now time.Time) {
	h.display = h.display[:0]
	h.entryRows = h.entryRows[:0]
	y, m, d := now.Date()
	h.nextDay = time.Date(y, m, d+1, 0, 0, 0, 0, now.Location())
	// Use local calendar dates even when the time between midnights isn't 24 hours.
	day := func(t time.Time) int {
		y, m, d := t.Date()
		return int(time.Date(y, m, d, 0, 0, 0, 0, time.UTC).Unix() / 86400)
	}
	today := day(now)
	last := ""
	for i, c := range h.rows {
		label := timelineAge(today - day(time.Unix(c.when, 0).In(now.Location())))
		if label != last && (c.file == nil || !c.file.current) {
			h.display = append(h.display, timelineItem{entry: -1, heading: label})
			last = label
		}
		h.entryRows = append(h.entryRows, len(h.display))
		h.display = append(h.display, timelineItem{entry: i})
	}
}

func timelineAge(days int) string {
	switch {
	case days <= 0:
		return "Today"
	case days == 1:
		return "Yesterday"
	case days < 7:
		return strconv.Itoa(days) + " days ago"
	case days < 14:
		return "1 week ago"
	case days < 30:
		return strconv.Itoa(days/7) + " weeks ago"
	case days < 60:
		return "1 month ago"
	default:
		return strconv.Itoa(days/30) + " months ago"
	}
}

type originalComparison struct {
	plus, minus int
	identical   bool
}

// Resolve the original from the unfiltered history. The stored snapshot is
// independent of Git, so its on-disk counts assume an empty baseline.
func (a *app) linkOriginal(h *gitHistory) {
	var original, base *historyCommit
	for i := range h.timelineRows {
		c := &h.timelineRows[i]
		if c.file.original {
			original = c
			break
		}
	}
	if original == nil {
		return
	}
	for i := range h.timelineRows {
		c := &h.timelineRows[i]
		if !c.file.local && c.when <= original.when && (base == nil || c.when > base.when) {
			base = c
		}
	}
	if base == nil || base.file.blob == "" {
		return
	}
	if f := h.originalBase; f != nil && f.blob == original.file.blob && f.beforeCommit == base.id {
		original.file = f
		return
	}
	f := *original.file
	f.before, f.beforeCommit, f.from = base.file.blob, base.id, base.file.path
	f.plus, f.minus = -1, -1
	original.file = &f
	h.originalBase = &f
	h.originalIdentical = false
	// A user can select the local row before Git finishes streaming.
	if p := a.revision; a.history == h && p != nil && p.historical && p.commit.id == original.id {
		a.openRevision(*original, false, true)
	}
	result := make(chan originalComparison, 1)
	h.originalStats = result
	go func(root, blob, path string) {
		counts := originalComparison{plus: -1, minus: -1}
		defer func() { result <- counts; postWake() }()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		old, err := h.server.revisionData(ctx, root, blob)
		if err != nil {
			return
		}
		data, err := readSnapshot(path)
		if err != nil {
			return
		}
		if bytes.Equal(old, data) {
			counts = originalComparison{identical: true}
			return
		}
		if binarySample(old, false) {
			return
		}
		body := data[bomSize(data):]
		diff, err := compareLines(ctx, old[bomSize(old):], leaf(region(inserted(body), 0, len(body))))
		if err != nil {
			return
		}
		counts = originalComparison{}
		for _, change := range diff.hunks {
			counts.plus += change.added
			counts.minus += change.removed
		}
	}(a.revisionRoot(), f.before, f.blob)
}
