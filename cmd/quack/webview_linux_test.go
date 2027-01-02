package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/webframe"
)

func TestWebViewWordKeys(t *testing.T) {
	a := scrollApp()
	out := make(chan string, 8)
	a.web.client = &webClient{out: out}
	a.web.state = "ready"
	a.web.panes[webSide] = &webPane{id: 5}
	a.focusWeb(webSide)
	for _, tc := range []struct {
		key  string
		mod  modifiers
		want string
	}{
		{"Left", ctrl, "5 key ArrowLeft 1"},
		{"Right", ctrl, "5 key ArrowRight 1"},
		{"Backspace", ctrl, "5 key Backspace 1"},
		{"Delete", ctrl, "5 key Delete 1"},
		{"Left", ctrl | shift, "5 key ArrowLeft 3"},
		{"Right", ctrl | shift, "5 key ArrowRight 3"},
	} {
		press(a, tc.key, tc.mod)
		select {
		case got := <-out:
			if got != tc.want {
				t.Fatalf("%s sent %q, want %q", tc.key, got, tc.want)
			}
		default:
			t.Fatalf("%s did not reach the WebView", tc.key)
		}
	}
	if a.webKey(event{key: "Tab", ctrl: true}) || len(out) != 0 {
		t.Fatal("Ctrl+Tab should still switch editor tabs")
	}
	if a.doc().dirty() || a.doc().main() != point(0) {
		t.Fatal("WebView keys reached the editor")
	}
}

func TestWebViewKeepsProjectSidebarWidth(t *testing.T) {
	a := scrollApp()
	a.w, a.SidebarShare = 1200, .25
	a.layoutSidebars()
	a.web.client = &webClient{}
	a.web.panes[webSide] = &webPane{}
	for _, width := range []int{360, 500, 900, 250} {
		a.w, a.web.requested = 1200, width
		a.layoutSidebars()
		if a.Width != 300 || a.w-a.Width != 900-min(width, 600) {
			t.Fatalf("requested %d, project %d, editor %d", width, a.Width, a.w-a.Width)
		}
	}
	a.resizeSidebar(420)
	a.web.panes[webSide] = nil
	a.w = 1200
	a.layoutSidebars()
	if a.Width != 420 || a.w != 1200 {
		t.Fatalf("after closing Ombrine, project %d, window %d", a.Width, a.w)
	}
}

func TestWebViewStatusWidth(t *testing.T) {
	a := scrollApp()
	a.w, a.h = 1200, 700
	prepareStatusPainter(a)
	a.web.client = &webClient{}
	a.web.panes[webSide] = &webPane{}
	a.reserveWebSide()
	a.layoutWeb()
	a.full()
	a.drawStatus()
	b := a.web.panes[webSide].area
	if b.y+b.h != a.contentBottom() || a.status.keyboard.x != 1200-39 || a.clip.w != a.w {
		t.Fatal(b, a.status.keyboard, a.clip)
	}
	if len(a.list) == 0 || a.list[0].w != 1200 {
		t.Fatal("status background does not span the window")
	}
	if a.webMouse(event{kind: evDown, button: 1, x: a.w, y: a.contentBottom()}) {
		t.Fatal("sidebar divider took a status click")
	}
	c := a.status.color
	clickAt(a, c.x+c.w/2, c.y+c.h/2)
	if panel := a.statusLayout().panel; a.status.menu != statusColor || panel.x+panel.w != 1200-10 {
		t.Fatal("color menu not anchored under the sidebar", panel)
	}
}

func TestWebViewResizeReset(t *testing.T) {
	a := scrollApp()
	a.scale, a.w, a.h = 1.5, 1400, 700
	a.web.client = &webClient{}
	a.web.panes[webSide] = &webPane{}
	a.web.requested = 500
	a.reserveWebSide()
	x := a.w + 1
	a.mouse(event{kind: evDown, x: x, y: 200, button: 1, clicks: 2})
	a.mouse(event{kind: evMouse, x: x + 1, y: 200})
	a.w = 1400
	a.reserveWebSide()
	if a.drag != "" || a.web.width != 360 {
		t.Fatal("double click did not restore sidebar width", a.drag, a.web.width)
	}
}

func TestWebViewHoverTransitions(t *testing.T) {
	for _, slot := range []int{webSide, webTab} {
		a := scrollApp()
		a.scale, a.w, a.h = 1, 1400, 700
		v := &a.web
		v.client = &webClient{out: make(chan string, 32)}
		v.state = "ready"
		p := &webPane{id: slot, extension: &extensionWeb{}}
		v.panes[slot] = p
		if slot == webTab {
			a.current().page = &extensionPage{web: p}
		}
		a.reserveWebSide()
		a.layoutWeb()

		move := func(x, y int, hover *webPane, paint bool) {
			t.Helper()
			a.paint = false
			a.mouse(event{kind: evMouse, x: x, y: y})
			if v.hover != hover || a.paint != paint {
				t.Errorf("slot %d at (%d,%d) WebView hover=%v paint=%v, want %v %v", slot, x, y, v.hover != nil, a.paint, hover != nil, paint)
			}
		}
		x, y := p.area.x+30, p.area.y+40
		if slot == webSide {
			// A fast move can skip the resize handle entirely.
			if a.editorRegion(a.w-10, y) != editorMinimap {
				t.Fatal("expected a visible minimap")
			}
			move(a.w-10, y, nil, true)
		} else {
			_, dock, _, _ := p.controls()
			move(dock.x+5, dock.y+5, nil, true)
		}
		move(x, y, p, true)
		move(x+1, y, p, false)
		if slot == webSide {
			move(a.w+1, y, nil, true)
			if !v.resizeHover {
				t.Fatal("missing resize highlight on WebView side")
			}
			move(a.w-10, y, nil, true)
			if v.resizeHover {
				t.Fatal("resize highlight remained over editor")
			}
			move(a.w-1, y, nil, true)
			if a.editorRegion(a.mx, a.my) == editorMinimap {
				t.Fatal("resize handle kept the minimap active")
			}
			move(x, y, p, true)
			move(a.Width+10, a.h-5, nil, true)
			a.status.copied = true
			move(x, y, p, true)
			if a.status.copied {
				t.Fatal("path confirmation survived leaving the status bar")
			}
		}
	}
}

func TestPrivacySwitchClosesWebViews(t *testing.T) {
	for _, mode := range []string{"restrict", "isolate storage"} {
		t.Run(mode, func(t *testing.T) {
			a := extensionApp(t)
			ext := a.extensions.installed[0]
			a.allowExtension(ext)
			d := a.doc()
			d.typeText("unsaved ", true)
			want := contents(d.root)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			a.web.client = &webClient{ctx: ctx, cancel: cancel, out: make(chan string, 32)}
			c := newExtensionClient()
			a.extensions.client = c
			for _, name := range []string{"first", "second", "sidebar"} {
				slot := webTab
				if name == "sidebar" {
					slot = webSide
				}
				_, err := a.showExtensionWeb(slot, &extensionWeb{owner: ext, name: name, client: c})
				must(t, err)
			}
			if len(a.web.live) != 3 || len(a.Tabs) != 3 {
				t.Fatal("expected a sidebar and two WebView tabs")
			}
			process := newWebProcess(t.Context(), 1)
			a.web.panes[webSide].extension.process = process
			if mode == "restrict" {
				a.setRestricted(true)
			} else {
				a.settings = &settingsPage{}
				a.changeSetting(privateStorageSetting)
			}
			if ctx.Err() == nil || c.ctx.Err() == nil || process.ctx.Err() == nil {
				t.Fatal("WebView helper, extension host or interactive process survived a privacy change")
			}
			if len(a.web.live) != 0 || a.web.panes[webSide] != nil || a.web.panes[webTab] != nil {
				t.Fatal("WebViews survived a privacy change")
			}
			if len(a.Tabs) != 1 || a.doc() != d || !a.current().dirty() || contents(d.root) != want {
				t.Fatal("closing WebViews disturbed the open draft")
			}
		})
	}
}

