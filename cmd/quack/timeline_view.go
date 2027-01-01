package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
)

func localTimeline(dir, name string) ([]historyCommit, error) {
	list, err := snapshots(dir)
	var rows []historyCommit
	for i, v := range list {
		f := &fileVersion{local: true, path: name, blob: v.path, plus: v.added, minus: v.removed}
		if i > 0 {
			f.before = list[i-1].path
		} else {
			f.plus = v.lines
			f.minus = 0
		}
		label := "File saved"
		if v.original != 0 {
			label = "Original version"
		}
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
		if c.file.local && h.hideLocal || !c.file.local && h.hideGit {
			continue
		}
		h.rows = append(h.rows, c)
	}
	slices.SortStableFunc(h.rows, func(a, b historyCommit) int {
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
}

func (a *app) pollTimeline() {
	if a.session == nil || a.timeline == nil {
		return
	}
	w := a.timeline
	if w.failed.Swap(false) {
		a.notify(iconWarning, "Could not update local history")
	}
	h := a.history
	if h != nil && h.file != "" && h.localResult == nil && !h.loading && h.inspect == nil && a.treeMenu == nil && w.changed.Swap(false) {
		// Reload just the local rows without disturbing a draft comparison.
		dir, name := a.timelineDir(h.file), h.file
		if !a.prefs.timelineEligible(name, a.remote != nil) {
			return
		}
		h.localResult = make(chan historyBatch, 1)
		result := h.localResult
		go func() {
			rows, err := localTimeline(dir, name)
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
	if a.history == nil || a.history.file == "" || a.history.inspect != nil || a.wantsResults() {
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
		if f.plus > 0 || f.minus == 0 {
			right = a.noteRight(right, mid+4, "+"+strconv.Itoa(f.plus), a.green) - 6
		}
	}
	glyph, tint, title := iconSave, a.dim, c.subject
	if !f.local {
		glyph, tint, title = iconBranch, a.blue, c.id[:7]+" "+title
	}
	if right > 26 {
		a.icon(glyph, 16, mid, tint)
	}
	if right > 32 {
		a.note(31, mid+4, a.fitName(&a.small, title, right-31), a.fg)
	}
}
