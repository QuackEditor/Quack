package main

import (
	"path/filepath"
	"time"
)

// The actions below the duck, while no file is open.
var startActions = [...]struct {
	region     editorRegion
	icon       symbol
	label, key string
}{
	{editorOpenFile, iconFile, "Open file", "Ctrl+P"},
	{editorSearchProject, iconSearch, "Search project", "Ctrl+Shift+F"},
	{editorCommands, iconQuickOpen, "Command palette", "Ctrl+Shift+P"},
}

const startNameFocus = "workspaceTitle"

func (a *app) endStartName(save bool) {
	a.focus = "code"
	a.paint = true
	if save && a.workspace != nil {
		a.setWorkspaceName(a.startName.text)
	}
}

type startLayout struct {
	title     box
	duck, tip box
	showName  bool
	name      string
	folders   scrollList
	actions   [len(startActions)]box
	lines     []tipLine
}

// Center the whole stack between the bars. Reserve the status bar even before
// Git answers, so the duck and its click target stay put after the first frame.
func (a *app) startLayout() startLayout {
	const (
		margin     = 12
		nameHeight = 40
		pathHeight = 26
		actionRow  = keyRow + 2
		tipGap     = 24
	)
	top := a.barHeight()
	height := min(a.h-statusHeight, a.editorBottom()) - top
	width := a.w - a.Width
	x := a.Width + width/2
	room := height - 2*margin
	var l startLayout

	// A tall bottom panel can leave room for just the duck.
	head := projectDuckSize + 12
	rows := len(startActions) * actionRow
	if head+rows > room {
		l.duck = box{x - projectDuckSize/2, top + (height-projectDuckSize)/2, projectDuckSize, projectDuckSize}
		return l
	}
	if a.root != "" && head+nameHeight+rows <= room {
		l.showName = true
		head += nameHeight
		if a.workspace != nil && head+pathHeight+rows <= room {
			n := len(a.workspace.folders)
			const stride = 21
			visible := min(n, 1+(room-head-rows-pathHeight)/stride)
			l.folders = scrollList{pos: &a.startFolders, motion: &a.wheel, stride: stride, count: n, height: visible * stride}
			l.folders.bound()
			if visible > 0 {
				head += pathHeight + (visible-1)*stride
			}
		}
	}
	h := head + rows
	y := top + (height-h)/2
	// Center around the usual two-line tip, even when the current tip is
	// shorter. Extra lines in a narrow window can grow into the space below.
	if available := room - h - tipGap; available >= tipHeight(1) {
		reserve := tipHeight(2)
		if available < reserve {
			reserve = tipHeight(1)
		}
		tipY := top + (height+h+tipGap-reserve)/2
		l.tip, l.lines = a.measureTip(width-2*margin, top+height-margin-tipY)
		if l.tip.h > 0 {
			l.tip.x, l.tip.y = x-l.tip.w/2, tipY
			y = tipY - tipGap - h
		}
	}
	l.duck = box{x - projectDuckSize/2, y, projectDuckSize, projectDuckSize}
	if l.showName {
		if a.workspace == nil {
			l.name = a.fitName(&a.heading, filepath.Base(a.root), width-2*startCopyWidth-8)
			w := a.width(&a.heading, l.name)
			l.title = box{x - w/2, y + projectDuckSize + 5, w + startCopyWidth, 32}
		} else {
			name := a.title()
			if a.focus == startNameFocus {
				name = a.startName.text
			}
			w := min(max(16, width-32), max(16, a.width(&a.heading, name)+8))
			l.title = box{x - w/2, y + projectDuckSize + 5, w, 32}
			l.name = a.fitName(&a.heading, name, width-40)
		}
	}
	l.folders.header = y + projectDuckSize + 38
	w := min(340, width-16)
	for i := range l.actions {
		l.actions[i] = box{x - w/2, y + head + i*actionRow, w, actionRow}
	}
	return l
}

// Closing a tab or resizing the tip can move a target under a still pointer.
func (a *app) startCursor() {
	r := a.editorRegion(a.mx, a.my)
	if r == editorEmpty {
		a.win.pointer(cursorArrow)
	} else if r == editorWorkspaceTitle {
		a.win.pointer(cursorText)
	} else if r.starts() {
		a.win.pointer(cursorHand)
	}
}