// Use the real tab and input paths with an in-memory transport. This test
// must never contact GitHub, create a GL texture, or launch a browser.
func TestWebViewPanes(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.scale = 1
	a.h = 700
	src, d := a.current(), a.doc()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v := &a.web
	client := &webClient{ctx: ctx, cancel: cancel, in: make(chan webEvent, 8), out: make(chan string, 32)}
	v.client, v.state = client, "ready"
	c := newExtensionClient()
	defer c.stop()
	ext := &installedExtension{Manifest: &extbridge.Manifest{ID: "test.panes", API: 7}}
	open := func(slot int, name string) {
		t.Helper()
		if _, err := a.showExtensionWeb(slot, &extensionWeb{owner: ext, client: c, name: name, title: name, html: "dGVzdA=="}); err != nil {
			t.Fatal(err)
		}
	}
	open(webTab, "Tab")
	open(webTab, "Tab")
	open(webSide, "Side")
	a.palette = &themes[1]
	a.reserveWebSide()
	a.layoutWeb()
	a.resolvePageTabs()
	tabID := strconv.Itoa(v.panes[webTab].id)
	sideID := strconv.Itoa(v.panes[webSide].id)
	if len(a.Tabs) != 2 || a.page() == nil || a.page().web == nil || a.doc() != nil || v.client != client {
		t.Fatal("expected one web tab and a shared helper")
	}
	if tabs, active := a.checkpointTabs(); len(tabs) != 1 || tabs[active] != src {
		t.Fatal("WebView leaked into the saved session")
	}
	if v.width < 230 || v.panes[webTab].area.x+v.panes[webTab].area.w != a.w || v.panes[webSide].area.x != a.w+1 {
		t.Fatal("panes overlap")
	}
	a.activate(0)
	a.layoutWeb()
	if a.doc() != d || v.panes[webTab].area.w != 0 || v.panes[webSide].area.w == 0 {
		t.Fatal("switching tabs did not preserve the sidebar")
	}
	a.focusWeb(webSide)
	a.typed("prompt\n")
	press(a, "Return", shift)
	if d.dirty() {
		t.Fatal("web input changed the editor")
	}
	var lines []string
	for len(client.out) > 0 {
		lines = append(lines, <-client.out)
	}
	got := strings.Join(lines, "\n")
	for _, want := range []string{tabID + " hide", sideID + " text cHJvbXB0Cg==", sideID + " key Enter 2"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	for _, id := range []string{tabID, sideID} {
		prefix := id + " html dGVzdA== "
		i := slices.IndexFunc(lines, func(line string) bool { return strings.HasPrefix(line, prefix) })
		if i < 0 {
			t.Fatal("missing startup theme", id)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(lines[i], prefix))
		must(t, err)
		var packet struct{ Theme map[string]string }
		must(t, json.Unmarshal(raw, &packet))
		if packet.Theme["background"] != fmt.Sprintf("#%06x", uint32(a.bg)&0xffffff) || packet.Theme["size"] == "" {
			t.Fatal("wrong startup theme", packet)
		}
	}
	a.closeWeb(a.web.panes[webSide])
	if ctx.Err() != nil || a.focus != "code" {
		t.Fatal("closing the sidebar also closed the tab or retained focus")
	}
	a.typed("x")
	if !d.dirty() {
		t.Fatal("editor input did not resume")
	}
	open(webSide, "Side")
	a.layoutWeb()
	client.in <- webEvent{line: "frame " + sideID + " 2 2"}
	a.pollWeb()
	if v.state != "ready" {
		t.Fatal("stale frame used by the new sidebar")
	}
	a.removeTab(1, false)
	a.closeWeb(a.web.panes[webSide])
	if ctx.Err() == nil || v.client != nil {
		t.Fatal("last close left the host running")
	}
}

func TestWebViewMove(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.scale, a.h = 1, 700
	c := newExtensionClient()
	defer c.stop()
	a.extensions.client = c
	ext := &installedExtension{Manifest: &extbridge.Manifest{ID: "test.chat", API: 16, WebViews: map[string]extbridge.WebView{"chat": {Title: "Chat"}}}}
	a.allowExtension(ext)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &webClient{ctx: ctx, cancel: cancel, in: make(chan webEvent, 8), out: make(chan string, 32)}
	a.web.client, a.web.state = client, "ready"
	child := newWebProcess(c.ctx, 1)
	spec := &extensionWeb{owner: ext, client: c, title: "Chat", name: "chat", html: "Y2hhdA==", process: child}
	p, err := a.showExtensionWeb(webSide, spec)
	if err != nil {
		t.Fatal(err)
	}
	id := p.id
	width := a.w
	layout := func() { a.w = width; a.reserveWebSide(); a.layoutWeb() }
	layout()
	spec.ready, spec.visible = true, true
	other := extbridge.Message{ID: 1, Kind: extbridge.Call, Method: "webviews.post", Extension: "another.extension", Data: extbridge.Data(webRequest{Instance: id, Payload: extbridge.Data("x")})}
	c.webRequest(other)(a)
	if reply := <-c.out; reply.ID != 1 || reply.Error == nil {
		t.Fatal("cross-extension message accepted")
	}
	if err := a.moveWeb(a.web.panes[webSide]); err != nil {
		t.Fatal(err)
	}
	if a.captureWorld().WebSide != nil {
		t.Fatal("a WebView moved to a tab would reopen in the sidebar")
	}
	layout()
	if a.web.live[id] != p || a.webInput() != p || a.page() == nil || a.page().web == nil || a.current().Title != "Chat" {
		t.Fatal("move lost live page")
	}
	setTitle := func(title string) {
		t.Helper()
		c.webRequest(extbridge.Message{ID: 2, Kind: extbridge.Call, Method: "webviews.setTitle", Extension: ext.ID, Data: extbridge.Data(webRequest{Instance: id, Title: title})})(a)
		if reply := <-c.out; reply.ID != 2 || reply.Error != nil {
			t.Fatal(reply.Error)
		}
	}
	setTitle("  #345 fix: foo\nbar ")
	if a.current().title() != "#345 fix: foo bar" || a.page().title != spec.title || spec.title != a.current().title() {
		t.Fatal("title did not update in place")
	}
	setTitle("")
	if a.current().title() != "Chat" {
		t.Fatal("did not restore manifest title")
	}
	var nav int
	for len(client.out) > 0 {
		line := <-client.out
		if strings.Contains(line, " html ") {
			nav++
		}
		if strings.HasSuffix(line, " close") {
			t.Fatalf("move sent %q", line)
		}
	}
	if nav != 1 {
		t.Fatalf("got %d navigations", nav)
	}
	a.createWeb(webSide, &extensionWeb{owner: ext, client: c, name: "other"})
	otherID := a.web.panes[webSide].id
	if otherID%2 == id%2 {
		t.Fatal("overlapping shared frames")
	}
	if a.moveWeb(p) == nil || a.web.panes[webTab] != p {
		t.Fatal("overwrote the other pane")
	}
	a.closeWeb(a.web.panes[webSide])
	moved, err := a.showExtensionWeb(webSide, &extensionWeb{owner: ext, name: "chat", client: c})
	layout()
	if err != nil || moved != p || p.id != id || moved.extension.process != child || child.ctx.Err() != nil || !spec.ready || !p.opened || len(a.Tabs) != 1 || a.doc() == nil {
		t.Fatalf("reopening by command did not redock the same instance: %v", err)
	}
	a.closeWeb(a.web.panes[webSide])
	if child.ctx.Err() == nil || ctx.Err() == nil || a.web.live[id] != nil {
		t.Fatal("closing did not release the session")
	}
	for _, closed := range []int{otherID, id} {
		if msg := <-c.out; msg.Method != extbridge.WebDispose || msg.Extension != ext.ID || string(msg.Data) != strconv.Itoa(closed) {
			t.Fatal(msg)
		}
	}
	if a.web.generation < 2 {
		t.Fatal("stale instance IDs can be reused")
	}
}

func TestWebProcessLinesAndCancellation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	p := newWebProcess(ctx, 1)
	p.tool = testTool(t, "cat")
	go p.run(t.TempDir(), []string{"cat"})
	p.input <- json.RawMessage(`{"hello":"world"}`)
	select {
	case line := <-p.output:
		if string(line) != `{"hello":"world"}` {
			t.Fatalf("got %s", line)
		}
	case <-ctx.Done():
		t.Fatal("no reply")
	}
	p.cancel()
	select {
	case _, ok := <-p.output:
		if ok {
			t.Fatal("unexpected output")
		}
	case <-ctx.Done():
		t.Fatal("did not terminate")
	}
}

