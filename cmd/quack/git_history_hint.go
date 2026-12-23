package main

import (
	"strings"
	"time"
)

const hintClockWidth = 5 + 14 // gap and visible diameter of iconClock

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
	row := &a.history.rows[index]
	h := &commitHint{history: a.history, index: index}
	c := &h.hoverCard
	c.commitID = row.id
	c.step, c.baseline = 22, 15

	// Use a single selection buffer. Soft wraps, the avatar and the copy
	// buttons occupy screen space but never introduce clipboard characters.
	var text strings.Builder
	add := func(line *hoverLine, value string, color ink) int {
		w := 0
		at := text.Len()
		text.WriteString(value)
		for len(value) > 0 && len(line.cells) < hoverLineLimit*128 {
			n, width := a.labelUnit(line.face, value)
			w += width
			at += n
			line.cells = append(line.cells, hoverCell{end: at, width: width, color: color})
			value = value[n:]
		}
		return w
	}
	author := hoverLine{face: &a.small, field: &hoverCopyField{value: strings.TrimSpace(row.email)}}
	if a.prefs.GitAvatars != avatarOff {
		author.indent = avatarSize + 5
		author.avatar = &avatarAuthor{row.author, row.email}
	}
	authorW := author.indent + add(&author, authorLabel(row.author, row.email), a.dim)
	text.WriteByte(' ')
	stamp := hoverLine{face: &a.small, start: text.Len(), indent: hintClockWidth}
	stampW := add(&stamp, localDateTime(row.when), a.muted)

	text.WriteByte('\n')
	message := hoverLine{face: &a.ui, start: text.Len(), field: &hoverCopyField{value: row.subject}}
	add(&message, row.subject, a.fg)

	text.WriteByte('\n')
	tint := a.laneColor(row.lane)
	hash := hoverLine{face: &a.small, start: text.Len(), field: &hoverCopyField{value: row.id}}
	for i, ref := range row.refs {
		first := len(hash.cells)
		add(&hash, ref.name, tint)
		for j := first; j < len(hash.cells); j++ {
			hash.cells[j].branch = uint16(i + 1)
		}
		add(&hash, " ", a.dim)
	}
	hashStart := text.Len()
	add(&hash, row.id, tint)
	hashEnd := text.Len()
	if row.file != nil {
		add(&hash, "  "+row.file.path, a.dim)
	}
	c.text = text.String()

	left := a.Width + 5
	available := a.w - left - 8
	capacity := clamp((a.h-a.barHeight()-2*hoverPadY-9)/c.step, 1, 12)
	wrap := func(maxW int) int {
		// The space after the email holds its copy button and the clock. Stretch it
		// to right-align the timestamp after measuring the other lines.
		const gap = hoverCopyWidth + 8 + hintClockWidth
		headerW := authorW + gap + stampW + 2*hoverPadX
		if headerW <= maxW {
			author.field.buttonX = left + hoverPadX + authorW + 4
			combined := author
			combined.cells = append(combined.cells, hoverCell{end: stamp.start, width: gap, color: a.dim})
			combined.cells = append(combined.cells, stamp.cells...)
			w := c.wrap([]hoverLine{combined, message, hash}, maxW, 0, true)
			combined.cells[len(author.cells)].width += w - headerW
			return w
		}
		author.field.buttonX = 0
		return c.wrap([]hoverLine{author, stamp, message, hash}, maxW, 0, true)
	}
	width := wrap(available)
	if len(c.lines) > capacity {
		width = wrap(available - scrollW)
	}
	// All soft wraps of a field share one copy target. A line containing
	// only branch badges or a file path is selectable but has no button.
	for i := range c.lines {
		line := &c.lines[i]
		if line.start >= stamp.start && line.start < message.start {
			// The separate date line puts selection feedback on its left.
			line.indent = width - 2*hoverPadX
			for _, cell := range line.cells {
				line.indent -= cell.width
			}
			line.indent = max(0, line.indent)
			if line.start == stamp.start {
				line.clockX = left + hoverPadX + line.indent - hintClockWidth
			}
			continue
		}
		if line.field == author.field && author.field.buttonX != 0 {
			line.clockX = left + width - hoverPadX - stampW - hintClockWidth
		}
		if line.field == hash.field {
			if len(line.cells) == 0 || line.cells[len(line.cells)-1].end <= hashStart || line.start >= hashEnd {
				line.field = nil
				continue
			}
			// Locate the last hash digit after wrapping, including any
			// badge padding on this line. The button uses the same inset
			// as the email button and the space reserved by wrap.
			x := left + hoverPadX
			for j, cell := range line.cells {
				before, after := line.badgeInsets(j)
				x += before + cell.width + after
				if cell.end == hashEnd {
					hash.field.buttonX = x + 4
					if j+1 < len(line.cells) {
						// Move the reserved space in front of the file path.
						line.cells[j+1].width += hoverCopyWidth
					}
					break
				}
			}
		}
		if f := line.field; f != nil {
			if f.end == 0 {
				f.first = i
			}
			f.end = i + 1
		}
	}
	c.rows = min(len(c.lines), capacity)
	if c.rows < len(c.lines) {
		width += scrollW
	}
	c.panel = box{x: left, w: width, h: c.rows*c.step + 2*hoverPadY}
	a.commitHint = h
	a.drawCommitHint(h)
}

