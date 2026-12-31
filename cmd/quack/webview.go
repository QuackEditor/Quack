package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/webframe"
)

const (
	webTab = iota
	webSide
	webCapacity = extbridge.WebFrameBytes
)

type webClient struct {
	ctx    context.Context
	cancel context.CancelFunc
	in     chan webEvent
	out    chan string
	fonts  webframe.Fonts
}

type webEvent struct {
	line   string
	pixels []byte
	err    error
}

func (c *webClient) post(e webEvent) bool {
	select {
	case <-c.ctx.Done():
		return false
	case c.in <- e:
		postWake()
		return true
	}
}

type webPane struct {
	extension       *extensionWeb
	id              int // low bit selects shared buffer, remaining bits distinguish reopens
	cursor          int
	texture         uint32
	texW, texH      int
	area, pixels    box // logical controls and snapped framebuffer bounds
	viewport        webViewport
	resizing        bool // divider drag waiting for a matching layout
	opened, focused bool
	indicator       webIndicator
}

type webViews struct {
	panes             [2]*webPane      // selected browser tab and right sidebar
	live              map[int]*webPane // includes background tabs
	client            *webClient
	generation, focus int
	width, requested  int
	panelHeight       int // visible bottom panel while a tab resize is pending
	commandRow        position
	state, detail     string

	fadeAt      time.Time
	fading      bool
	hover       *webPane
	resizeHover bool
	repaint     bool // texture changed, reuse the previous draw list
}

func (a *app) createWeb(slot int, ext *extensionWeb) *webPane {
	v := &a.web
	// Prefer separate frame buffers for the two visible pages. After a
	// move they may share one, in which case the helper queues their frames.
	buffer := slot
	if other := v.panes[1-slot]; other != nil {
		buffer = 1 - other.id%2
	}
	v.generation++
	p := &webPane{id: 2*v.generation + buffer, extension: ext}
	if v.live == nil {
		v.live = make(map[int]*webPane)
	}
	v.live[p.id] = p
	if slot == webSide {
		a.EmptyRightSidebar = false
		v.panes[webSide] = p
	}
	if v.client == nil {
		v.start()
	}
	return p
}

func (v *webViews) selectTab(p *webPane) {
	old := v.panes[webTab]
	if old == p {
		return
	}
	if old != nil {
		if old == v.hover {
			v.leave()
		}
		if old.focused {
			v.send(old.id, "focus 0")
			old.focused = false
		}
		if old.opened && old.area.w > 0 {
			v.send(old.id, "hide")
		}
		old.resizing = false
		old.indicator = webIndicator{}
		old.visibility(false)
		old.area, old.pixels, old.viewport = box{}, box{}, webViewport{}
	}
	v.panes[webTab] = p
}

func (a *app) webTabIndex(p *webPane) int {
	for i, t := range a.Tabs {
		if t.page != nil && t.page.web == p {
			return i
		}
	}
	return -1
}

func newWebTab(p *webPane) *tab {
	w := p.extension
	return &tab{Name: "\x00webview:" + w.owner.ID + ":" + w.name, Title: w.title, Untitled: true, page: &extensionPage{web: p, title: w.title}}
}

func (a *app) revealWeb(p *webPane) {
	if p == a.web.panes[webSide] {
		a.RightSidebarHidden, a.EmptyRightSidebar = false, false
		a.focusWeb(webSide)
		return
	}
	i := a.webTabIndex(p)
	if i < 0 {
		i = a.insertTabs(newWebTab(p))
	}
	a.showTab(i)
}

func (a *app) closeWeb(p *webPane) {
	v := &a.web
	for slot, shown := range v.panes {
		if shown != p {
			continue
		}
		if (a.drag == "web" && v.focus == slot) || (slot == webSide && (a.drag == "webResize" || a.drag == "corner" && a.corner.right)) {
			a.drag = ""
		}
		if v.focus == slot && a.focus == "web" {
			a.focus = "code"
		}
		v.panes[slot] = nil
	}
	if v.hover == p {
		v.hover = nil
	}
	if p.opened {
		v.send(p.id, "close")
	}
	p.release()
	delete(v.live, p.id)
	p.extension.dispose(p.id)
	for id, r := range a.extensions.runs {
		if r.web == p {
			delete(a.extensions.runs, id)
			a.cancelExtension(id)
		}
	}
	if len(v.live) == 0 {
		width := v.requested
		v.stop()
		if a.pendingWebSide() {
			v.requested = width
		}
	}
	a.paint = true
}