func webSideApp(t *testing.T) *app {
	t.Helper()
	helper := webHelper
	webHelper = func() string { return "quack-ext" }
	t.Cleanup(func() { webHelper = helper })
	a := manifestApp(t, `{"id":"test.chat","name":"Chat","version":"1.0.0","api":7,"main":"chat.ts","commands":{"show":{"title":"Show"}},"webviews":{"chat":{"entry":"chat.html","title":"Chat"},"tools":{"entry":"tools.html","title":"Tools"},"logs":{"entry":"logs.html","title":"Logs"},"preview":{"entry":"preview.html","title":"Preview"},"extra":{"entry":"extra.html","title":"Extra"}}}`)
	x := &a.extensions
	ext := x.installed[0]
	a.allowExtension(ext)
	x.client = newExtensionClient()
	a.web.client = &webClient{cancel: func() {}}
	a.createWeb(webSide, &extensionWeb{owner: ext, client: x.client, name: "chat", title: "Chat"})
	a.focus = "web"
	a.web.focus = webSide
	return a
}

func answerWebSideReopen(t *testing.T, a *app) uint64 {
	t.Helper()
	c := a.extensions.client
	if len(c.out) != 1 {
		t.Fatal("expected a single request to reopen chat")
	}
	m := <-c.out
	var q extbridge.Run
	must(t, json.Unmarshal(m.Data, &q))
	if m.Method != extbridge.WebMessage || q.Action != "reopen" || q.View != "chat" || m.Extension != "test.chat" {
		t.Fatal(m, q)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	a.web.client = &webClient{ctx: ctx, cancel: cancel, out: make(chan string, 8)}
	a.doc().version++ // editing during activation must not cancel the restore
	c.webRequest(extbridge.Message{ID: 1, Method: "webviews.show", Extension: m.Extension, Data: extbridge.Data(webRequest{Run: m.ID, View: q.View, Location: "right", HTML: "new"})})(a)
	p := a.web.panes[webSide]
	if p == nil || p.extension.owner != a.extensions.installed[0] || p.extension.html != "new" || a.focus != "code" {
		t.Fatal("failed to restore the refreshed sidebar in the background", p, a.focus)
	}
	return m.ID
}

func TestWorldWebSide(t *testing.T) {
	a := webSideApp(t)
	a.web.requested = 412
	a.session.capture = a.captureWorld
	must(t, a.persist())
	data, err := os.ReadFile(a.state)
	must(t, err)
	a.closeWeb(a.web.panes[webSide])
	if a.captureWorld().WebSide != nil {
		t.Fatal("a closed sidebar would reopen")
	}

	for _, file := range []string{"", "b.txt"} {
		b := scrollApp()
		b.session = &session{root: a.root, state: a.state}
		must(t, json.Unmarshal(data, b.session))
		b.loadProject(file)
		b.pollWorld()
		x := &b.extensions
		if x.client != nil || b.captureWorld().WebSide == nil {
			t.Fatal("expected a pending sidebar before discovery")
		}
		b.w, b.Width = 1400, 250
		b.reserveWebSide()
		if b.w != 988 || b.web.width != 412 || b.web.client != nil {
			t.Fatal("wrong layout before discovery", b.w, b.web.width)
		}
		c := newExtensionClient()
		x.client, x.runs = c, make(map[uint64]*extensionRun)
		b.scanExtensions()
		waitExtensions(t, b, "startup scan", func() bool { return x.scanning == nil })
		if s := b.captureWorld().WebSide; s == nil || s.Width != 412 {
			t.Fatal("lost the sidebar during activation", s)
		}
		if file != "" {
			b.web.requested = 375
			if s := b.captureWorld().WebSide; s == nil || s.Width != 375 {
				t.Fatal("lost resize while waiting for the extension", s)
			}
		}
		b.w = 1400
		b.reserveWebSide()
		before := b.w
		b.focus = "code"
		answerWebSideReopen(t, b)
		b.w = 1400
		b.reserveWebSide()
		if b.w != before || b.web.width != 1400-before {
			t.Fatal("sidebar changed editor width when the page arrived", before, b.w)
		}
		b.closeWeb(b.web.panes[webSide])
		if b.captureWorld().WebSide != nil {
			t.Fatal("closing before activation finished would reopen the sidebar")
		}
		b.stopExtensions()
		b.session.close()
	}
}

func TestWorldWebTabs(t *testing.T) {
	a := webSideApp(t)
	a.session.capture = a.captureWorld
	a.keepPreview()
	must(t, a.moveWeb(a.web.panes[webSide]))
	a.current().Pinned = true
	a.open("b.txt")
	ext := a.extensions.installed[0]
	for _, name := range []string{"logs", "preview"} {
		_, err := a.showExtensionWeb(webTab, &extensionWeb{owner: ext, client: a.extensions.client, name: name, title: ext.WebViews[name].Title})
		must(t, err)
	}
	a.createWeb(webSide, &extensionWeb{owner: ext, client: a.extensions.client, name: "tools"})
	a.web.requested = 407

	for _, test := range []struct {
		name, file                 string
		active, interrupt, reverse bool
	}{
		{name: "active", active: true},
		{name: "active reversed", active: true, reverse: true},
		{name: "background", reverse: true},
		{name: "explicit file", file: "a.txt", active: true},
		{name: "changed tabs during activation", active: true, interrupt: true, reverse: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			a.activate(2)
			if test.active {
				a.activate(3)
			}
			must(t, a.persist())
			data, err := os.ReadFile(a.state)
			must(t, err)
			b := scrollApp()
			b.session = &session{root: a.root, state: a.state}
			must(t, json.Unmarshal(data, b.session))
			t.Cleanup(func() { b.web.stop(); b.stopExtensions(); b.session.close() })
			b.loadProject(test.file)
			b.pollWorld()
			if len(b.Tabs) != 2 || b.extensions.client != nil || len(b.captureWorld().WebTabs) != 3 {
				t.Fatal("expected only the files before discovery")
			}
			c := newExtensionClient()
			b.extensions.client, b.extensions.runs = c, make(map[uint64]*extensionRun)
			b.scanExtensions()
			waitExtensions(t, b, "WebView discovery", func() bool { return b.extensions.scanning == nil })
			if len(c.out) != 4 {
				t.Fatal("expected four reopen requests", len(c.out))
			}
			if test.interrupt {
				b.interruptWorld()
				b.activate(0)
			}
			current, focus := b.current(), b.focus
			ctx, cancel := context.WithCancel(context.Background())
			b.web.client = &webClient{ctx: ctx, cancel: cancel}
			requests := []extbridge.Message{<-c.out, <-c.out, <-c.out, <-c.out}
			if test.reverse {
				slices.Reverse(requests)
			}
			for _, m := range requests {
				var q extbridge.Run
				must(t, json.Unmarshal(m.Data, &q))
				if m.Method != extbridge.WebMessage || q.Action != "reopen" || m.Extension != ext.ID {
					t.Fatal(m, q)
				}
				show := webRequest{Run: m.ID, View: q.View, Location: q.Location, HTML: "fresh"}
				c.webRequest(extbridge.Message{ID: 1, Method: "webviews.show", Extension: m.Extension, Data: extbridge.Data(show)})(b)
				if reply := <-c.out; reply.Error != nil {
					t.Fatal(reply.Error)
				}
				b.finishExtension(m.ID, nil)
				w := b.captureWorld()
				if len(w.WebTabs) != 3 || w.WebSide == nil ||
					w.WebTabs[0].View != "chat" || w.WebTabs[0].Index != 1 || !w.WebTabs[0].Pinned ||
					w.WebTabs[1].View != "logs" || w.WebTabs[1].Index != 3 ||
					w.WebTabs[2].View != "preview" || w.WebTabs[2].Index != 4 {
					t.Fatal("lost a view during activation", w.WebTabs)
				}
			}
			if len(b.Tabs) != 5 || b.Tabs[1].Title != "Chat" || !b.Tabs[1].Pinned || b.Tabs[2].Name != "b.txt" ||
				b.Tabs[3].Title != "Logs" || b.Tabs[4].Title != "Preview" || b.web.requested != 407 || b.web.panes[webSide].extension.name != "tools" {
				t.Fatal("lost tab order, pin or sidebar", b.Tabs, b.web)
			}
			if test.active && test.file == "" && !test.interrupt {
				if b.Active != 3 || b.webInput() != nil || b.focus != focus {
					t.Fatal("restore should select the WebView without focusing it", b.Active, b.focus)
				}
				b.scale, b.focused, b.web.state = 1, true, "ready"
				b.web.client.out = make(chan string, 16)
				b.reserveWebSide()
				b.layoutWeb()
				for len(b.web.client.out) > 0 {
					if line := <-b.web.client.out; strings.HasSuffix(line, " focus 1") {
						t.Fatal("granted focus on startup", line)
					}
				}
				p := b.web.panes[webTab]
				b.webMouse(event{kind: evDown, x: p.area.x + 10, y: p.area.y + 10, button: 1})
				if b.webInput() != p || !p.focused || b.web.panes[webSide].focused {
					t.Fatal("click did not focus only the tab")
				}
			} else if b.current() != current || b.focus != focus {
				t.Fatal("stole focus from a document")
			}
			b.removeTab(1, false)
			if w := b.captureWorld(); len(w.WebTabs) != 2 || w.WebTabs[0].View != "logs" || w.WebSide == nil {
				t.Fatal("closing the tab changed the wrong saved view")
			}
		})
	}
}

