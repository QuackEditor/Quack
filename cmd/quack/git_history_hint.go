package main

import (
	"strings"
	"time"
)

const hintClockWidth = 5 + 14 // gap and visible diameter of iconClock

// A date has no copy button. Its clock turns into the checkmark instead.
const clockRow = -1

func (a *app) clock(x, y int, copied bool) {
	if copied {
		a.icon(iconCheck, x, y, a.green)
	} else {
		a.icon(iconClock, x, y, a.muted)
	}
}

// History can append pages and reallocate its rows while the card is open.
type commitHint struct {
	hoverCard
	history *gitHistory
	index   int
	overRef int
	topPx   int
	leave   time.Time
}

func (a *app) showCommitHint(index int) {
	a.dismissHover()
	list := a.commits()
	row := &list.rows[index]
	if row.file != nil && row.file.local {
		return
	}
	h := &commitHint{history: list, index: index}
	c := &h.hoverCard
	c.commitID = row.id
	messageLine, messageBaseline := a.lineMetrics(&a.hintMessage)
	c.step = max(22, a.fieldLine(), messageLine)
	c.baseline = c.step/2 + a.fileBaseline

	// Use a single selection buffer. Soft wraps, the avatar and the copy
	// buttons occupy screen space but never introduce clipboard characters.
	var text strings.Builder
	add := func(line *hoverLine, value string, color ink) int {
		w := 0
		at := text.Len()
		text.WriteString(value)
		for len(value) > 0 && len(line.cells) < hoverLineLimit*128 {
			// Whole cells that add up to the exact width of the line.
			n, exact := a.labelUnit(line.face, value)
			x := (w + 32) / 64
			width, sub := (w+exact+32)/64-x, w-x*64
			w += exact
			at += n
			line.cells = append(line.cells, hoverCell{end: at, width: width, sub: sub, color: color})
			value = value[n:]
		}
		return (w + 32) / 64
	}
	author := hoverLine{face: &a.files, field: &hoverCopyField{value: authorCopy(row.author, row.email)}}
	if a.prefs.GitAvatars != avatarOff {
		author.indent = avatarSize + 5
		author.avatar = &avatarAuthor{row.author, row.email}
	}
	authorW := author.indent + add(&author, authorName(row.author, row.email), a.dim)
	// The space between the author and date holds the copy button and clock.
	const gap = hoverCopyWidth + 8 + hintClockWidth
	text.WriteByte(' ')
	stamp := hoverLine{face: &a.files, start: text.Len()}
	stampW := add(&stamp, localDateTime(row.when), a.muted)
	headerW := 2*hoverPadX + authorW + gap + stampW

	text.WriteByte('\n')
	message := hoverLine{face: &a.hintMessage, baseline: c.step/2 + messageBaseline, start: text.Len(), field: &hoverCopyField{value: row.subject}}
	add(&message, row.subject, a.fg)

	text.WriteByte('\n')
	tint := a.laneColor(row.lane)
	hash := hoverLine{face: &a.files, start: text.Len(), field: &hoverCopyField{value: row.id}}
	hashW := 0
	for i, ref := range row.refs {
		first := len(hash.cells)
		hashW += 2*historyBadgePad + add(&hash, ref.name, a.refColor(ref, tint))
		for j := first; j < len(hash.cells); j++ {
			hash.cells[j].branch = uint16(i + 1)
		}
		hashW += add(&hash, " ", a.dim)
	}
	refsEnd := len(hash.cells) - 1 // Keep the space before the ID.
	hashW += add(&hash, row.id, tint)
	footerW := 2*hoverPadX + hashW + hoverCopyWidth
	path := hoverLine{face: &a.files}
	if row.file != nil {
		footerW += add(&path, "  "+row.file.path, a.dim)
	}
	c.text = text.String()

	// Place short cards beside the sidebar and let longer ones extend over it.
	const edge = 8
	left := a.Width + 5
	fixed := max(headerW, footerW)
	capacity := clamp((a.h-a.barHeight()-2*hoverPadY-9)/c.step, 1, 12)
	wrap := func(track int) int {
		// Keep the source row under the pointer when the message wraps.
		available := a.windowWidth() - edge - track
		limit := min(available-edge, max(fixed, available-a.mx-5))
		w := c.wrap([]hoverLine{message}, limit, 0, true)
		return min(limit, max(fixed, w))
	}
	width := wrap(0)
	track := 0
	if len(c.lines)+2 > capacity {
		track = scrollW
		width = wrap(track)
	}
	left = min(left, a.windowWidth()-edge-width-track)

	// If even the whole window is too narrow, keep the date and hash visible
	// in preference to a long author, path or list of branch names.
	if fixed > width {
		dots := a.width(&a.files, "…")
		authorW -= author.elide(0, len(author.cells), headerW-width, dots)
		footerW -= path.elide(2, len(path.cells), footerW-width, dots)
		saved := hash.elide(0, refsEnd, footerW-width, dots)
		hashW -= saved
		hashW -= hash.elide(0, len(hash.cells), footerW-width-saved, dots)
	}
	space := width - 2*hoverPadX - authorW - stampW
	author.cells = append(author.cells, hoverCell{end: stamp.start, width: space, color: a.dim})
	author.cells = append(author.cells, stamp.cells...)
	author.clockX = left + width - hoverPadX - stampW - hintClockWidth
	author.clockAt = stamp.start
	author.field.buttonX = left + hoverPadX + authorW + 4
	if len(path.cells) > 0 {
		// Stretch the existing gap so selection and copied text stay unchanged.
		path.cells[0].width += hoverCopyWidth + max(0, width-footerW)
	}
	hash.cells = append(hash.cells, path.cells...)
	hash.field.buttonX = left + hoverPadX + hashW + 4

	last := min(len(c.lines), hoverLineLimit-2) + 1
	author.field.end = 1
	message.field.first, message.field.end = 1, last
	hash.field.first, hash.field.end = last, last+1
	lines := make([]hoverLine, last+1)
	lines[0], lines[last] = author, hash
	copy(lines[1:last], c.lines)
	c.lines = lines
	c.rows = min(len(lines), capacity)
	c.panel = box{x: left, w: width + track, h: c.rows*c.step + 2*hoverPadY}
	a.commitHint = h
	a.drawCommitHint(h)
}

