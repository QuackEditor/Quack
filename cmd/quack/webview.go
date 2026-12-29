package main

import (
	"context"
	_ "embed"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"net/url"
	"os"
	"strconv"
	"strings"
)

//go:embed webview.html
var webDemo string

var errWebSandbox = errors.New("Bubblewrap could not start the sandbox. On Ubuntu, check AppArmor.")

const webSandboxGuide = "https://github.com/QuackEditor/Quack/blob/main/docs/guide.md#webviews-on-ubuntu"

const (
	webTab = iota
	webSide
	webCapacity = 40 << 20 // one sparse shared frame per pane, enough for 4K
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
	uri             string
	texture         uint32
	texW, texH      int
	area            box
	scale           float64
	opened, focused bool
}

type webViews struct {
	panes             [2]*webPane
	client            *webClient
	generation, focus int
	width, requested  int
	state, detail     string
	sandboxHelp       bool
	hover             *webPane
	repaint           bool // texture changed, reuse the previous draw list
}

func (v *webViews) byID(id int) *webPane {
	for _, p := range v.panes {
		if p != nil && p.id == id {
			return p
		}
	}
	return nil
}

func (a *app) openWeb(slot int) {
	if a.web.panes[slot] == nil {
		a.createWeb(slot, nil)
	} else if slot == webSide && a.web.panes[slot].extension == nil {
		a.closeWeb(slot)
		return
	}
	a.revealWeb(slot)
}

func (a *app) createWeb(slot int, ext *extensionWeb) {
	v := &a.web
	// Shared memory and GL textures belong to the browser instance. A move
	// changes only its visual slot, so the other buffer might now be in use.
	buffer := slot
	if other := v.panes[1-slot]; other != nil && other.id%2 == buffer {
		buffer = 1 - buffer
	}
	v.generation++
	v.panes[slot] = &webPane{id: 2*v.generation + buffer, extension: ext}
	if v.client == nil {
		v.start(false)
	}
}

func (a *app) webTabIndex() int {
	for i, t := range a.Tabs {
		if t.page != nil && t.page.web {
			return i
		}
	}
	return -1
}

func (a *app) revealWeb(slot int) {
	if slot == webTab {
		i := a.webTabIndex()
		if i < 0 {
			title := "WebView"
			if ext := a.web.panes[slot].extension; ext != nil {
				title = ext.title
			}
			i = a.insertTabs(&tab{Name: "\x00webview", Title: title, Untitled: true, page: &extensionPage{web: true, title: title}})
		}
		a.showTab(i)
	}
	a.focusWeb(slot)
}

func (a *app) closeWeb(slot int) {
	v := &a.web
	p := v.panes[slot]
	if p == nil {
		return
	}
	if (a.drag == "web" && v.focus == slot) || (a.drag == "webResize" && slot == webSide) {
		a.drag = ""
	}
	if v.focus == slot && a.focus == "web" {
		a.focus = "code"
	}
	if v.hover == p {
		v.hover = nil
	}
	if p.opened {
		v.send(p.id, "close")
	}
	p.release()
	v.panes[slot] = nil
	if p.extension != nil {
		p.extension.dispose(p.id)
		for id, r := range a.extensions.runs {
			if r.web == p {
				delete(a.extensions.runs, id)
				a.cancelExtension(id)
			}
		}
	}
	if v.panes[1-slot] == nil {
		v.stop()
	}
	a.paint = true
}