func TestExtensionCrashRestoresWebSide(t *testing.T) {
	a := webSideApp(t)
	holdExtensionHost(t)
	x := &a.extensions
	x.active = map[string]bool{"test.chat": true}
	x.restarted = time.Now().Add(-time.Minute)
	a.extensionsStopped(x.client, "crash after a stable minute")
	if x.paused || x.client == nil {
		t.Fatal("should restart automatically")
	}
	answerQuack(t, a, x.client, extbridge.Reactivate, nil)
	answerWebSideReopen(t, a)
	a.extensionsStopped(x.client, "crashed again")
	if !x.paused || !a.pendingWebSide() {
		t.Fatal("lost the sidebar while paused")
	}
	a.finishCommands(true) // Restart from the crash dialog
	answerQuack(t, a, x.client, extbridge.Reactivate, nil)
	answerWebSideReopen(t, a)
}

func TestReloadExtensionWebSide(t *testing.T) {
	a := webSideApp(t)
	x := &a.extensions
	ext := x.installed[0]
	reload := func() *extensionClient {
		a.reloadExtensions()
		c := newExtensionClient()
		x.client, x.runs = c, make(map[uint64]*extensionRun)
		waitExtensions(t, a, "reload", func() bool { return x.scanning == nil })
		return c
	}
	reload()
	id := answerWebSideReopen(t, a)
	if a.web.panes[webSide].extension.owner == ext {
		t.Fatal("kept the old extension after reload")
	}
	a.finishExtension(id, nil)
	a.Extensions = nil
	if len(reload().out) != 0 || a.web.panes[webSide] != nil {
		t.Fatal("reopened without approval")
	}
	a.allowExtension(ext)
	if len(reload().out) != 0 {
		t.Fatal("reopened a closed sidebar")
	}
}

