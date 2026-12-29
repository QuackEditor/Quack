package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
)

var errWebSandbox = errors.New("Bubblewrap could not start the sandbox. On Ubuntu, check AppArmor.")

const webSandboxGuide = "https://github.com/QuackEditor/Quack/blob/main/docs/guide.md#webviews-on-ubuntu"

const (
	webTab = iota
	webSide
	webCapacity = 40 << 20 // bytes per shared frame, enough for 4K
)

type webClient struct {
	ctx    context.Context
	cancel context.CancelFunc
	in     chan webEvent
	out    chan string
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
	texture         uint32
	texW, texH      int
	area, pixels    box // logical controls and snapped framebuffer bounds
	viewport        webViewport
	opened, focused bool
}

type webViews struct {
	panes             [2]*webPane      // selected browser tab and right sidebar
	live              map[int]*webPane // includes background tabs
	client            *webClient
	generation, focus int
	width, requested  int
	state, detail     string
	sandboxHelp       bool
	hover             *webPane
	resizeHover       bool
	repaint           bool // texture changed, reuse the previous draw list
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
		v.panes[webSide] = p
	}
	if v.client == nil {
		v.start(false)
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
		if (a.drag == "web" && v.focus == slot) || (a.drag == "webResize" && slot == webSide) {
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
		v.stop()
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

func (v *webViews) start(download bool) {
	if v.client != nil {
		v.client.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &webClient{ctx: ctx, cancel: cancel, in: make(chan webEvent, 32), out: make(chan string, 256)}
	v.client = c
	v.sandboxHelp = false
	v.state, v.detail = "checking", "Checking WebView runtime…"
	if download {
		v.state, v.detail = "download", "Downloading WPE WebKit…"
	}
	go func() {
		if err := c.run(download); err != nil {
			c.post(webEvent{err: err})
		}
	}()
}

func (v *webViews) fail(err error) {
	v.client.cancel()
	v.repaint = true
	v.state, v.detail = "error", err.Error()
	v.sandboxHelp = errors.Is(err, errWebSandbox)
	fmt.Fprintln(os.Stderr, "WebView:", err)
	for _, p := range v.live {
		p.release()
		p.opened, p.focused = false, false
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
		if op != "frame" {
			a.paint = true
		}
		switch op {
		case "offer":
			v.state, v.detail = "offer", fmt.Sprintf("Nimbra · WPE WebKit · %.1f MB", float64(webDownloadSize())/1e6)
		case "progress":
			n, _ := strconv.Atoi(args)
			v.detail = fmt.Sprintf("Downloading WPE WebKit · %d%%", 100*n/int(webDownloadSize()))
		case "unpack":
			v.detail = "Installing WPE WebKit…"
		case "starting":
			v.state, v.detail = "starting", "Starting WebView…"
		case "ready":
			v.state, v.detail = "ready", "Loading…"
		case "frame", "copy", "message":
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
					// A resize can overtake a frame already in the pipe.
					if w == p.viewport.w && h == p.viewport.h {
						if w != p.texW || h != p.texH {
							a.paint = true
						} else {
							v.repaint = true
						}
						slot := webTab
						if p == v.panes[webSide] {
							slot = webSide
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

const webBar = toolHeight

// Reserve the right column before laying out the ordinary editor. The window
// controls and tab strip still use the full width.
func (a *app) reserveWebSide() {
	v := &a.web
	v.width = 0
	if v.client == nil {
		return
	}
	active := a.settings == nil && a.welcome == nil
	if active && v.panes[webSide] != nil {
		if v.requested == 0 {
			v.requested = 360
		}
		// Leave 300 pixels for editing when possible. On narrow windows
		// let WebKit use up to a third of the remaining space.
		available := max(0, a.w-a.Width)
		v.width = min(max(230, v.requested), max(available/3, available-300))
		a.w -= v.width
	}
}

type webViewport struct {
	w, h int
	zoom float64
}

// Use the same rounded edges for WPE and GL. The logical window size rounds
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

func (a *app) layoutWeb() {
	v := &a.web
	if v.client == nil {
		return
	}
	active := a.settings == nil && a.welcome == nil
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
				area = box{a.w + 1, top, v.width - 1, a.h - top}
			} else if page != nil && page.web == p {
				area = box{a.Width, top, a.w - a.Width, a.editorBottom() - top}
			}
		}
		pixels := a.webPixels(area)
		if pixels.w <= 0 || pixels.h <= 0 {
			area, pixels = box{}, box{}
		}
		old := p.viewport
		p.area, p.pixels = area, pixels
		p.visibility(area.w > 0)
		p.viewport = webSize(pixels, a.scale)
		if v.state == "ready" {
			a.updateWebTheme(p)
			if area.w > 0 {
				if size := p.viewport; !p.opened || size != old {
					v.send(p.id, fmt.Sprintf("size %d %d %.5f 1", size.w, size.h, size.zoom))
					if !p.opened {
						p.opened = true
						v.send(p.id, "html "+p.extension.html)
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
	top := a.barHeight()
	if a.drag == "webResize" || a.web.resizeHover && !a.popupOrDialog() {
		a.highlightSidebarHandle(a.drawX(right)-1, top, a.h)
		return
	}
	// The reserved logical column can span more than one device pixel.
	a.fill(right-1, top, 1, a.h-top, a.pane)
	a.rightLine(right, top, a.h-top, a.border)
}

func (a *app) drawWebSide() {
	if a.web.width == 0 {
		return
	}
	a.w += a.web.width
	a.full()
	a.drawWeb(webSide)
	if p := a.web.panes[webSide]; p != nil && p.area.w > 0 {
		a.full()
		a.drawWebHandle(p.area.x)
	}
	a.w -= a.web.width
	a.full()
}

func (p *webPane) controls(sandboxHelp bool) (titleBox, move, close, action, guide box) {
	b := p.area
	y := b.y - webBar
	close = box{b.x + b.w - 26, y, 26, webBar}
	move = box{close.x - close.w, y, close.w, webBar}
	titleBox = box{b.x, y, move.x - b.x, webBar}
	action = box{b.x + (b.w-164)/2, b.y + b.h/2 + 12, 164, 32}
	if sandboxHelp {
		action.x, action.w = b.x+(b.w-202)/2, 80
		guide = box{action.x + action.w + 8, action.y, 114, action.h}
	}
	return
}

func (a *app) drawWebTexture(slot int, p *webPane) {
	r := p.pixels
	stretch := 0
	if p.texW != p.viewport.w || p.texH != p.viewport.h {
		// Keep the previous frame at native size until WPE catches up.
		if p.texW < r.w || p.texH < r.h {
			a.fillBox(p.area, a.bg)
		}
		r.w, r.h = min(r.w, p.texW), min(r.h, p.texH)
	} else if r.w != p.texW || r.h != p.texH {
		stretch = 1 // shared frame size limit
	}
	a.emit(r.x, r.y, r.w, r.h, -4-slot, stretch, 0)
}

func (a *app) drawWeb(slot int) {
	v := &a.web
	p := v.panes[slot]
	if p == nil || p.area.w == 0 {
		return
	}
	b := p.area
	titleBox, move, close, action, guide := p.controls(v.sandboxHelp)
	a.full()
	a.fill(b.x, b.y-webBar, b.w, webBar, a.pane)
	a.bottomLine(b.x, b.y, b.w, a.border)
	icon := iconMoveToTab
	if slot == webTab {
		icon = iconDockRight
	}
	a.note(titleBox.x+10, titleBox.y+webBar/2+4, a.fitName(&a.small, p.extension.title, max(0, titleBox.w-16)), a.fg)
	a.toolIcon(move, icon, a.overTool(move), false)
	a.toolIcon(close, iconTabClose, a.overTool(close), false)
	if p.texture != 0 {
		p.bindTexture(slot)
		a.drawWebTexture(slot, p)
		return
	}
	a.fillBox(b, a.bg)
	a.clip = b
	title, button := "WebView", ""
	switch v.state {
	case "offer":
		title, button = "Download WebView runtime?", "Download"
	case "download":
		button = "Cancel"
	case "error":
		title, button = "WebView unavailable", "Retry"
	}
	lines := []string{v.detail}
	if v.sandboxHelp {
		lines = a.wrapLabel(&a.small, v.detail, max(1, b.w-24))
		a.toolButton(guide, "Setup guide", false, a.overTool(guide))
	}
	y := b.y + b.h/2 - 28 - (len(lines)-1)*18
	a.toolText(box{b.x + 4, y - 24, b.w - 8, 24}, title, false, a.fg)
	for _, line := range lines {
		a.toolText(box{b.x + 4, y, b.w - 8, 24}, line, false, a.dim)
		y += 18
	}
	if button != "" {
		fg := a.actionFace(action, actionRadius, chosenAction(v.state != "download"), a.overTool(action), false)
		a.toolText(action, button, false, fg)
	}
	a.full()
}
