package main

import (
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

func matchGlobs(filters, name string) bool {
	if filters == "" {
		return true
	}
	name = filepath.ToSlash(name)
	include, matched := false, false
	for raw := range strings.SplitSeq(filters, ",") {
		pat, exclude := strings.CutPrefix(strings.TrimSpace(raw), "!")
		if pat == "" {
			continue
		}
		if strings.HasSuffix(pat, "/") {
			pat += "**"
		}
		target := name
		if !strings.Contains(pat, "/") {
			target = filepath.Base(name)
		}
		hit, _ := doublestar.Match(pat, target)
		if exclude {
			if hit {
				return false
			}
		} else {
			include = true
			matched = matched || hit
		}
	}
	return !include || matched
}

const filterButtonWidth = 32

func (a *app) globButton() box {
	row := a.searchStrip()
	if row.h == 0 {
		return box{}
	}
	return box{0, row.y, filterButtonWidth, row.h}
}

const filterFocus = "projectFilter"

type projectFilter struct {
	open, invalid bool
	field         input
}

func (a *app) editGlobs() {
	if a.quick {
		a.clearSearch()
	}
	a.blurFind()
	if !a.projectFilter.open {
		a.projectFilter.field.set(a.options.Globs)
		a.projectFilter.open = true
	}
	a.focus = filterFocus
	a.projectFilter.field.selectAll()
	a.paint = true
}

func (a *app) closeFilter() {
	// Keep the last valid filter applied when the row is folded away.
	a.projectFilter = projectFilter{}
	a.focus = "search"
	a.paint = true
}

func (a *app) updateGlobs() {
	f := &a.projectFilter
	s := strings.TrimSpace(f.field.text)
	for raw := range strings.SplitSeq(s, ",") {
		if !doublestar.ValidatePattern(strings.TrimPrefix(strings.TrimSpace(raw), "!")) {
			f.invalid = true
			return
		}
	}
	f.invalid = false
	if s != a.options.Globs {
		a.options.Globs = s
		a.scheduleSearch()
	}
}

func (a *app) filterRowHeight() int {
	if !a.projectFilter.open || a.quick || a.historyField() != nil {
		return 0
	}
	return max(28, a.fieldLine()+4) + 12
}

// Keep the toggle stationary as the row opens below the search options.
func (a *app) filterRow() (field, clear box) {
	h := a.filterRowHeight()
	if h == 0 {
		return
	}
	row := a.searchStrip()
	if row.h == 0 {
		return
	}
	field = box{7, row.y + row.h + 6, row.w - 14, h - 12}
	if a.projectFilter.field.text != "" {
		clear = box{field.x + field.w - 26, field.y + 2, 24, field.h - 4}
	}
	return
}

func (a *app) drawFilterRow() {
	b, clear := a.filterRow()
	if b.w <= 0 {
		return
	}
	focused := a.focus == filterFocus
	edge := a.thumb
	if a.projectFilter.invalid {
		edge = a.red
	} else if focused {
		edge = a.blue
	}
	a.well(b, 6, edge, focused)
	text := b.fieldText()
	if clear.w > 0 {
		text.w = clear.x - text.x
		a.inlineIcon(clear, iconClose, a.overSidebar(clear), false)
	}
	a.inputBox(&a.projectFilter.field, text, "Filter files · *.go, !*_test.go", focused)
}

func (a *app) pressFilterRow(e event) bool {
	b, clear := a.filterRow()
	if !b.has(e.x, e.y) {
		return false
	}
	a.blurFind()
	a.focus = filterFocus
	if clear.has(e.x, e.y) {
		a.projectFilter.field.set("")
		a.updateGlobs()
	} else {
		a.clickInput(&a.projectFilter.field, b.fieldText(), e)
	}
	a.paint = true
	return true
}

func (a *app) toggleReplacement(i int) {
	if a.searchBusy() {
		return
	}
	skip := !a.results[i].excluded
	if a.results[i].group {
		for j := i + 1; j < len(a.results) && !a.results[j].group; j++ {
			a.results[j].excluded = skip
		}
	} else {
		a.results[i].excluded = skip
		for i > 0 && !a.results[i].group {
			i--
		}
		skip = true
		for j := i + 1; j < len(a.results) && !a.results[j].group; j++ {
			if !a.results[j].excluded {
				skip = false
				break
			}
		}
	}
	a.results[i].excluded = skip
	a.paint = true
}

var escapeReplacement = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\r`, "\r", `\t`, "\t")

func replaceEscapes(text string) string { return escapeReplacement.Replace(text) }
func matchContext(t *tree, c cursor, multi bool) ([]byte, int) {
	if !multi {
		return lineAround(t, c)
	}
	lo := max(0, c.lo()-4)
	return t.read(lo, min(t.len(), c.hi()+64<<10)), c.lo() - lo
}