func TestWebViewHeaderControls(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.scale, a.w, a.h = 1, 1200, 700
	a.web.client = &webClient{cancel: func() {}}
	c := newExtensionClient()
	defer c.stop()
	ext := &installedExtension{Manifest: &extbridge.Manifest{ID: "test.buttons", API: 7}}
	p, err := a.showExtensionWeb(webSide, &extensionWeb{owner: ext, name: "chat", client: c})
	must(t, err)
	layout := func() (box, box) {
		t.Helper()
		a.w = 1200
		a.reserveWebSide()
		a.layoutWeb()
		title, move, close, _ := p.controls()
		if move.y != a.barHeight() || move.h != gitHeaderHeight || move.y+move.h != p.area.y ||
			title.x+title.w != move.x || move.x+move.w != close.x || close.x+close.w != p.area.x+p.area.w ||
			close.y != move.y || close.h != move.h || close.w != move.w {
			t.Fatal("gaps in the WebView heading", title, move, close)
		}
		return move, close
	}
	click := func(x, y int) { a.webMouse(event{kind: evDown, button: 1, x: x, y: y}) }
	move, _ := layout()
	click(move.x, move.y)
	if a.web.panes[webTab] != p {
		t.Fatal("top left of Move to Tab missed")
	}
	move, _ = layout()
	click(move.x+move.w-1, move.y+move.h-1)
	if a.web.panes[webSide] != p {
		t.Fatal("bottom right of Dock Right missed")
	}
	other, err := a.showExtensionWeb(webTab, &extensionWeb{owner: ext, name: "tools", client: c})
	must(t, err)
	_, close := layout()
	click(a.w-1, other.area.y-1)
	if a.web.panes[webTab] != nil || a.drag != "" {
		t.Fatal("the resize grip took the tab's close button")
	}
	click(close.x+close.w-1, close.y)
	if a.web.panes[webSide] != nil {
		t.Fatal("top right of sidebar close missed")
	}
}

func TestWebViewPixelLayout(t *testing.T) {
	a := scrollApp()
	a.scale, a.w, a.h = 1.5, 961, 700
	a.win = &window{pixelW: 1441, pixelH: 1049}
	out := make(chan string, 8)
	a.web.client = &webClient{out: out, in: make(chan webEvent, 1)}
	a.web.state = "ready"
	p := &webPane{id: 3, opened: true, extension: &extensionWeb{}}
	a.web.panes[webSide] = p
	a.web.live = map[int]*webPane{p.id: p}
	a.reserveWebSide()
	a.layoutWeb()
	check := func(want string) {
		t.Helper()
		select {
		case got := <-out:
			if got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
		default:
			t.Fatalf("missing %q", want)
		}
	}
	// Clip the right edge to the framebuffer and stop above the status bar.
	check("3 size 538 906 1.50000 1")
	if p.pixels != (box{903, 102, 538, 906}) {
		t.Fatal(p.pixels)
	}
	a.layoutWeb()
	if len(out) != 0 {
		t.Fatal("sent a duplicate resize")
	}
	// A single framebuffer pixel can change without a logical resize.
	a.win.pixelW++
	a.layoutWeb()
	check("3 size 539 906 1.50000 1")
	a.webMouse(event{kind: evMouse, x: 623, y: 89, xOffsetPx: -1, yOffsetPx: -1})
	check("3 pointer 4 0 0 0 31 31 0 0")
	check("3 pointer 3 0 0 0 31 31 0.000 0.000")

	// Release a late frame while waiting for the initial texture.
	a.web.client.in <- webEvent{line: "frame 3 538 906", pixels: make([]byte, 2*webCapacity)}
	a.pollWeb()
	check("3 ack")
	if p.texture != 0 || a.web.repaint {
		t.Fatal("used a stale frame")
	}
}

func TestWebViewFrameAfterSettingsThemeChange(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := settingsApp(1024)
	a.win.parent = &windowSurface{}
	a.changeSetting(firstTheme + 1)
	selected := a.palette
	if a.settingsParentPalette() != selected {
		t.Fatal("theme change did not request an editor paint")
	}

	// The first paint sends the theme to the helper using the old texture.
	a.paint, a.settings.refreshParent = false, false
	a.hoverAppearance(firstTheme + 2)
	if a.palette == selected || a.settingsParentPalette() != nil {
		t.Fatal("hover should preview a different theme in Settings alone")
	}
	a.paint = false
	p := &webPane{texture: 1}
	a.scheduleWebFrame(p)
	if !a.paint || a.settingsParentPalette() != selected || a.web.repaint {
		t.Fatal("late WebView frame should refresh the editor with the selected theme")
	}

	a.hoverAppearance(0)
	a.win.parent, a.settings, a.paint = nil, nil, false
	a.scheduleWebFrame(p)
	if a.paint || !a.web.repaint {
		t.Fatal("normal WebView updates should still replay the editor buffer")
	}
}

func TestWebViewResizeFrames(t *testing.T) {
	p := webPane{texture: 1, texW: 400, texH: 600, viewport: webViewport{w: 700, h: 650}}
	if !p.useFrame(580, 620) {
		t.Fatal("discarded intermediate layout while growing")
	}
	p.texW, p.texH = 580, 620
	p.viewport = webViewport{w: 450, h: 600}
	if p.useFrame(700, 650) || !p.useFrame(490, 600) {
		t.Fatal("failed to follow resize reversal")
	}
	p.texW, p.texH = 450, 600
	if p.useFrame(450, 601) || !p.useFrame(450, 600) {
		t.Fatal("settled viewport should accept only exact frames")
	}
}

func TestWebViewResizeTexture(t *testing.T) {
	a := scrollApp()
	a.scale, a.palette = 1.25, &palette{}
	a.full()
	p := &webPane{id: 2, area: box{201, 80, 359, 80}}
	p.pixels = a.webPixels(p.area)
	p.viewport = webSize(p.pixels, a.scale)
	// The same native-pixel quad must cover the whole pane, even when
	// Ombrine is still painting a previous width or height.
	for _, tc := range []struct{ texW, texH int }{
		{449, 100}, {443, 105}, {458, 93}, {230, 100}, {700, 100},
	} {
		p.texW, p.texH = tc.texW, tc.texH
		for _, slot := range []int{webTab, webSide} {
			a.drawWebTexture(slot, p)
			q := a.list[len(a.list)-1]
			if q.x != 251 || q.y != 100 || q.w != 449 || q.h != 100 || int(q.u) != -4-slot || q.v != 0 || q.color != 0 {
				t.Fatalf("texture %dx%d drew %+v", p.texW, p.texH, q)
			}
		}
	}
}

func TestWebViewFrameLimit(t *testing.T) {
	a := scrollApp()
	a.scale, a.w, a.h = 1, 7680, 4320
	a.full()
	for _, r := range []box{{w: 3840, h: 2160}, {w: 5120, h: 2880}, {w: 7680, h: 4320}} {
		v := webSize(r, 2)
		if v.w*v.h*4 > webCapacity || v.w != int(float64(r.w)*v.zoom/2) || v.h != int(float64(r.h)*v.zoom/2) {
			t.Fatalf("frame for %v has invalid size %+v", r, v)
		}
		if r.w*r.h*4 <= webCapacity && v.zoom != 2 {
			t.Fatal("unnecessarily downscaled", r)
		}
		p := &webPane{pixels: r, viewport: v, texW: v.w - 200, texH: v.h}
		a.drawWebTexture(webSide, p)
		q := a.list[len(a.list)-1]
		var want ink
		if r.w*r.h*4 > webCapacity {
			want = ink(v.w)<<16 | ink(v.h)
		}
		if q.color != want {
			t.Fatalf("frame for %v has sampling resolution %08x, want %08x", r, q.color, want)
		}
	}
}