// Replace the end of a field with one selectable ellipsis. Keep the original
// byte offsets so selecting across it still copies the complete text.
func (line *hoverLine) elide(first, end, excess, dots int) int {
	if excess <= 0 || first >= end {
		return 0
	}
	i, saved := end, -dots
	for i > first && saved < excess {
		i--
		saved += line.cells[i].width
		if line.cells[i].branch != 0 && (i == 0 || line.cells[i-1].branch == 0) {
			saved += 2 * historyBadgePad
		}
	}
	if saved <= 0 {
		return 0
	}
	line.cells[i] = hoverCell{end: line.cells[end-1].end, width: dots, sub: line.cells[i].sub, color: line.cells[i].color, ellipsis: true}
	line.cells = append(line.cells[:i+1], line.cells[end:]...)
	return saved
}

// Badge insets are visual only, so the selected text stays contiguous.
func (line hoverLine) badgeInsets(i int) (left, right int) {
	if line.cells[i].branch != 0 {
		if i == 0 || line.cells[i-1].branch == 0 {
			left = historyBadgePad
		}
		if i+1 == len(line.cells) || line.cells[i+1].branch == 0 {
			right = historyBadgePad
		}
	}
	return
}

func (a *app) drawHintBadge(cells []hoverCell, x, mid int) {
	h := a.commitHint
	ref := int(cells[0].branch) - 1
	width := 2 * historyBadgePad
	for _, cell := range cells {
		if cell.branch == 0 {
			break
		}
		width += cell.width
	}
	bg := a.hover
	if h.commitID == h.history.head {
		bg = a.active
	}
	highlight := h.overRef == ref || h.history.currentBranch(h.history.rows[h.index].refs[ref])
	a.historyBadge(x, mid, width, h.step-4, bg, cells[0].color, highlight)
}