func (v *webViews) stop() {
	if v.client != nil {
		v.client.cancel()
	}
	for _, p := range v.live {
		p.extension.dispose(p.id)
		p.release()
	}
	*v = webViews{generation: v.generation}
}

func (v *webViews) start() {
	if v.client != nil {
		v.client.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &webClient{ctx: ctx, cancel: cancel, in: make(chan webEvent, 32), out: make(chan string, 256)}
	v.client = c
	v.state, v.detail = "starting", "Starting WebView…"
	go func() {
		if err := c.run(); err != nil {
			c.post(webEvent{err: err})
		}
	}()
}

func (v *webViews) fail(err error) {
	v.client.cancel()
	v.repaint = true
	v.state, v.detail = "error", err.Error()

	fmt.Fprintln(os.Stderr, "WebView:", err)
	for _, p := range v.live {
		p.release()
		p.indicator = webIndicator{}
		p.opened, p.focused = false, false
		p.cursor = cursorArrow
		p.extension.ready = false
		p.extension.theme = webTheme{}
	}
}

// Never wait for a slow or stopped browser in the event loop.
func (v *webViews) send(id int, op string) {
	if v.state != "ready" {
		return
	}
	select {
	case v.client.out <- strconv.Itoa(id) + " " + op:
	default:
		v.fail(fmt.Errorf("WebView stopped responding"))
		postWake()
	}
}

func (v *webViews) sendText(p *webPane, op, s string) {
	if s != "" {
		v.send(p.id, op+" "+base64.StdEncoding.EncodeToString([]byte(s)))
	}
}

func (a *app) pollWeb() {
	v := &a.web
	// A failed or cancelled restore can leave a browser without a pane.
	if len(v.live) == 0 && len(a.extensions.reopen) == 0 {
		v.stop()
		return
	}
	// Limit work to the notifications already queued when the tick began.
	for range len(v.client.in) {
		e := <-v.client.in
		if v.state == "error" {
			continue
		}
		if e.err != nil {
			a.paint = true
			v.fail(e.err)
			return
		}
		op, args, _ := strings.Cut(e.line, " ")
		if op != "frame" && op != "cursor" && (op != "ready" || len(v.live) != 0) {
			a.paint = true
		}
		switch op {
		case "ready":
			v.state, v.detail = "ready", "Loading…"
			if len(v.live) == 0 {
				// Prepare fonts while waiting for HTML without repainting an empty pane.
				a.syncWebFonts()
			}
		case "frame", "copy", "message", "cursor":
			s, data, ok := strings.Cut(args, " ")
			id, err := strconv.Atoi(s)
			if !ok || err != nil || id < 0 {
				continue
			}
			buffer := id % 2
			p := v.live[id]
			if op == "frame" {
				var w, h int
				if p != nil && p.area.w > 0 {
					if _, err := fmt.Sscan(data, &w, &h); err != nil || w <= 0 || h <= 0 || w > webCapacity/4/h || len(e.pixels) != 2*webCapacity {
						a.paint = true
						v.fail(fmt.Errorf("Invalid WebView frame"))
						return
					}
					if p.useFrame(w, h) {
						if !a.win.webProgram {
							// The new program needs a full batch with fresh uniforms.
							a.paint = true
							if err := a.win.editorProgram(true); err != nil {
								v.fail(err)
								return
							}
						}
						a.scheduleWebFrame(p)
						exact := w == p.viewport.w && h == p.viewport.h
						slot := webTab
						if p == v.panes[webSide] {
							slot = webSide
						}
						if _, rest, ok := strings.Cut(data, " "); exact && ok {
							if _, extra, ok := strings.Cut(rest, " "); ok {
								p.indicator.read(extra, time.Now())
							}
						}
						p.upload(slot, w, h, e.pixels[buffer*webCapacity:][:w*h*4])
					}
				}
				v.send(id, "ack")
				continue
			}
			if p == nil {
				continue
			}
			if op == "cursor" {
				p.cursor = webCursor(data)
				// Late replies may update the pane cache, but only the hovered
				// page owns the system cursor.
				if v.hover == p && p.area.w > 0 && a.win != nil && !a.popupOrDialog() {
					a.win.pointer(p.cursor)
				}
				continue
			}
			b, err := base64.StdEncoding.DecodeString(data)
			if err != nil {
				continue
			}
			if op == "message" {
				a.webMessage(p, b)
			} else if op == "copy" {
				if a.webInput() == p {
					copyText(string(b))
				}
			}
		}
	}
}

func (a *app) scheduleWebFrame(p *webPane) {
	if a.settingsWindow() {
		// The replay buffer belongs to Settings. The WebView's new colors
		// arrive after the editor has already drawn the theme change.
		a.settings.refreshParent = true
		a.paint = true
	} else if p.texture == 0 || p.resizing {
		// A drag advances the divider together with the texture.
		a.paint = true
	} else {
		a.web.repaint = true
	}
}

// Keep reflowing during a drag even when every frame arrives one size
// behind. After a reversal, don't replace a better fit with a late frame.
func (p *webPane) useFrame(w, h int) bool {
	v := p.viewport
	if w == v.w && h == v.h {
		return true
	}
	return p.texture != 0 && abs(w-v.w)+abs(h-v.h) < abs(p.texW-v.w)+abs(p.texH-v.h)
}

const (
	webBar              = panelHeaderHeight
	defaultWebSideWidth = 360
)

func (a *app) webSideWidth(window int) int {
	available := max(0, window-a.Width)
	return min(max(230, a.web.requested), max(available/3, available-300))
}

func (a *app) webSidePixels(window, width int) box {
	top := a.barHeight() + webBar
	return a.webPixels(box{window - width + 1, top, width - 1, a.contentBottom() - top})
}

// Start layout on drag or double-click, before the next editor paint. Keep the existing
// divider and sidebar together until a new texture is available.
func (a *app) resizeWebSide(width int) {
	v := &a.web
	v.requested = max(230, width)
	window := a.windowWidth()
	a.requestWebResize(v.panes[webSide], a.webSidePixels(window, a.webSideWidth(window)))
}

func (a *app) webTabArea() box {
	top := a.barHeight() + webBar
	return box{a.Width, top, a.w - a.Width, a.editorBottom() - top}
}

func (a *app) visibleWebTab() *webPane {
	p := a.web.panes[webTab]
	if p == nil || p.area.w == 0 || a.settings != nil || a.welcome != nil {
		return nil
	}
	if page := a.page(); page == nil || page.web != p {
		return nil
	}
	return p
}

// Request both dimensions together on a corner drag. Keep hit testing on
// the displayed frame until layoutSidebars applies the new shares.
func (a *app) resizeWebTab() bool {
	p := a.visibleWebTab()
	if p == nil {
		return false
	}
	a.web.panelHeight = 0
	if a.Width > 0 {
		a.fitSidebar()
	}
	a.requestWebResize(p, a.webPixels(a.webTabArea()))
	if p.resizing {
		a.Width = p.area.x
		a.web.panelHeight = a.contentBottom() - p.area.y - p.area.h
	}
	return p.resizing
}

func (a *app) requestWebResize(p *webPane, r box) {
	v := &a.web
	if p == nil || p.texture == 0 || !p.opened || v.state != "ready" {
		return
	}
	size := webSize(r, a.scale)
	if size.w <= 0 || size.h <= 0 || size.w != r.w || size.h != r.h {
		p.resizing = false
		return
	}
	if size == p.viewport {
		return
	}
	p.viewport, p.resizing = size, true
	p.indicator = webIndicator{}
	v.send(p.id, fmt.Sprintf("size %d %d %.5f 1", size.w, size.h, size.zoom))
}

// Invert the snapped edges from the actual texture dimensions, including
// a clipped last framebuffer column. Drop the hold if the layout changed.
func (a *app) webResizeEdges(p *webPane, target box) (left, bottom int) {
	x, y := target.x+target.w-p.texW, target.y+p.texH
	left, bottom = a.logical(x), a.logical(y)
	p.resizing = p.texture != 0 && (p.texW != target.w || p.texH != target.h) &&
		p.viewport == webSize(target, a.scale) && a.px(left) == x && a.px(bottom) == y
	return
}

func (a *app) reserveWebTab() {
	p := a.web.panes[webTab]
	if p == nil || !p.resizing {
		return
	}
	if a.visibleWebTab() == nil {
		p.resizing = false
		return
	}
	left, bottom := a.webResizeEdges(p, a.webPixels(a.webTabArea()))
	height := a.contentBottom() - bottom
	_, least, most := a.problemsLimits()
	p.resizing = p.resizing && (left == a.Width || left >= minSidebarWidth && left <= a.maxSidebarWidth()) &&
		(bottom == a.editorBottom() || a.problemsHeight() > 0 && height >= least && height <= most)
	if p.resizing {
		a.Width, a.web.panelHeight = left, height
	}
}

// Reserve the right column before laying out the ordinary editor. The window
// controls, tab strip and status bar still use the full width.
func (a *app) reserveWebSide() {
	v := &a.web
	v.width = 0
	if a.settings == nil && a.welcome == nil && a.panelVisible(rightPanelButton) {
		if v.requested == 0 {
			v.requested = defaultWebSideWidth
		}
		// Leave 300 pixels for editing when possible. On narrow windows
		// let Ombrine use up to a third of the remaining space.
		v.width = a.webSideWidth(a.w)
		if p := v.panes[webSide]; p != nil && p.resizing {
			target := a.webSidePixels(a.w, v.width)
			left, _ := a.webResizeEdges(p, target)
			width := a.w + 1 - left
			p.resizing = p.resizing && p.texH == target.h && width > 1 && width <= a.w-a.Width
			if p.resizing {
				v.width = width
			}
		}
		a.w -= v.width
	}
}

type webViewport struct {
	w, h int
	zoom float64
}

// Use the same rounded edges for Ombrine and GL. The logical window size rounds
// up, so the last column or row can extend beyond the actual framebuffer.
func (a *app) webPixels(area box) box {
	r := a.rect(area)
	if a.win != nil && a.win.pixelW > 0 && a.win.pixelH > 0 {
		r.w = min(r.w, a.win.pixelW-r.x)
		r.h = min(r.h, a.win.pixelH-r.y)
	}
	return r
}

func webSize(r box, s scale) webViewport {
	v := webViewport{r.w, r.h, float64(s)}
	// Only oversized views need a lower resolution shared frame.
	if n := r.w * r.h; n > webCapacity/4 {
		f := math.Sqrt(float64(webCapacity/4) / float64(n))
		v.w, v.h = max(1, int(float64(r.w)*f)), max(1, int(float64(r.h)*f))
		v.zoom *= f
	}
	return v
}

func (a *app) syncWebFonts() {
	v := &a.web
	if a.settings == nil && a.welcome == nil && v.state == "ready" && a.painter != nil {
		f := a.systemFonts
		files := webframe.Fonts{Sans: f.uiFile, Mono: f.path}
		if f.strong != nil {
			files.Bold = f.boldFile
		}
		if files != v.client.fonts {
			v.client.fonts = files
			// The helper's working directory is the filesystem root.
			files.Sans, files.Mono, files.Bold = webFontPath(files.Sans), webFontPath(files.Mono), webFontPath(files.Bold)
			v.send(0, "fonts "+string(extbridge.Data(files)))
		}
	}
}

func (a *app) layoutWeb() {
	v := &a.web
	if v.client == nil {
		return
	}
	active := a.settings == nil && a.welcome == nil
	a.syncWebFonts()
	page := a.page()
	if page != nil && page.web != nil {
		v.selectTab(page.web)
	}
	for slot, p := range v.panes {
		if p == nil {
			continue
		}
		var area box
		top := a.barHeight() + webBar
		if active {
			if slot == webSide {
				area = box{a.w + 1, top, v.width - 1, a.contentBottom() - top}
			} else if page != nil && page.web == p {
				area = a.webTabArea()
			}
		}
		pixels := a.webPixels(area)
		if pixels.w <= 0 || pixels.h <= 0 {
			area, pixels = box{}, box{}
		}
		old := p.viewport
		p.area, p.pixels = area, pixels
		p.visibility(area.w > 0)
		if area.w == 0 {
			p.resizing = false
		}
		if !p.resizing {
			p.viewport = webSize(pixels, a.scale)
		}
		if old != p.viewport {
			p.indicator = webIndicator{}
		}
		if v.state == "ready" {
			a.updateWebTheme(p)
			if area.w > 0 {
				if size := p.viewport; !p.opened || size != old {
					v.send(p.id, fmt.Sprintf("size %d %d %.5f 1", size.w, size.h, size.zoom))
					if !p.opened {
						p.opened = true
						v.send(p.id, "html "+p.extension.html+" "+a.webThemePacket(p.extension))
					}
				}
			} else if old.w > 0 && p.opened {
				v.send(p.id, "hide")
			}
			focused := a.focused && area.w > 0 && a.webInput() == p
			if focused != p.focused {
				p.focused = focused
				if focused {
					v.send(p.id, "focus 1")
				} else {
					v.send(p.id, "focus 0")
				}
			}
		}
	}
}

func (a *app) drawWebHandle(right int) {
	top, bottom := a.barHeight(), a.contentBottom()
	if a.corner.active() && a.corner.right || a.drag == "webResize" || a.web.resizeHover && !a.popupOrDialog() {
		a.highlightSidebarHandle(a.drawX(right)-1, top, bottom)
		return
	}
	// The reserved logical column can span more than one device pixel.
	a.fill(right-1, top, 1, bottom-top, a.pane)
	a.rightLine(right, top, bottom-top, a.border)
}

func (a *app) drawWebSide() {
	if a.web.width == 0 {
		return
	}
	b := a.rightSidebarLayout()
	a.w += a.web.width
	a.full()
	if a.web.panes[webSide] == nil {
		a.fillBox(b, a.pane)
		h := a.beginPanelHeader(b)
		label := "Choose command…"
		if a.pendingWebSide() {
			label = "Opening…"
		}
		a.note(b.x+12, h.mid+4, a.fitName(&a.small, label, max(0, b.w-panelHeaderHeight-18)), a.fg)
		h.finishWithClose()
		if !a.pendingWebSide() {
			a.drawSidebarCommands(a.sidebarCommandLayout(b))
		}
	} else {
		a.drawWeb(webSide)
	}
	a.full()
	a.drawWebHandle(b.x)
	a.w -= a.web.width
	a.full()
}

func (p *webPane) controls() (titleBox, move, close, action box) {
	b := p.area
	y := b.y - webBar
	close = panelClose(box{b.x, y, b.w, webBar})
	move = box{close.x - close.w, y, close.w, webBar}
	titleBox = box{b.x, y, move.x - b.x, webBar}
	action = box{b.x + (b.w-164)/2, b.y + b.h/2 + 12, 164, 32}
	return
}

func (a *app) drawWebTexture(slot int, p *webPane) {
	r := p.pixels
	// Only the shared memory cap changes the pixel scale. Pass the
	// requested resolution so a late frame keeps its native proportions.
	var resolution ink
	if !p.resizing && (r.w != p.viewport.w || r.h != p.viewport.h) {
		resolution = ink(p.viewport.w)<<16 | ink(p.viewport.h)
	}
	a.emit(r.x, r.y, r.w, r.h, -4-slot, 0, resolution)
}

func (a *app) drawWeb(slot int) {
	v := &a.web
	p := v.panes[slot]
	if p == nil || p.area.w == 0 {
		return
	}
	b := p.area
	titleBox, move, _, action := p.controls()
	a.full()
	h := a.beginPanelHeader(box{b.x, titleBox.y, b.w, webBar})
	icon := iconMoveToTab
	if slot == webTab {
		icon = iconDockRight
	}
	a.note(titleBox.x+10, h.mid+4, a.fitName(&a.small, p.extension.title, max(0, titleBox.w-16)), a.fg)
	a.toolIcon(move, icon, a.overTool(move), false)
	h.finishWithClose()
	if p.texture != 0 {
		p.bindTexture(slot)
		a.drawWebTexture(slot, p)
		// Reserve two instanced, normally invisible thumbs. The frame can
		// replay with new positions and opacity without rebuilding the editor.
		for axis := range 2 {
			a.emit(p.pixels.x, p.pixels.y, p.pixels.w, p.pixels.h, -6-2*slot-axis, max(2, a.px(4)), a.fg.opacity(130))
		}
		a.win.webThumbs(slot, p, max(2, a.px(4)))
		return
	}
	a.fillBox(b, a.bg)
	a.clip = b
	title, button := "WebView", ""
	if v.state == "error" {
		title, button = "WebView unavailable", "Retry"
	}
	lines := a.wrapLabel(&a.small, v.detail, max(1, b.w-24))
	y := b.y + b.h/2 - 28 - (len(lines)-1)*18
	a.toolText(box{b.x + 4, y - 24, b.w - 8, 24}, title, false, a.fg)
	for _, line := range lines {
		a.toolText(box{b.x + 4, y, b.w - 8, 24}, line, false, a.dim)
		y += 18
	}
	if button != "" {
		fg := a.actionFace(action, actionRadius, chosenAction(true), a.overTool(action), false)
		a.toolText(action, button, false, fg)
	}
	a.full()
}

func (a *app) rightSidebarLayout() box {
	return box{a.w + 1, a.barHeight(), a.web.width - 1, a.contentBottom() - a.barHeight()}
}

func (a *app) sidebarCommandLayout(b box) commandLayout {
	n := len(a.extensions.sidebarCommands)
	if a.remote != nil || a.pendingWebSide() {
		n = 0
	}
	list := box{b.x + 6, b.y + webBar, b.w - 12, max(0, b.h-webBar)}
	l := commandLayout{list: list, scroll: scrollList{
		header: list.y, height: list.h, pad: 6, stride: commandHeight, count: n,
		pos: &a.web.commandRow, motion: &a.sideMotion,
	}}
	l.layoutRows(0)
	return l
}

func (a *app) drawSidebarCommands(l commandLayout) {
	s := l.scroll
	a.clip = l.list
	if s.count == 0 {
		msg := "No sidebar commands"
		if a.remote != nil {
			msg = "Extensions unavailable over SSH"
		} else if a.extensions.scanning != nil {
			msg = "Loading extensions…"
		}
		a.note(l.list.x+6, l.list.y+24, a.fitName(&a.small, msg, l.list.w-12), a.dim)
		return
	}
	a.extensions.catalog.initImages()
	a.shiftY = s.shift(a.scale)
	for i := s.index(l.list.y); i < s.count; i++ {
		r := box{l.list.x, s.origin() + i*s.stride, l.list.w, s.stride}
		if r.y >= l.list.y+l.list.h {
			break
		}
		c := a.extensions.sidebarCommands[i]
		a.commandRow(r, r.x+40, c.name, "", a.overTool(r) && l.list.has(a.mx, a.my), false, false)
		a.installedIcon(box{r.x + 10, r.y + (r.h-20)/2, 20, 20}, c.ext)
	}
	a.shiftY = scrollShift{}
	if l.track.w > 0 {
		a.clip = l.track
		a.drawScrollbar(l.scrollbar(), l.track.x+l.track.w, a.drag == "sidebarCommands" || l.track.has(a.mx, a.my))
	}
}