func TestWebViewBackgroundTabs(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.scale, a.h, a.focused = 1, 700, true
	c := newExtensionClient()
	defer c.stop()
	a.extensions.client = c
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v := &a.web
	v.client = &webClient{ctx: ctx, cancel: cancel, out: make(chan string, 64)}
	v.state = "ready"
	open := func(owner string) *webPane {
		t.Helper()
		ext := &installedExtension{Manifest: &extbridge.Manifest{ID: owner, API: 7}}
		p, err := a.showExtensionWeb(webTab, &extensionWeb{owner: ext, client: c, name: "chat", title: "Chat", html: "Y2hhdA=="})
		must(t, err)
		a.layoutWeb()
		return p
	}
	first := open("test.one")
	first.extension.process = newWebProcess(c.ctx, 1)
	second := open("test.two")
	if !first.opened || first.focused || first.area.w != 0 || !second.focused || a.webInput() != second || a.Tabs[1].Name == a.Tabs[2].Name {
		t.Fatal("switching tabs did not isolate focus, layout and navigation")
	}
	if open("test.one") != first || len(a.Tabs) != 3 || a.webInput() != first || second.focused {
		t.Fatal("showing a hidden page should reveal its original tab")
	}
	navigations := 0
	for len(v.client.out) > 0 {
		if line := <-v.client.out; strings.Contains(line, " html ") {
			navigations++
		}
	}
	if navigations != 2 || first.extension.process.ctx.Err() != nil {
		t.Fatal("switching reloaded a browser or stopped its process")
	}
	must(t, a.moveWeb(second))
	if v.panes[webSide] != second || v.panes[webTab] != first || len(a.Tabs) != 2 {
		t.Fatal("docking a hidden browser moved the wrong tab")
	}
	must(t, a.moveWeb(second))
	if a.webInput() != second || len(a.Tabs) != 3 || v.panes[webSide] != nil {
		t.Fatal("moving to a tab replaced the existing browser")
	}
	a.closeExtensionWebViews("test.one")
	if first.extension.process.ctx.Err() == nil || v.live[first.id] != nil || a.webInput() != second || ctx.Err() != nil {
		t.Fatal("closing a hidden page affected a different owner")
	}
	a.closePage()
	if ctx.Err() == nil || v.client != nil {
		t.Fatal("the last tab left Ombrine running")
	}
}

func TestWorldWebTabsPartialRestore(t *testing.T) {
	a := webSideApp(t)
	x := &a.extensions
	ext := x.installed[0]
	x.runs = make(map[uint64]*extensionRun)
	w := &world{}
	for i, name := range []string{"uninstalled", "tools", "logs", "preview", "extra"} {
		w.WebTabs = append(w.WebTabs, savedWebView{Extension: ext.ID, View: name, Index: i + 1})
	}
	a.queueWebViews(w)
	a.reopenWebViews()
	if len(x.client.out) != 4 {
		t.Fatal("expected only declared views to load")
	}
	tools, logs, preview, extra := <-x.client.out, <-x.client.out, <-x.client.out, <-x.client.out
	a.finishExtension(logs.ID, extbridge.Errorf(extbridge.Cancelled, "cancelled"))
	// Open and close a page manually before the restore reply arrives.
	p, err := a.showExtensionWeb(webTab, &extensionWeb{owner: ext, client: x.client, name: "tools"})
	must(t, err)
	a.removeTab(a.webTabIndex(p), false)
	<-x.client.out // dispose
	for _, m := range []extbridge.Message{extra, tools, preview} {
		var q extbridge.Run
		must(t, json.Unmarshal(m.Data, &q))
		show := webRequest{Run: m.ID, View: q.View, Location: "tab", HTML: "fresh"}
		x.client.webRequest(extbridge.Message{ID: 1, Method: "webviews.show", Extension: m.Extension, Data: extbridge.Data(show)})(a)
		if reply := <-x.client.out; (reply.Error != nil) != (m.ID == tools.ID) {
			t.Fatal("unexpected restore result", q.View, reply.Error)
		}
		a.finishExtension(m.ID, nil)
	}
	saved := a.captureWorld().WebTabs
	if len(saved) != 2 || saved[0].View != "preview" || saved[0].Index != 1 || saved[1].View != "extra" || saved[1].Index != 2 {
		t.Fatal("lost order after a failed or superseded restore", saved)
	}
}

func TestWebViewStatusReveal(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.scale, a.h = 1, 700
	c := newExtensionClient()
	defer c.stop()
	a.extensions.client = c
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v := &a.web
	v.client = &webClient{ctx: ctx, cancel: cancel, out: make(chan string, 64)}
	v.state = "ready"
	owner := &installedExtension{Manifest: &extbridge.Manifest{ID: "test.chat", API: 10}}
	show := func(name string) *webPane {
		t.Helper()
		p, err := a.showExtensionWeb(webExisting, &extensionWeb{owner: owner, client: c, name: name, title: name, html: "Y2hhdA=="})
		must(t, err)
		return p
	}
	side := show("sidebar")
	tab := show("chat")
	a.reserveWebSide()
	a.layoutWeb()
	if v.panes[webSide] != side || v.panes[webTab] != tab || tab.area.w <= 0 {
		t.Fatal("expected a free sidebar, then a tab")
	}
	tab.extension.ready, tab.extension.visible = true, true
	side.extension.ready, side.extension.visible = true, true
	check := func(visible bool) {
		t.Helper()
		select {
		case m := <-c.out:
			var q extbridge.Run
			must(t, json.Unmarshal(m.Data, &q))
			if m.Method != extbridge.WebVisibility || m.Extension != owner.ID || q.Instance != tab.id || q.Visible != visible {
				t.Fatalf("unexpected visibility event %+v", m)
			}
		default:
			t.Fatal("missing visibility event")
		}
	}
	a.activate(0)
	a.layoutWeb()
	check(false)
	if show("chat") != tab {
		t.Fatal("did not find the hidden tab")
	}
	a.layoutWeb()
	check(true)
	if show("sidebar") != side || len(c.out) != 0 || len(a.Tabs) != 2 || v.panes[webTab] != tab || v.panes[webSide] != side {
		t.Fatal("revealing the sidebar moved a view or changed visibility")
	}
}

func TestWebViewCancelWithInheritedOutput(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "helper")
	must(t, os.WriteFile(path, []byte("#!/bin/sh\necho $$\nexec cat\n"), 0700))
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c := &webClient{ctx: ctx, in: make(chan webEvent, 1)}
	done := make(chan error, 1)
	go func() { done <- c.host(backgroundCommand(ctx, path, "webview"), nil) }()
	select {
	case event := <-c.in:
		// Hold another writer after the helper exits.
		writer, err := os.OpenFile("/proc/"+event.line+"/fd/1", os.O_WRONLY, 0)
		must(t, err)
		defer writer.Close()
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("cancellation waited for an inherited output pipe")
	}
}

func TestWebViewOverlay(t *testing.T) {
	var v webViews
	p := &webPane{pixels: box{w: 400, h: 600}, texW: 200, texH: 300}
	p.viewport.w, p.viewport.h = 200, 300
	v.panes[webSide] = p
	now := time.Now()
	p.indicator.read("10 20 100 200 0.99 1 0 0.5", now)
	v.advanceIndicators(now)
	if v.fading || !v.fadeAt.Equal(now.Add(webScrollHold)) {
		t.Fatal("expected idle hold")
	}
	if got := p.thumb(0, 4); got != [4]float32{214, 414, 24, 1} {
		t.Fatal(got)
	}
	if got := p.thumb(1, 4); got != [4]float32{434, 22, 98, 1} {
		t.Fatal(got)
	}
	v.advanceIndicators(now.Add(webScrollHold + webScrollFade/2))
	if !v.repaint || !v.fading || p.indicator.alpha != 0.5 {
		t.Fatal("expected half opacity")
	}
	v.repaint = false
	v.advanceIndicators(now.Add(webScrollHold + webScrollFade))
	if !v.repaint || v.fading || p.thumb(0, 4) != [4]float32{} {
		t.Fatal("expected hidden thumb")
	}
}

