package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Hit targets are also the keyboard traversal order.
const (
	welcomeFolder = iota + 1
	welcomeRemote
	welcomeEdited
	firstRecent
)

type welcomeScreen struct {
	pond              pond
	projects          []recentProject
	selected, pressed int
	row               position
	message           string
	pending           chan projectResult
	refresh           chan []recentProject
	progressAt        time.Time
	cancelRemote      context.CancelFunc
}

func newWelcome() *welcomeScreen {
	list, err := loadRecent()
	w := &welcomeScreen{projects: list}
	now := time.Now()
	// Start at a different point in the drift on each launch.
	w.pond.elapsed = time.Duration(now.UnixNano()) % time.Minute
	w.pond.until = now.Add(pondIdle)
	if err != nil {
		w.message = "Could not read recent projects"
	}
	return w
}

const (
	recentTitle   = "Recent"
	recentHeight  = 52
	visibleRecent = 5
)

type welcomeLayout struct {
	button, remote, reopen, list, divider, track box
	headingX                                     int
	recent                                       scrollList
	offset, limit                                int
	compact                                      bool
}

func (a *app) welcomeLayout() welcomeLayout {
	w := a.welcome
	bar := a.barHeight()
	middle := (a.h+bar)/2 - 8
	center := a.w / 2
	l := welcomeLayout{compact: a.h-bar < 306}
	if n := len(w.projects); n > 0 {
		width := min(832, a.w-48)
		left := (a.w - width) / 2
		split := left + width*42/100
		gap := min(50, width/16)
		center = (left + split - gap) / 2
		height := min(a.h-bar-48, max(260, min(n, visibleRecent)*recentHeight+48))
		top := middle - height/2
		l.divider = box{split, top, 1, height}
		l.list = box{split + gap, top + 48, left + width - split - gap, height - 48}
		l.headingX = l.list.x + 10
		for _, project := range w.projects {
			if project.edited {
				x := l.headingX + a.width(&a.heading, recentTitle) + 12
				l.reopen = box{x, top + 4, 136, 32}
				break
			}
		}
	}
	l.recent = scrollList{
		header: l.list.y, pos: &w.row, stride: recentHeight, height: l.list.h,
		count: len(w.projects), motion: &a.wheel,
	}
	l.recent.bound()
	l.offset, l.limit = l.recent.offset(), l.recent.limit()
	if l.limit > 0 {
		l.list.w -= scrollW
		l.track = box{l.list.x + l.list.w, l.list.y, scrollW, l.list.h}
	}
	l.button = box{center - 100, middle + 26, 200, 44}
	if l.compact {
		l.button.y -= 24
	}
	l.remote = l.button
	l.remote.y += l.button.h + 10
	return l
}