func (v *webViews) stop() {
	if v.client != nil {
		v.client.cancel()
	}
	for _, p := range v.panes {
		if p != nil {
			if p.extension != nil {
				p.extension.dispose(p.id)
			}
			p.release()
		}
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
	for _, p := range v.panes {
		if p != nil {
			p.release()
			p.opened, p.focused = false, false
			if w := p.extension; w != nil {
				w.ready = false
				w.theme = webTheme{}
			}
		}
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

func (v *webViews) navigate(p *webPane) {
	if p.extension != nil {
		v.send(p.id, "html "+p.extension.html)
	} else if p.uri == "" {
		v.sendText(p, "html", webDemo)
	} else {
		v.sendText(p, "url", p.uri)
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
		case "frame", "uri", "copy", "message":
			s, data, ok := strings.Cut(args, " ")
			id, err := strconv.Atoi(s)
			if !ok || err != nil || id < 0 {
				continue
			}
			slot := id % 2
			p := v.byID(id)
			if op == "frame" {
				var w, h int
				if p != nil && id == p.id && p.area.w > 0 {
					if _, err := fmt.Sscan(data, &w, &h); err != nil || w <= 0 || h <= 0 || w > webCapacity/4/h || len(e.pixels) != 2*webCapacity {
						a.paint = true
						v.fail(fmt.Errorf("Invalid WebView frame"))
						return
					}
					if p.texture == 0 {
						a.paint = true
					} else {
						v.repaint = true
					}
					p.upload(w, h, e.pixels[slot*webCapacity:][:w*h*4])
				}
				v.send(id, "ack")
				continue
			}
			if p == nil || p.id != id {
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
			} else if uri := string(b); uri == "about:blank" {
				p.uri = ""
			} else if validWebURI(uri) {
				p.uri = uri
			}
		}
	}
}

func validWebURI(s string) bool {
	u, err := url.Parse(s)
	return len(s) <= 8192 && err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

func (a *app) webAddress(p *webPane) {
	if p.extension != nil {
		return
	}
	a.askText("Open URL or type demo", p.uri, func(s string) {
		if a.web.byID(p.id) != p {
			return
		}
		s = strings.TrimSpace(s)
		if s == "demo" {
			s = ""
		}
		if s != "" && !strings.Contains(s, "://") {
			s = "http://" + s
		}
		if s != "" && !validWebURI(s) {
			a.message("Enter an HTTP or HTTPS address")
			return
		}
		p.uri = s
		for slot, current := range a.web.panes {
			if p == current {
				a.focusWeb(slot)
			}
		}
		a.web.navigate(p)
	})
}

const webBar = 36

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
		v.width = min(max(230, v.requested), max(a.w/3, a.w-450))
		a.w -= v.width
	}
}

func (a *app) layoutWeb() {
	v := &a.web
	if v.client == nil {
		return
	}
	active := a.settings == nil && a.welcome == nil
	for slot, p := range v.panes {
		if p == nil {
			continue
		}
		var area box
		top := a.barHeight() + webBar
		if active {
			if slot == webSide {
				area = box{a.w + 1, top, v.width - 1, a.h - top}
			} else if page := a.page(); page != nil && page.web {
				area = box{a.Width, top, a.w - a.Width, a.editorBottom() - top}
			}
		}
		if area.w <= 0 || area.h <= 0 {
			area = box{}
		}
		old := p.area
		p.area = area
		if v.state == "ready" {
			a.updateWebTheme(p)
			if area.w > 0 {
				density := min(float64(a.scale), math.Sqrt(float64(webCapacity/4)/float64((area.w+2)*(area.h+2))))
				if !p.opened || area.w != old.w || area.h != old.h || density != p.scale {
					mode := 0
					if p.extension != nil {
						mode = 1
					}
					v.send(p.id, fmt.Sprintf("size %d %d %.5f %d", area.w, area.h, density, mode))
					p.scale = density
					if !p.opened {
						p.opened = true
						v.navigate(p)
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

func (a *app) drawWebSide() {
	if a.web.width == 0 {
		return
	}
	a.w += a.web.width
	a.full()
	a.drawWeb(webSide)
	a.w -= a.web.width
	a.full()
}

func (p *webPane) controls(sandboxHelp bool) (address, reload, close, action, guide box) {
	b := p.area
	y := b.y - webBar + 5
	close = box{b.x + b.w - 31, y, 26, 26}
	reload = box{close.x - 60, y, 57, 26}
	if p.extension != nil {
		reload = box{close.x - 103, y, 100, 26}
	}
	address = box{b.x + 8, y, reload.x - b.x - 13, 26}
	action = box{b.x + (b.w-164)/2, b.y + b.h/2 + 12, 164, 32}
	if sandboxHelp {
		action.x, action.w = b.x+(b.w-202)/2, 80
		guide = box{action.x + action.w + 8, action.y, 114, action.h}
	}
	return
}

func (a *app) drawWeb(slot int) {
	v := &a.web
	p := v.panes[slot]
	if p == nil || p.area.w == 0 {
		return
	}
	b := p.area
	address, reload, close, action, guide := p.controls(v.sandboxHelp)
	a.full()
	if slot == webSide {
		a.fill(b.x-1, b.y-webBar, 1, b.h+webBar, a.border)
	}
	a.fill(b.x, b.y-webBar, b.w, webBar, a.pane)
	a.bottomLine(b.x, b.y, b.w, a.border)
	label := "WebView"
	if p.extension != nil {
		label = p.extension.title
		text := "Move to Tab"
		if slot == webTab {
			text = "Dock Right"
		}
		a.toolButton(reload, text, false, a.overTool(reload))
	} else if v.state == "ready" {
		label = p.uri
		if label == "" {
			label = "Local demo · Open URL…"
		}
		a.toolButton(reload, "Reload", false, a.overTool(reload))
		a.rounded(address, inlineRadius, a.bg)
		a.underline(address, a.overTool(address) || p.focused)
	} else {
		address.w += 60
	}
	a.note(address.x+8, address.y+17, a.fitName(&a.small, label, max(0, address.w-16)), a.fg)
	a.closeButton(close, a.overTool(close))
	if p.texture != 0 {
		r := a.drawRect(b)
		a.emit(r.x, r.y, r.w, r.h, -4-p.id%2, 0, 0)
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