func TestWebViewCursor(t *testing.T) {
	a := scrollApp()
	a.win = &window{}
	p := &webPane{id: 2, area: box{10, 80, 300, 200}}
	v := &a.web
	v.live = map[int]*webPane{2: p}
	v.client = &webClient{in: make(chan webEvent, 1), out: make(chan string, 16)}
	v.state = "ready"
	v.panes[webTab] = p
	move := func() {
		t.Helper()
		if !a.webMouse(event{kind: evMouse, x: 90, y: 100}) {
			t.Fatal("missed WebView")
		}
	}
	cursor := func(name string) { v.client.in <- webEvent{line: "cursor 2 " + name}; a.pollWeb() }
	move()
	a.paint = false
	cursor("text")
	move()
	if a.win.cursor != cursorText || a.paint {
		t.Fatal("text cursor should persist without repainting")
	}
	v.leave()
	a.win.pointer(cursorWE)
	cursor("pointer")
	if a.win.cursor != cursorWE {
		t.Fatal("late cursor overrode resize handle")
	}
	move()
	if a.win.cursor != cursorHand {
		t.Fatal("did not restore cached hand on re-entry")
	}
	cursor("default")
	if a.win.cursor != cursorArrow {
		t.Fatal("did not restore arrow")
	}
}

func TestWebViewFontFiles(t *testing.T) {
	a := scrollApp()
	a.scale, a.h = 1, 700
	a.palette = &themes[1]
	a.win = &window{pixelW: 960, pixelH: 700}
	f, err := loadFonts("", dejavuMonoPath)
	must(t, err)
	a.systemFonts = f
	out := make(chan string, 16)
	a.web.client = &webClient{out: out}
	a.web.state = "ready"
	p := &webPane{id: 3, extension: &extensionWeb{html: "dGVzdA=="}}
	a.web.panes[webSide] = p
	a.web.live = map[int]*webPane{3: p}
	a.reserveWebSide()
	a.layoutWeb()
	if len(out) < 3 {
		t.Fatal("no font list before navigation")
	}
	first := <-out
	var files webframe.Fonts
	must(t, json.Unmarshal([]byte(strings.TrimPrefix(first, "0 fonts ")), &files))
	if files.Sans != dejavuSansPath || files.Bold != dejavuBoldPath || files.Mono != dejavuMonoPath || f.sansPath != "" {
		t.Fatal("default font files", files)
	}
	for len(out) > 0 {
		line := <-out
		if strings.HasPrefix(line, "3 html ") {
			fields := strings.Fields(line)
			theme, err := base64.StdEncoding.DecodeString(fields[3])
			must(t, err)
			if strings.Contains(string(theme), files.Sans) {
				t.Fatal("local file in page theme")
			}
		}
	}
	a.layoutWeb()
	if len(out) != 0 {
		t.Fatal("resent unchanged fonts")
	}
	a.systemFonts.path = "relative path.ttf"
	a.layoutWeb()
	if len(out) != 1 {
		t.Fatal("expected a single live font update")
	}
	must(t, json.Unmarshal([]byte(strings.TrimPrefix(<-out, "0 fonts ")), &files))
	if !filepath.IsAbs(files.Mono) || filepath.Base(files.Mono) != "relative path.ttf" {
		t.Fatal(files)
	}
}

func TestWebViewLoadingSpinner(t *testing.T) {
	a := scrollApp()
	a.h = 700
	prepareStatusPainter(a)
	overviewGlyphs(a)
	// Give text a separate atlas row from the spinner and button masks.
	for r, g := range a.small.glyphs {
		g.at.x, g.at.y = int(r), 900
		a.small.glyphs[r] = g
	}
	draw := func(slot int) string {
		t.Helper()
		a.list, a.loading.shown = nil, false
		a.drawWeb(slot)
		var text strings.Builder
		for _, q := range a.list {
			if q.v == 900 {
				text.WriteRune(rune(q.u))
			}
		}
		return text.String()
	}
	for slot, area := range []box{{200, 60, 400, 500}, {600, 60, 360, 600}} {
		a.web.panes[slot] = &webPane{area: area, extension: &extensionWeb{title: "Chat"}}
		a.list = nil
		a.drawLoading(area)
		dots := slices.Clone(a.list)
		for _, state := range []string{"starting", "ready"} {
			a.web.state, a.web.detail = state, ""
			if got := draw(slot); got != "Chat" || !a.loading.shown || !slices.Equal(a.list[max(0, len(a.list)-len(dots)):], dots) {
				t.Fatalf("slot %d, %s: expected only title and centered spinner, got %q", slot, state, got)
			}
		}
		a.web.state, a.web.detail = "error", "Failed"
		if got := draw(slot); a.loading.shown || !strings.Contains(got, "FailedRetry") {
			t.Fatalf("slot %d: missing error or retry action: %q", slot, got)
		}
	}
}

func TestWebViewPendingSidebar(t *testing.T) {
	a := scrollApp()
	a.Width = 250
	a.RightSidebarHidden = true
	a.queueWebViews(&world{WebSide: &savedWebView{Extension: "missing", View: "chat", Width: 410}})
	check := func(want int) {
		t.Helper()
		a.w = 1400
		a.reserveWebSide()
		if a.web.width != want || a.w != 1400-want || a.EmptyRightSidebar {
			t.Fatal(a.web.width, a.w, a.EmptyRightSidebar)
		}
	}
	check(0)
	a.togglePanel(rightPanelButton)
	check(410)
	a.togglePanel(rightPanelButton)
	check(0)
	a.togglePanel(rightPanelButton)
	check(410)
	prepareStatusPainter(a)
	a.drawWebSide()
	if !a.loading.shown {
		t.Fatal("missing spinner while waiting for the saved sidebar")
	}
	a.paint = false
	a.reopenWebViews()
	if !a.paint || a.pendingWebSide() {
		t.Fatal("missing extension left its column reserved")
	}
	check(0)
}

func TestWebViewPendingBrowser(t *testing.T) {
	a := scrollApp()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a.web.client = &webClient{ctx: ctx, cancel: cancel, in: make(chan webEvent, 1), out: make(chan string, 1)}
	a.web.client.in <- webEvent{line: "ready"}
	a.systemFonts.uiFile = "/fonts/test.ttf"
	a.paint = false
	a.queueWebViews(&world{WebSide: &savedWebView{Width: 400}})
	a.pollWeb()
	if ctx.Err() != nil {
		t.Fatal("closed browser while awaiting packaged HTML")
	}
	if a.paint || len(a.web.client.out) != 1 || !strings.HasPrefix(<-a.web.client.out, "0 fonts ") {
		t.Fatal("expected early font setup without repaint")
	}
	a.dropWebView(0)
	a.pollWeb()
	if ctx.Err() == nil || a.web.client != nil {
		t.Fatal("kept idle browser after failed restore")
	}
}