func (a *app) drawCommitHint(h *commitHint) {
	overCard := h.topPx != 0 && h.panel.has(a.mx, a.my)
	h.overRef = -1
	if !overCard && a.mx < a.Width && len(h.history.rows[h.index].refs) > 0 {
		h.overRef = a.historyTarget(h.index, a.mx).ref
	}
	// Follow the pointer on the source row, then freeze the card while
	// crossing the gap, hovering its contents or dragging a selection.
	if !overCard && !a.hoverDrag() && h.copyDown == 0 && a.historyAt(a.mx, a.my) == h.index {
		h.topPx = clamp(a.px(a.my)+a.myOffsetPx-a.px(h.panel.h/2-1), a.px(a.barHeight()), a.px(a.h-h.panel.h-9))
		h.panel.y = a.logical(h.topPx)
	}
	prev := a.shiftY
	a.shiftY = scrollShift{logical: -h.panel.y, physical: -h.topPx}
	a.clipWindow()
	defer a.full()
	a.panel(h.panel, 7)
	a.drawHoverLines(&h.hoverCard)
	a.shiftY = prev
}

func (a *app) dismissCommitHint() {
	a.pendingCommitHint = nil
	if h := a.commitHint; h != nil {
		a.releaseHoverCard(&h.hoverCard)
		a.commitHint = nil
		a.buttonHint, a.buttonHintAt = "", time.Time{}
	}
}

// Carry the elapsed hover delay into the next commit's paint.
func (a *app) switchCommitHint(i int) {
	h := a.commitHint
	a.dismissCommitHint()
	if i >= 0 && a.commits() == h.history {
		a.pendingCommitHint = h.history
	}
}

func (a *app) tickCommitHint(now time.Time) {
	h := a.commitHint
	if !h.leave.IsZero() && !now.Before(h.leave) {
		a.switchCommitHint(a.historyAt(a.mx, a.my))
		if a.prefs.EnableLSP && a.editorRegion(a.mx, a.my) == editorText {
			a.scheduleHover(a.mx, a.my)
		}
		return
	}
	if a.commits() != h.history || h.index >= len(h.history.rows) ||
		h.history.rows[h.index].id != h.commitID || !a.focused || a.settings != nil || a.dialog != "" ||
		a.popupOpen() || a.wantsResults() || a.rebaseShown() || a.movingExcept(&h.row) {
		a.dismissCommitHint()
		return
	}
	a.tickHoverCard(&h.hoverCard, now)
}

func (a *app) commitHintMouse(e event) bool {
	h := a.commitHint
	if a.hoverCardMouse(&h.hoverCard, e) {
		h.leave = time.Time{}
		if e.kind == evUp && !h.panel.has(e.x, e.y) && a.historyAt(e.x, e.y) != h.index {
			h.leave = time.Now().Add(hoverLeaveDelay)
		}
		return true
	}
	if e.kind == evWheel && a.historyAt(e.x, e.y) == h.index {
		// Let scrollAt check the list boundary before dismissing the card.
		return false
	}
	if e.kind == evMouse {
		if h.panel.has(a.mx, a.my) {
			a.paint = true // Hide the button during the leave delay.
		}
		i := a.historyAt(e.x, e.y)
		if i == h.index {
			h.leave = time.Time{}
			return false
		}
		// Allow a diagonal approach across adjacent rows. Purely vertical
		// movement in the log still switches directly to another commit.
		beside := e.x < h.panel.x && e.y >= h.panel.y && e.y < h.panel.y+h.panel.h
		toward := beside && e.x > a.mx
		if i < 0 || toward {
			if beside && e.x >= a.Width-scrollW {
				h.leave = time.Time{}
			} else if toward || h.leave.IsZero() {
				h.leave = time.Now().Add(hoverLeaveDelay)
			}
			return false
		}
		a.switchCommitHint(i)
		return false
	}
	a.dismissCommitHint()
	return false
}
