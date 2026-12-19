package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// 0 is empty space, 1 is Open folder, and the recent rows start at 2.
type welcomeScreen struct {
	projects          []recentProject
	selected, pressed int
	offset            float64
	message           string
	pending           chan projectResult
	progressAt        time.Time
}

type projectResult struct {
	session *session
	err     error
}

func newWelcome() *welcomeScreen {
	list, err := loadRecent()
	w := &welcomeScreen{projects: list}
	if err != nil {
		w.message = "Could not read recent projects"
	}
	return w
}

const recentHeight = 48

type welcomeLayout struct {
	button, list, divider box
	offset, limit         int
}

func (a *app) welcomeLayout() welcomeLayout {
	w := a.welcome
	bar := a.barHeight()
	width := min(768, a.w-48)
	left := (a.w - width) / 2
	split := left + width*42/100
	gap := min(50, width/16)
	middle := (a.h+bar)/2 - 8
	height := min(a.h-bar-48, max(212, len(w.projects)*recentHeight+48))
	top := middle - height/2
	list := box{split + gap, top + 48, left + width - split - gap, height - 48}
	limit := max(0, len(w.projects)*recentHeight-list.h)
	w.offset = max(0, min(w.offset, float64(limit)))
	return welcomeLayout{
		button:  box{(left+split-gap)/2 - 83, middle + 52, 166, 42},
		divider: box{split, top, 1, height}, list: list,
		offset: int(w.offset + 0.5), limit: limit,
	}
}

func (l welcomeLayout) hit(x, y, n int) int {
	if l.button.has(x, y) {
		return 1
	}
	if l.list.has(x, y) {
		if i := (y - l.list.y + l.offset) / recentHeight; i < n {
			return i + 2
		}
	}
	return 0
}

func (a *app) welcomeBar() barLayout {
	topBar := a.barHeight()
	strip, _ := layoutBar(a.w, 0, topBar, false, a.frameStyle())
	strip.buttons[settingsButton] = box{}
	left, end := 0, a.w
	switch a.frameStyle() {
	case customFrame:
		end = strip.buttons[minimizeButton].x
	case macFrame:
		left = a.titleInset()
	}
	strip.drag = box{left, 0, end - left, topBar}
	return strip
}

func (a *app) drawWelcome() {
	w := a.welcome
	l := a.welcomeLayout()
	a.strip = a.welcomeBar()
	a.win.setDragArea(a.strip.drag, box{}, box{})
	a.drawButtons()

	hit := l.hit(a.mx, a.my, len(w.projects))
	if w.pending != nil {
		hit = 0
	}
	b := l.button
	x, y := b.x+b.w/2, b.y-88
	a.icon(iconStartDuck, x, y, duckYellow)
	a.icon(iconStartBeak, x, y, duckOrange)
	base := a.blue
	if hit == 1 {
		base = base.mix(a.fg, 42)
	}
	if w.selected == 1 {
		a.focusRing(b, 9)
	}
	a.buttonFace(b, 9, base, hit == 1 && w.pressed == 1)
	label := "Open folder"
	start := x - (a.width(&a.ui, label)+28)/2
	a.icon(iconFolder, start+10, b.y+21, a.bg)
	a.text(start+28, b.y+26, label, a.bg)

	d := l.divider
	a.fill(d.x, d.y, d.w, d.h, a.border)
	list := l.list
	a.label(&a.heading, list.x+10, list.y-20, "Recent", a.fg)
	if len(w.projects) == 0 {
		a.text(list.x+11, list.y+19, "No recent projects", a.dim)
	}
	a.clip = list
	for i, item := range w.projects {
		row := box{list.x, list.y + i*recentHeight - l.offset, list.w - 6, recentHeight}
		if row.y+row.h <= list.y || row.y >= list.y+list.h {
			continue
		}
		active := i+2 == hit || i+2 == w.selected
		if active {
			a.menuHighlight(row.inset(1), a.blue, w.selected == i+2, w.pressed == i+2)
		}
		icon, color := iconFolder, a.dim
		if item.remote {
			icon, color = iconQuickOpen, a.teal
		}
		if active {
			color = a.blue
		}
		a.icon(icon, row.x+21, row.y+24, color)
		x, width := row.x+42, row.w-56
		a.text(x, row.y+20, a.fitName(&a.ui, item.name, width), a.fg)
		a.note(x, row.y+37, a.fitName(&a.small, item.root, width), a.dim)
	}
	a.full()
	if l.limit > 0 {
		h := max(20, list.h*list.h/(list.h+l.limit))
		a.rounded(box{list.x + list.w - 3, list.y + l.offset*(list.h-h)/l.limit, 3, h}, 1, a.thumb)
	}
	if w.pending != nil && w.progressAt.IsZero() {
		a.note(b.x+(b.w-a.width(&a.small, "Opening…"))/2, b.y+b.h+21, "Opening…", a.dim)
	}
	if w.message != "" {
		text := a.fitName(&a.ui, w.message, a.w-50)
		a.text((a.w-a.width(&a.ui, text))/2, a.h-12, text, a.red)
	}
}

