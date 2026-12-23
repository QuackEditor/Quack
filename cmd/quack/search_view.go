package main

import (
	"path/filepath"
	"strconv"
	"strings"
)

func (a *app) drawSearchResult(view *resultList, i, mid int) {
	v := view.results[i]
	right := a.clip.w - 8
	baseline := mid + a.fileBaseline
	if view.quickResults && v.preview != "" {
		a.label(&a.files, 14, baseline, a.fitName(&a.files, v.preview, right-14), a.fg)
		return
	}
	if !view.quickResults && !v.group {
		left := 36
		if v.line > 0 {
			number := strconv.Itoa(v.line)
			width := a.width(&a.small, number)
			left = max(43, width+18)
			a.note(left-11-width, mid+4, number, a.dim)
		}
		preview := v.preview
		if v.clipped {
			preview = "…" + preview
		}
		a.drawExcerpt(view.resultMatch, preview, left, mid+5, right)
		return
	}

	a.fileIcon(12, mid, v.path)
	color := a.fg
	if v.group {
		end := i + 1
		for end < len(view.results) && !view.results[end].group {
			end++
		}
		count := strconv.Itoa(end - i - 1)
		right -= a.width(&a.small, count)
		a.note(right, mid+4, count, a.dim)
		right -= 12
	} else {
		color, _ = a.treeColors(entry{name: v.path}, a.git.mark(v.path).kind)
	}

	const left = 36
	name := a.fitName(&a.files, filepath.Base(v.path), right-left)
	// A repeated directory must never hide the distinguishing part of a filename.
	room := right - left - a.width(&a.files, name) - 10
	if dir := filepath.Dir(v.path); dir != "." && room >= 40 {
		if a.width(&a.small, dir) > room {
			leaf := filepath.Base(dir)
			if leaf != dir {
				dir = "…" + string(filepath.Separator) + leaf
			}
			dir = a.fitName(&a.small, dir, room)
		}
		a.note(right-a.width(&a.small, dir), mid+4, dir, a.dim)
	}
	if view.quickResults && view.quickQuery != "" && subsequence(strings.ToLower(name), view.quickQuery) {
		a.drawQuickName(name, view.quickQuery, left, baseline, color)
	} else {
		a.label(&a.files, left, baseline, name, color)
	}
}

// Quick Open accepts letters in order, even across gaps. Keep each display
// unit intact when the matching letter has combining marks or an emoji.
func (p *painter) drawQuickName(name, query string, x, baseline int, color ink) {
	for len(name) > 0 && len(query) > 0 {
		n := nextUnit(name)
		tint := color
		for _, r := range strings.ToLower(name[:n]) {
			if rest, ok := strings.CutPrefix(query, string(r)); ok {
				query, tint = rest, p.gold
			}
		}
		x = p.label(&p.files, x, baseline, name[:n], tint)
		name = name[n:]
	}
	p.label(&p.files, x, baseline, name, color)
}

// Keep the hit in view, sharing any spare space between its two sides.
func (p *painter) drawExcerpt(m matcher, text string, x, baseline, right int) {
	start, end := m.next([]byte(text), 0)
	if start < 0 {
		start, end = 0, 0
	}
	hit := p.fitName(&p.ui, text[start:end], right-x)
	room := right - x - p.width(&p.ui, hit)
	before, after := text[:start], text[end:]
	left := max(room/2, room-p.width(&p.ui, after))
	before = p.fitLabel(&p.ui, before, left, ellipsisStart)
	// Spend a few spare characters on complete words at a clipped edge.
	if strings.HasPrefix(before, "…") {
		if word := strings.IndexByte(before, ' '); word >= 0 && word <= len("…")+6 {
			before = "…" + before[word:]
		}
	}
	x = p.label(&p.ui, x, baseline, before, p.dim)
	x = p.label(&p.ui, x, baseline, hit, p.gold)
	after = p.fitLabel(&p.ui, after, right-x, ellipsisEnd)
	if strings.HasSuffix(after, "…") {
		if word := strings.LastIndexByte(after, ' '); word > 0 && len(after)-word <= len("…")+6 {
			after = after[:word] + "…"
		}
	}
	p.label(&p.ui, x, baseline, after, p.dim)
}