func TestPreloadWebViews(t *testing.T) {
	a := webSideApp(t)
	x := &a.extensions
	scan := x.extensionScan
	x.extensionScan = extensionScan{}
	x.scanning = make(chan extensionScan, 1)
	x.runs = make(map[uint64]*extensionRun)
	a.queueWebViews(&world{WebTabs: []savedWebView{{Extension: "test.chat", View: "tools"}}})
	a.preloadWebViews()
	if len(x.client.out) != 0 || len(x.reopen) != 1 {
		t.Fatal("pending discovery changed the restore")
	}
	x.scanning <- scan
	a.preloadWebViews()
	if len(x.client.out) != 1 || len(x.scanning) != 1 || len(x.installed) != 0 {
		t.Fatal("expected a single early request without applying the scan")
	}
	x.extensionScan = <-x.scanning
	a.reopenWebViews()
	if len(x.client.out) != 1 {
		t.Fatal("duplicate activation after discovery")
	}
	delete(a.Extensions, "test.chat")
	a.queueWebViews(&world{WebTabs: []savedWebView{{Extension: "test.chat", View: "logs"}}})
	x.scanning <- scan
	a.preloadWebViews()
	if len(x.client.out) != 1 || len(x.reopen) != 0 {
		t.Fatal("unapproved restore")
	}
}

func TestWebViewResizePresentsMatchingWidth(t *testing.T) {
	a := scrollApp()
	a.scale, a.w, a.h, a.Width = 1.5, 961, 700, 0
	a.win = &window{pixelW: 1441, pixelH: 1049}
	out := make(chan string, 8)
	a.web.client = &webClient{out: out}
	a.web.state = "ready"
	p := &webPane{id: 3, opened: true, extension: &extensionWeb{}}
	a.web.panes[webSide] = p
	layout := func(width int) {
		t.Helper()
		a.w = 961
		a.reserveWebSide()
		a.layoutWeb()
		if a.web.width != width || p.area.w != width-1 || p.texture != 0 && p.pixels.w != p.texW {
			t.Fatalf("width %d, want %d, frame %d, pixels %+v", a.web.width, width, p.texW, p.pixels)
		}
	}
	layout(360)
	if len(out) != 1 {
		t.Fatal("missing initial size")
	}
	<-out
	p.texture, p.texW, p.texH = 1, p.viewport.w, p.viewport.h
	drag := func(width int) int {
		t.Helper()
		a.resizeWebSide(width)
		want := a.webSidePixels(961, width)
		if len(out) != 1 || <-out != fmt.Sprintf("3 size %d %d 1.50000 1", want.w, want.h) {
			t.Fatal("resize missing or sent twice", width)
		}
		return want.w
	}
	mid := drag(410)
	layout(360)
	drag(520)
	p.texW = mid
	layout(410)
	end := drag(310)
	layout(410)
	p.texW = end
	layout(310)
	if p.resizing || len(out) != 0 {
		t.Fatal("resize did not settle")
	}

	a.webMouse(event{kind: evDown, x: a.w, y: 200, button: 1, clicks: 2})
	want := a.webSidePixels(961, 360)
	if len(out) != 1 || <-out != fmt.Sprintf("3 size %d %d 1.50000 1", want.w, want.h) {
		t.Fatal("double click did not request the default size immediately")
	}
	layout(310)
	p.texW = want.w
	layout(360)
	if p.resizing || len(out) != 0 {
		t.Fatal("reset did not settle")
	}
}

func TestWebViewTabResizePresentsMatchingFrame(t *testing.T) {
	for _, zoom := range []scale{1.25, 1.5} {
		a := scrollApp()
		a.scale, a.w, a.h = zoom, 961, 800
		a.win = &window{pixelW: a.px(a.w) - 1, pixelH: a.px(a.h)}
		a.logs.visible = true
		a.resizeProblems(200)
		out := make(chan string, 16)
		a.web.client = &webClient{out: out}
		a.web.state = "ready"
		p := &webPane{id: 2, opened: true, extension: &extensionWeb{}}
		a.current().page = &extensionPage{web: p}
		layout := func(left, height int) {
			t.Helper()
			a.w = 961
			a.layoutSidebars()
			a.layoutWeb()
			if a.Width != left || a.problemsHeight() != height || p.area.x != left || p.area.y+p.area.h != a.contentBottom()-height ||
				p.texture != 0 && (p.pixels.w != p.texW || p.pixels.h != p.texH || len(out) != 0) {
				t.Fatalf("zoom %v want left %d height %d, got %d %d, area %+v, pixels %+v texture %dx%d, queued %d", zoom, left, height, a.Width, a.problemsHeight(), p.area, p.pixels, p.texW, p.texH, len(out))
			}
		}
		layout(200, 200)
		if len(out) != 1 {
			t.Fatal("missing initial size")
		}
		<-out
		p.texture, p.texW, p.texH = 1, p.viewport.w, p.viewport.h
		drag := func(x, y, left, height int) webViewport {
			t.Helper()
			a.mouse(event{kind: evMouse, x: x, y: y})
			w, h := a.win.pixelW-a.px(left), a.px(a.contentBottom()-height)-p.pixels.y
			if len(out) != 1 || <-out != fmt.Sprintf("2 size %d %d %.5f 1", w, h, zoom) || !p.resizing {
				t.Fatalf("drag %q did not request %dx%d immediately, got %+v", a.drag, w, h, p.viewport)
			}
			return p.viewport
		}
		frame := func(size webViewport) {
			t.Helper()
			if !p.useFrame(size.w, size.h) {
				t.Fatal("rejected closer frame")
			}
			a.paint = false
			a.scheduleWebFrame(p)
			if !a.paint {
				t.Fatal("frame did not schedule layout")
			}
			p.texW, p.texH = size.w, size.h
		}
		a.mouse(event{kind: evDown, x: 200, y: 250, button: 1})
		mid := drag(271, 250, 271, 200)
		layout(200, 200)
		late := drag(359, 250, 359, 200)
		frame(mid)
		layout(271, 200)
		end := drag(183, 250, 183, 200)
		if p.useFrame(late.w, late.h) {
			t.Fatal("accepted late frame after reversal")
		}
		a.mouse(event{kind: evUp, button: 1})
		layout(271, 200)
		frame(end)
		layout(183, 200)

		b := a.contentBottom()
		a.mouse(event{kind: evDown, x: 700, y: b - 201, button: 1})
		end = drag(700, b-284, 183, 283)
		layout(183, 200)
		frame(end)
		layout(183, 283)
		a.mouse(event{kind: evUp, button: 1})

		a.mouse(event{kind: evDown, x: 183, y: b - 283, button: 1})
		end = drag(325, b-215, 325, 215)
		layout(183, 283)
		frame(end)
		layout(325, 215)
		if p.resizing {
			t.Fatal("corner did not settle")
		}
		drag(292, b-250, 292, 250)
		a.current().page = nil
		a.layoutSidebars()
		a.layoutWeb()
		if p.resizing || a.Width != 292 || a.problemsHeight() != 250 {
			t.Fatal("hidden tab held dividers")
		}
	}
}
