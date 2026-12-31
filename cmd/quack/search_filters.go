package main

import (
	"github.com/bmatcuk/doublestar/v4"
	"path/filepath"
	"strings"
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

func (a *app) globButton() box {
	row := a.searchStrip()
	if row.h == 0 {
		return box{}
	}
	right := a.searchFilterButtons()[0].x
	if steps := a.searchSteps(); steps.w > 0 {
		right = steps.x
	}
	if right < 32 {
		return box{}
	}
	return box{right - 32, row.y, 32, row.h}
}

func (a *app) editGlobs() {
	a.askText("Filter files · *.go, !*_test.go, !vendor/**", a.options.Globs, func(s string) {
		for raw := range strings.SplitSeq(s, ",") {
			if !doublestar.ValidatePattern(strings.TrimPrefix(strings.TrimSpace(raw), "!")) {
				a.message("Invalid file pattern")
				return
			}
		}
		a.options.Globs = strings.TrimSpace(s)
		if a.quick {
			a.clearSearch()
		}
		a.focus = "search"
		a.scheduleSearch()
	})
	a.picker.allowEmpty = true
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