func (a *app) drawStart() {
	l := a.startLayout()
	x, y := l.duck.x+l.duck.w/2, l.duck.y+l.duck.h
	a.logo(iconProjectDuck, x, y-l.duck.h/2)
	if l.actions[0].h == 0 {
		return
	}
	region := outsideEditor
	if a.focused && a.drag == "" && !a.confirming() {
		region = a.editorRegion(a.mx, a.my)
	}
	if l.showName {
		a.drawStartTitle(l, region == editorRootPath)
	}
	if s := l.folders; s.height > 0 {
		clip := a.clip
		a.clip = box{clip.x, s.header, clip.w, s.height}
		for i := s.index(s.header); i < s.count && s.origin()+i*s.stride < s.header+s.height; i++ {
			b, label := a.startFolderRow(s, i)
			id := editorFolderPath + editorRegion(i)
			color := a.dim
			if region == id {
				color = a.fg
			}
			a.text(b.x, b.y+16, label, color)
			a.drawPathCopy(b, region == id, id)
		}
		if s.limit() > 0 {
			a.drawScrollbar(s, a.w-6, false)
		}
		a.clip = clip
	}
	icons := l.actions[0].w >= 320
	for i, v := range startActions {
		b := l.actions[i]
		over := region == v.region
		left := b.x + 10
		if icons {
			left += 28
		}
		a.commandRow(b, left, v.label, a.shortcutLabel(v.key), over, false, over && a.link.start == v.region)
		if icons {
			a.icon(v.icon, b.x+19, b.y+b.h/2, a.toolInk(over, false))
		}
	}
	a.drawTip(l.tip, l.lines, region == editorTip)
}

// The copy icon belongs to the target, but the path stays centered without it.
const startCopyWidth = 24

func (a *app) drawStartTitle(l startLayout, over bool) {
	b := l.title
	if a.focus == startNameFocus {
		b.x += 3
		b.w -= 3
		a.inputBox(&a.startName, b, "", true)
		return
	}
	x := l.duck.x + l.duck.w/2 - a.width(&a.heading, l.name)/2
	a.label(&a.heading, x, b.y+25, l.name, a.fg)
	if a.workspace == nil {
		a.drawPathCopy(b, over, editorRootPath)
	}
}

func (a *app) startFolderRow(s scrollList, i int) (box, string) {
	width := a.w - a.Width
	label := a.fitName(&a.ui, a.workspace.folders[i].shortName(), width-2*startCopyWidth-32)
	w := a.width(&a.ui, label)
	return box{a.Width + width/2 - w/2, s.origin() + i*s.stride, w + startCopyWidth, s.stride}, label
}

func (a *app) drawPathCopy(b box, over bool, id editorRegion) {
	copied := !a.rootCopied.IsZero() && (a.copiedFolder == id || a.copiedFolder == outsideEditor && id == editorRootPath)
	if !over && !copied {
		return
	}
	icon, color := a.copyIcon(over, copied)
	right := b.x + b.w
	a.icon(icon, right-startCopyWidth/2+2, b.y+b.h/2, color)
	// A narrow window only has room for the check.
	if copied && right+4+a.width(&a.small, "Copied") <= a.w-8 {
		a.note(right+4, b.y+b.h/2+5, "Copied", color)
	}
}

func (a *app) startCopyPath(id editorRegion) string {
	if id >= editorFolderPath {
		return a.workspace.folders[id-editorFolderPath].Path
	}
	return a.root
}

func (a *app) copyRoot(id editorRegion) {
	if !copyText(a.startCopyPath(id)) {
		a.copyFailed("path")
		return
	}
	a.copiedFolder = id
	a.rootCopied = time.Now().Add(time.Second)
	a.paint = true
}

func (a *app) tickRootCopy(now time.Time) {
	if !a.rootCopied.IsZero() && !now.Before(a.rootCopied) {
		a.rootCopied = time.Time{}
		a.paint = true
	}
}