func (l welcomeLayout) hit(x, y, n int) int {
	if l.button.has(x, y) {
		return welcomeFolder
	}
	if l.remote.has(x, y) {
		return welcomeRemote
	}
	if l.reopen.has(x, y) {
		return welcomeEdited
	}
	if l.list.has(x, y) {
		if i := (y - l.list.y + l.offset) / recentHeight; i < n {
			return i + firstRecent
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

func (l welcomeLayout) duckCenter() (int, int) {
	x := l.button.x + l.button.w/2
	if l.compact {
		return x, l.button.y - 58
	}
	return x, l.button.y - 88
}

func (a *app) drawPond(l welcomeLayout) {
	p := &a.welcome.pond
	water := p.scene(a, l)
	a.win.drawPond(water, p.shapes)
}

func (a *app) drawWelcome() {
	w := a.welcome
	l := a.welcomeLayout()
	a.strip = a.welcomeBar()
	a.win.setFrameAreas(a.strip.drag, box{}, box{})

	hit := l.hit(a.mx, a.my, len(w.projects))
	if w.pending != nil || a.dialog == "ssh" || a.drag == "recent" {
		hit = 0
	}
	x, y := l.duckCenter()
	duck := iconStartDuck
	if l.compact {
		duck = iconWelcomeDuck
	}
	if a.win.pondProgram != 0 {
		a.drawPond(l)
	}
	a.drawButtons()
	if a.lightBackground() {
		shadow, offset := iconStartShadow, 5
		if l.compact {
			shadow, offset = iconWelcomeShadow, 3
		}
		a.icon(shadow, x+offset, y+offset, a.teal.mix(a.fg, 140))
	}
	a.logo(duck, x, y)
	button := func(id int, b box, icon symbol, label string) {
		over := hit == id
		base, fg := a.buttonBase(over), a.fg
		if id == welcomeFolder {
			base, fg = a.blue, a.bg
			if over {
				base = base.mix(a.fg, 42)
			}
		}
		if w.selected == id {
			a.focusRing(b, 9)
		}
		a.buttonFace(b, 9, base, over && w.pressed == id)
		a.iconLabel(b, icon, label, fg)
	}
	button(welcomeFolder, l.button, iconFolder, "Open folder")
	button(welcomeRemote, l.remote, iconQuickOpen, "Open remote")

	if len(w.projects) > 0 {
		a.drawRecent(l, hit)
	}
	a.note(a.w-12-a.width(&a.small, appVersion), a.h-12, appVersion, a.bg)
	if a.dialog == "ssh" {
		a.drawRemoteDialog()
		return
	}
	if w.pending != nil && w.progressAt.IsZero() && w.cancelRemote == nil {
		a.note(x-a.width(&a.small, "Opening…")/2, l.remote.y+l.remote.h+21, "Opening…", a.dim)
	}
	if w.message != "" {
		a.fill(0, a.h-30, a.w, 30, a.bg)
		text := a.fitName(&a.ui, w.message, a.w-50)
		a.text((a.w-a.width(&a.ui, text))/2, a.h-12, text, a.red)
	}
}

func (a *app) drawRecent(l welcomeLayout, hit int) {
	w := a.welcome
	d := l.divider
	a.fill(d.x, d.y, d.w, d.h, a.border)
	list := l.list
	a.label(&a.heading, l.headingX, list.y-20, recentTitle, a.fg)
	if b := l.reopen; b.w > 0 {
		over := hit == welcomeEdited
		if w.selected == welcomeEdited {
			a.focusRing(b, 7)
		}
		a.buttonFace(b, 7, a.buttonBase(over), over && w.pressed == welcomeEdited)
		const label = "Reopen edited"
		a.text(b.x+(b.w-a.width(&a.ui, label))/2, b.y+b.h/2+5, label, a.fg)
	}
	a.clip = list
	for i, item := range w.projects {
		row := box{list.x, list.y + i*recentHeight - l.offset, list.w - 6, recentHeight}
		if row.y+row.h <= list.y || row.y >= list.y+list.h {
			continue
		}
		id := firstRecent + i
		active := id == hit || id == w.selected
		if active {
			a.menuHighlight(row.inset(1), a.blue, w.selected == id, w.pressed == id)
		}
		icon, color := iconFolder, a.dim
		if item.remote {
			icon, color = iconQuickOpen, a.teal
		}
		if active {
			color = a.blue
		}
		cx, cy := row.x+21, row.y+recentHeight/2
		a.icon(icon, cx, cy, color)
		if item.edited {
			a.rounded(box{cx + 3, cy - 11, 10, 10}, 5, a.bg)
			a.icon(iconDot, cx+8, cy-6, a.blue)
		}
		x, width := row.x+42, row.w-56
		title := &a.files
		if a.prefs.FontSize < 14 || a.prefs.FontSize > 18 {
			title = &a.ui
		}
		a.label(title, x, cy-5, a.fitName(title, item.name, width), a.fg)
		path := item.root
		if item.remote {
			path = strings.TrimPrefix(path, "ssh://")
			if host, rest, found := strings.Cut(path, "/"); found {
				prefix := host + "/"
				if room := width - a.width(&a.ui, prefix); room > 40 {
					path = prefix + a.fitLabel(&a.ui, rest, room, ellipsisStart)
				}
			}
		}
		a.text(x, cy+15, a.fitName(&a.ui, path, width), a.dim)
	}
	a.full()
	active := a.drag == "recent" || w.pending == nil && a.dialog == "" && l.track.has(a.mx, a.my)
	a.drawScrollbar(l.recent, l.track.x+l.track.w, active)
}

func (a *app) welcomeEvent(e event) int {
	a.arrow.input(e)
	if e.kind == evDown {
		a.stopScroll()
	} else if e.kind == evKey {
		a.stopWheel()
	}
	w := a.welcome
	if e.kind == evMouse && (e.x != a.mx || e.y != a.my) ||
		e.kind == evKey || e.kind == evDown || e.kind == evWheel || e.kind == evText {
		w.pond.until = time.Now().Add(pondIdle)
	}
	l := a.welcomeLayout()
	n := len(w.projects)
	if e.kind != evMouse {
		a.paint = true
	}
	if a.prefs.customKeys() {
		a.syncKeyboard()
		defer a.syncKeyboard()
		switch e.kind {
		case evKey:
			if a.profileKey(&e) {
				return 0
			}
		case evText:
			if a.profileText(e.key) {
				return 0
			}
		case evWindow:
			if e.button == focusLost {
				a.keys.resetFocus()
			}
		}
	}
	if a.dialog == "ssh" && e.kind != evWindow && e.kind != evQuit {
		return a.remoteDialogEvent(e)
	}
	switch e.kind {
	case evQuit:
		a.quit = true
	case evWindow:
		switch e.button {
		case windowClose:
			a.quit = true
		case windowHidden, windowMini:
			w.pond.hidden = true
		case windowShown, windowRestore:
			w.pond.hidden = false
			w.pond.until = time.Now().Add(pondIdle)
		case focusGained:
			if !a.focused && w.pending == nil && w.refresh == nil {
				// Another window may have saved or edited a project.
				ch := make(chan []recentProject, 1)
				w.refresh = ch
				go func() {
					list, _ := loadRecent()
					ch <- list
				}()
			}
			a.focused = true
			w.pond.until = time.Now().Add(pondIdle)
			a.blink.restart()
		case focusLost:
			a.focused = false
			a.dialogPressed, a.drag = noPart, ""
			fallthrough
		case mouseLeave:
			a.mx, a.my = -1, -1
			a.pressed, w.pressed = noButton, 0
		}
	case evKey:
		if e.key == "Escape" || e.ctrl && (e.key == "Q" || e.key == "W") {
			a.quit = true
			return 0
		}
		if w.pending != nil || a.drag == "recent" {
			return 0
		}
		switch {
		case e.ctrl && e.key == "O":
			return welcomeFolder
		case e.key == "Return" || e.key == "Keypad Enter" || e.key == "Space":
			return max(welcomeFolder, w.selected)
		case e.key == "Up" || e.key == "Tab" && e.shift:
			w.selected--
			if w.selected < welcomeFolder {
				w.selected = firstRecent + n - 1
			}
			if w.selected == welcomeEdited && l.reopen.w == 0 {
				w.selected = welcomeRemote
			}
		case e.key == "Down" || e.key == "Tab":
			w.selected = w.selected%(firstRecent+n-1) + 1
			if w.selected == welcomeEdited && l.reopen.w == 0 {
				w.selected = w.selected%(firstRecent+n-1) + 1
			}
		default:
			return 0
		}
		a.mx, a.my = -1, -1
		if w.selected >= firstRecent {
			a.revealRow(l.recent, w.selected-firstRecent, 0)
		}
	case evWheel:
		a.scrollTo(l.recent, l.recent.destination()-e.dy*a.prefs.wheelDistance(e, recentHeight))
	case evMouse, evDown, evUp:
		hit := l.hit(e.x, e.y, n)
		button := a.strip.hit(e.x, e.y)
		onTrack := l.track.has(e.x, e.y)
		a.paint = a.paint || w.selected != 0 || hit != l.hit(a.mx, a.my, n) ||
			button != a.strip.hit(a.mx, a.my) || onTrack != l.track.has(a.mx, a.my)
		a.mx, a.my = e.x, e.y
		w.selected = 0
		if a.drag == "recent" {
			if e.kind == evMouse {
				a.dragList(l.recent, e.y)
				a.paint = true
			}
			if e.kind != evUp || e.button != 1 {
				return 0
			}
			a.drag = ""
			e.kind = evMouse
		}
		if e.kind == evMouse {
			if button != noButton || hit != 0 && w.pending == nil {
				a.win.pointer(cursorHand)
			} else {
				a.win.pointer(cursorArrow)
			}
		} else if e.button == 1 {
			if e.kind == evDown {
				a.pressed, w.pressed = button, hit
				if onTrack && w.pending == nil {
					a.dragButton = e.button
					a.startDrag(l.recent, e.y, "recent")
				}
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
	result := openProjectContext(ctx, root, false)
	if errors.Is(result.err, os.ErrNotExist) && filepath.IsAbs(root) {
		return projectResult{err: errors.New("Folder not found · " + root)}
	}
	return result
}

// Start the oldest projects first so the most recent one keeps this
// window. Leave the welcome screen available to report any failed opens.
func reopenEdited(ctx context.Context, projects []recentProject, launch func(context.Context, []string) error) projectResult {
	var edited []recentProject
	for _, p := range projects {
		if p.edited {
			edited = append(edited, p)
		}
	}
	var failures []error
	for i := len(edited) - 1; i >= 0; i-- {
		if ctx.Err() != nil {
			return projectResult{}
		}
		p := edited[i]
		if i == 0 && len(failures) == 0 {
			return openWelcomeFolder(ctx, p.root)
		}
		// The command line also accepts files. Don't open a replacement
		// file in a different session if a project directory disappeared.
		if !p.remote {
			if info, err := os.Stat(p.root); err != nil || !info.IsDir() {
				failures = append(failures, fmt.Errorf("Folder unavailable · %s", p.root))
				continue
			}
		}
		if err := launch(ctx, []string{"--", p.root}); err != nil {
			failures = append(failures, fmt.Errorf("%s · %w", p.name, err))
		}
	}
	return projectResult{err: errors.Join(failures...)}
}

func (a *app) chooseProject(ctx context.Context, id int) {
	w := a.welcome
	if w.pending != nil {
		return
	}
	w.message = ""
	var root string
	var projects []recentProject
	var err error
	// AppKit and the Windows shell run modal dialogs on the window thread.
	native := runtime.GOOS == "darwin" || runtime.GOOS == "windows"
	switch id {
	case welcomeRemote:
		if a.dialog != "ssh" {
			a.dialog, a.focus, a.closeFocus = "ssh", "dialog", noPart
			a.field = input{}
			a.blink.restart()
			w.selected = 0
			a.paint = true
			return
		}
		root = strings.TrimSpace(a.field.text)
		if _, err := parseSSH(root); err != nil {
			w.message = "Enter an SSH URL with an absolute folder path and no password."
			a.focus, a.paint = "dialog", true
			return
		}
		ctx, w.cancelRemote = context.WithCancel(ctx)
		a.focus, a.drag, a.closeFocus = "connecting", "", noPart
	case welcomeFolder:
		if native {
			root, err = a.win.pickFolder(ctx)
		}
	case welcomeEdited:
		projects = w.projects
	default:
		root = w.projects[id-firstRecent].root
	}
	done := make(chan projectResult, 1)
	w.pending = done
	w.progressAt = time.Now().Add(150 * time.Millisecond)
	go func() {
		if id == welcomeEdited {
			done <- reopenEdited(ctx, projects, launchWindow)
			return
		}
		if id == welcomeFolder && !native {
			root, err = a.win.pickFolder(ctx)
		}
		if err != nil {
			done <- projectResult{err: err}
			return
		}
		done <- openWelcomeFolder(ctx, root)
	}()
}

func (a *app) finishWelcomeOpen(result projectResult) *session {
	w := a.welcome
	w.pending = nil
	a.paint = true
	if cancel := w.cancelRemote; cancel != nil {
		w.cancelRemote = nil
		if a.dialog != "ssh" {
			// Cancellation and a successful connection can race.
			if result.session != nil {
				result.session.close()
			}
			return nil
		}
		if result.err != nil {
			cancel()
			a.focus = "dialog"
			a.blink.restart()
			// The field already shows the URL. Keep the error itself visible.
			if e, ok := result.err.(*os.PathError); ok && strings.HasPrefix(e.Path, "ssh:") {
				result.err = e.Err
			}
		} else {
			a.dismissRemote()
		}
	}
	if result.raised {
		a.quit = true
	} else if result.err != nil {
		w.message = strings.Join(strings.Fields(result.err.Error()), " ")
	}
	return result.session
}

// The welcome screen owns no project, file watcher, draft log or search.
func (a *app) waitForProject(ctx context.Context, cancel context.CancelFunc, stop <-chan os.Signal) bool {
	w := a.welcome
	for !a.quit {
		select {
		case <-stop:
			a.quit = true
			continue
		case list := <-w.refresh:
			w.refresh = nil
			if w.pending == nil && a.drag == "" && w.pressed == 0 {
				w.projects = list
				w.selected = 0
				a.paint = true
			}
			continue
		case result := <-w.pending:
			if s := a.finishWelcomeOpen(result); s != nil {
				font := a.Font
				a.stopScroll()
				a.session = s
				a.welcome = nil
				a.welcomeDuck = nil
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
			continue
		default:
		}
		if w.pending != nil && !w.progressAt.IsZero() && time.Now().After(w.progressAt) {
			w.progressAt = time.Time{}
			a.paint = true
		}
		now := time.Now()
		a.animateScroll(now)
		active := a.win.pondProgram != 0 && !a.win.softwareGL && a.focused && a.dialog == "" && w.pending == nil
		animate := w.pond.advance(now, active)
		if animate && !a.paint && !a.splitFrame {
			a.replayFrame()
		} else {
			a.paint = a.paint || animate
			a.paintFrame(now)
		}
		now = time.Now()
		timeout := a.inputTimeout(500, now)
		if a.scrolling() {
			timeout = 1
		}
		if !w.pond.next.IsZero() {
			remaining := w.pond.next.Sub(now)
			timeout = min(timeout, max(0, int((remaining+time.Millisecond-1)/time.Millisecond)))
		}
		if w.pending != nil || w.refresh != nil {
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