// Badge insets are visual only. Reapply them at a soft wrap so each
// fragment has rounded ends and the selected text stays contiguous.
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
	a.historyBadge(x, mid, width, bg, cells[0].color, highlight)
}

func (a *app) drawCommitHint(h *commitHint) {
	h.overRef = -1
	if a.mx < a.Width && len(h.history.rows[h.index].refs) > 0 {
		h.overRef = a.historyTarget(h.index, a.mx).ref
	}
	// Follow the pointer on the source row, then freeze the card while
	// crossing the gap, hovering its contents or dragging a selection.
	if !a.hoverDrag() && h.copyDown == 0 && a.historyAt(a.mx, a.my) == h.index {
		h.topPx = clamp(a.px(a.my)+a.myOffsetPx-a.px(h.panel.h/2-1), a.px(a.barHeight()), a.px(a.h-h.panel.h-9))
		h.panel.y = a.logical(h.topPx)
	}
	prev := a.shiftY
	a.shiftY = scrollShift{logical: -h.panel.y, physical: -h.topPx}
	a.full()
	a.panel(h.panel, 7)
	a.drawHoverLines(&h.hoverCard)
	a.shiftY = prev
}

func (a *app) dismissCommitHint() {
	if h := a.commitHint; h != nil {
		a.releaseHoverCard(&h.hoverCard)
		a.commitHint = nil
		a.buttonHint, a.buttonHintAt = "", time.Time{}
	}
}

func (a *app) tickCommitHint(now time.Time) {
	h := a.commitHint
	if !h.leave.IsZero() && !now.Before(h.leave) {
		a.dismissCommitHint()
		if a.prefs.EnableLSP && a.editorRegion(a.mx, a.my) == editorText {
			a.scheduleHover(a.mx, a.my)
		}
		return
	}
	if a.history != h.history || a.history.inspect != nil || h.index >= len(a.history.rows) ||
		a.history.rows[h.index].id != h.commitID || !a.focused || a.settings != nil || a.dialog != "" ||
		a.popupOpen() || a.wantsResults() || a.movingExcept(&h.row) {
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
		if i < 0 || toward || !h.leave.IsZero() {
			if beside && e.x >= a.Width-scrollW {
				h.leave = time.Time{}
			} else if toward || h.leave.IsZero() {
				h.leave = time.Now().Add(hoverLeaveDelay)
			}
			return false
		}
	}
	a.dismissCommitHint()
	return false
}
