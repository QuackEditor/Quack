package main

import "bytes"

// Git has already verified that the text matches ignoring line endings.
// Compare corresponding rows so unchanged endings in mixed files don't count.
func nextEnding(b []byte) (string, []byte) {
	i := bytes.IndexByte(b, '\n')
	switch {
	case i < 0:
		return "EOF", nil
	case i > 0 && b[i-1] == '\r':
		return "CRLF", b[i+1:]
	default:
		return "LF", b[i+1:]
	}
}

func endingSummary(old, current []byte) string {
	var from, to string
	for len(old) > 0 || len(current) > 0 {
		var left, right string
		left, old = nextEnding(old)
		right, current = nextEnding(current)
		if left == right {
			continue
		}
		if from != "" && (from != left || to != right) {
			return "Mixed line endings"
		}
		from, to = left, right
	}
	if from == "" {
		return "Line endings differ"
	}
	return from + " → " + to
}

func (a *app) endingBadge(x, mid int, label string) {
	b := box{x, mid - 10, a.width(&a.small, label) + 12, 20}
	a.rounded(b, 4, a.gold.opacity(32))
	a.note(x+6, mid+4, label, a.gold)
}

func lineEnding(t *tree, line int) string {
	if line >= t.lines()-1 {
		return "EOF"
	}
	if t.at(t.start(line+1)-2) == '\r' {
		return "CRLF"
	}
	return "LF"
}

func (a *app) endingMarked(d *document, line int) bool {
	g := &a.changes
	if a.gitView == nil || a.review != nil || g.result != nil || !g.due.IsZero() {
		return false
	}
	if p := a.revision; p != nil {
		if !p.working || p.draft.root != g.snapshot || p.old != g.baseDoc {
			return false
		}
	} else if !a.workBar() || d.root != g.snapshot {
		return false
	}
	marks := gitDiff{hunks: g.endingMarks}
	return marks.at(line) != nil
}

func (a *app) drawEndingMark(x0, y int) {
	x := x0 - 8
	if p := a.revision; p != nil {
		x = x0 - p.markInset()
	}
	a.fill(x-2, y, 4, a.lh, a.gitChanged)
}

func (a *app) drawEndings(d *document, line, x, y int) {
	g := &a.changes
	if g.baseDoc == nil {
		return
	}
	left, right := lineEnding(g.baseDoc.root, line), lineEnding(g.snapshot, line)
	if left == right {
		return
	}
	x += max(4, a.cw/2)
	mid := y + a.lh/2
	if p := a.revision; p != nil && p.split && !p.stacked {
		if d == p.old {
			a.endingBox(x, mid, left, a.red)
		} else {
			a.endingBox(x, mid, right, a.gitNew)
		}
		return
	}
	x = a.endingBox(x, mid, left, a.red)
	x = a.note(x+4, mid+4, "→", a.dim)
	a.endingBox(x+4, mid, right, a.gitNew)
}

func (a *app) endingBox(x, mid int, label string, c ink) int {
	f := &a.endingFont
	w := max(18, a.width(f, "CR")+6)
	if label == "EOF" {
		w = a.width(f, label) + 6
	}
	h := min(20, a.lh-1)
	a.bordered(box{x, mid - h/2, w, h}, 3, 1, c.opacity(180), a.top)
	draw := func(s string, y int) { a.label(f, x+(w-a.width(f, s))/2, y, s, c) }
	if label == "CRLF" {
		draw("CR", mid-1)
		draw("LF", mid+7)
	} else {
		draw(label, mid+3)
	}
	return x + w
}