func (a *app) welcomeEvent(e event) int {
	w := a.welcome
	l := a.welcomeLayout()
	n := len(w.projects)
	if e.kind != evMouse {
		a.paint = true
	}
	switch e.kind {
	case evQuit:
		a.quit = true
	case evWindow:
		switch e.button {
		case windowClose:
			a.quit = true
		case focusLost, mouseLeave:
			a.mx, a.my = -1, -1
			a.pressed, w.pressed = noButton, 0
		}
	case evKey:
		if e.key == "Escape" || e.ctrl && (e.key == "Q" || e.key == "W") {
			a.quit = true
			return 0
		}
		if w.pending != nil {
			return 0
		}
		switch {
		case e.ctrl && e.key == "O":
			return 1
		case e.key == "Return" || e.key == "Keypad Enter" || e.key == "Space":
			return max(1, w.selected)
		case e.key == "Up" || e.key == "Tab" && e.shift:
			w.selected--
			if w.selected < 1 {
				w.selected = n + 1
			}
		case e.key == "Down" || e.key == "Tab":
			w.selected = w.selected%(n+1) + 1
		default:
			return 0
		}
		a.mx, a.my = -1, -1
		if w.selected >= 2 {
			top := (w.selected - 2) * recentHeight
			w.offset = float64(clamp(l.offset, top+recentHeight-l.list.h, top))
		}
	case evWheel:
		w.offset = max(0, min(float64(l.limit), w.offset-e.dy*a.prefs.wheelDistance(e, recentHeight)))
	case evMouse, evDown, evUp:
		hit := l.hit(e.x, e.y, n)
		button := a.strip.hit(e.x, e.y)
		a.paint = a.paint || w.selected != 0 || hit != l.hit(a.mx, a.my, n) || button != a.strip.hit(a.mx, a.my)
		a.mx, a.my = e.x, e.y
		w.selected = 0
		if e.kind == evMouse {
			if button != noButton || hit != 0 && w.pending == nil {
				a.win.pointer(cursorHand)
			} else {
				a.win.pointer(cursorArrow)
			}
		} else if e.button == 1 {
			if e.kind == evDown {
				a.pressed, w.pressed = button, hit
			} else {
				pressed := w.pressed
				w.pressed = 0
				if a.pressed != noButton {
					a.releaseButton(e.x, e.y)
				} else if hit == pressed && w.pending == nil {
					return hit
				}
			}
		}
	}
	return 0
}

func openWelcomeFolder(ctx context.Context, root string) projectResult {
	if root == "" {
		return projectResult{}
	}
	if !filepath.IsAbs(root) && !strings.HasPrefix(root, "ssh:") {
		return projectResult{err: errors.New("Choose an absolute folder path")}
	}
	s, file, err := openProjectContext(ctx, root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) && filepath.IsAbs(root) {
			return projectResult{err: errors.New("Folder not found · " + root)}
		}
		return projectResult{err: err}
	}
	if file != "" {
		s.close()
		return projectResult{err: errors.New("That project is no longer a folder")}
	}
	return projectResult{session: s}
}

func (a *app) chooseProject(ctx context.Context, id int) {
	w := a.welcome
	w.message = ""
	done := make(chan projectResult, 1)
	w.pending = done
	w.progressAt = time.Now().Add(150 * time.Millisecond)
	var root string
	var err error
	// AppKit and the Windows shell run modal dialogs on the window thread.
	native := runtime.GOOS == "darwin" || runtime.GOOS == "windows"
	if id > 1 {
		root = w.projects[id-2].root
	} else if native {
		root, err = a.win.pickFolder(ctx)
	}
	go func() {
		if id == 1 && !native {
			root, err = a.win.pickFolder(ctx)
		}
		if err != nil {
			done <- projectResult{err: err}
			return
		}
		done <- openWelcomeFolder(ctx, root)
	}()
}

// The welcome screen owns no project, file watcher, draft log or search.
func (a *app) waitForProject(ctx context.Context, cancel context.CancelFunc, stop <-chan os.Signal) bool {
	w := a.welcome
	for !a.quit {
		select {
		case <-stop:
			a.quit = true
			continue
		case result := <-w.pending:
			w.pending = nil
			a.paint = true
			if result.err != nil {
				w.message = result.err.Error()
			} else if result.session != nil {
				font := a.Font
				a.session = result.session
				a.welcome = nil
				a.win.pointer(cursorArrow)
				a.mx, a.my = -1, -1
				// Keep the welcome frame in place during file and font loading.
				a.loadProject("")
				if a.Font != font {
					a.fonts()
				}
				a.win.showProject(a.session)
				return true
			}
		default:
		}
		if w.pending != nil && !w.progressAt.IsZero() && time.Now().After(w.progressAt) {
			w.progressAt = time.Time{}
			a.paint = true
		}
		if a.paint {
			a.render()
		}
		timeout := 500
		if w.pending != nil {
			timeout = 20
		}
		for i := 0; i < 64 && !a.quit; i++ {
			e, ok := a.win.next(timeout)
			if !ok {
				break
			}
			timeout = 0
			if id := a.welcomeEvent(e); id != 0 {
				a.chooseProject(ctx, id)
			}
		}
	}
	cancel()
	if w.pending != nil {
		if result := <-w.pending; result.session != nil {
			result.session.close()
		}
	}
	return false
}
