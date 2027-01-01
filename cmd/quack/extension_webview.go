package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

type extensionWeb struct {
	owner             *installedExtension
	name, title, html string
	client            *extensionClient
	process           *webProcess
	sequence          int
	ready             bool
	visible           bool
	theme             webTheme
}

type savedWebView struct {
	Extension, View string
	Width           int  `json:",omitempty"` // right sidebar
	Index           int  `json:",omitempty"` // among saved documents and WebViews
	Used            int  `json:",omitempty"`
	Pinned          bool `json:",omitempty"`
	Active          bool `json:",omitempty"`
	slot            int
	run             uint64 // pending in this window only
}

// Merge pending tabs into the checkpoint so a second restart during
// discovery or activation preserves their positions and selection.
func (a *app) saveWebViews(w *world) {
	pending := a.extensions.reopen
	if len(pending) == 0 && len(a.web.live) == 0 {
		return
	}
	if a.pendingWebSide() {
		n := len(pending)
		side := pending[n-1]
		side.Width = a.web.requested
		w.WebSide = &side
		pending = pending[:n-1]
	}
	if p := a.web.panes[webSide]; p != nil && p.extension != nil {
		e := p.extension
		w.WebSide = &savedWebView{Extension: e.owner.ID, View: e.name, Width: a.web.requested}
	}
	// With only WebViews open, the first reply temporarily becomes the
	// current tab while the selected one is still loading.
	awaitingSelection := slices.ContainsFunc(pending, func(s savedWebView) bool { return s.Active })
	index := 0
	for i, t := range a.Tabs {
		if t.diff.external() || t.page != nil && t.page.web == nil {
			continue
		}
		for len(pending) > 0 && pending[0].Index <= index {
			w.WebTabs = append(w.WebTabs, pending[0])
			pending = pending[1:]
			index++
		}
		if t.page != nil {
			e := t.page.web.extension
			w.WebTabs = append(w.WebTabs, savedWebView{
				Extension: e.owner.ID, View: e.name, Index: index,
				Used: t.Used, Pinned: t.Pinned, Active: i == a.Active && !awaitingSelection,
			})
		}
		index++
	}
	w.WebTabs = append(w.WebTabs, pending...)
}

// Sidebars are always queued after the tabs, even as replies arrive out of order.
func (a *app) pendingWebSide() bool {
	pending := a.extensions.reopen
	return len(pending) > 0 && pending[len(pending)-1].slot == webSide
}

func (a *app) queueWebViews(w *world) {
	if a.restricted() {
		return
	}
	tabs := slices.Clone(w.WebTabs)
	if len(tabs) == 0 && w.WebTab != nil {
		tabs = append(tabs, *w.WebTab)
	}
	if w.WebSide != nil {
		// Use the final column width for wrapping and terminal sizing from
		// the first layout. A resize during activation takes precedence.
		a.web.requested = w.WebSide.Width
		tabs = append(tabs, *w.WebSide)
		tabs[len(tabs)-1].slot = webSide
	}
	for i := range tabs {
		tabs[i].run = 0
	}
	a.extensions.reopen = tabs
}

// Remove a request that won't insert a tab. Later positions no longer
// need to leave room for it.
func (a *app) dropWebView(i int) {
	x := &a.extensions
	if x.reopen[i].slot == webSide {
		a.paint = true // release the reserved column
	} else {
		for j := i + 1; j < len(x.reopen); j++ {
			if x.reopen[j].slot == webTab {
				x.reopen[j].Index--
			}
		}
	}
	x.reopen = slices.Delete(x.reopen, i, i+1)
}

// Ask for fresh packaged pages without repeating the commands that opened
// them. Responses can arrive in any order, even within one extension.
func (a *app) reopenWebViews() {
	a.reopenFrom(&a.extensions.extensionScan)
}

// The loader may already have the manifests before the first frame.
// Queue approved pages now, leaving theme and command updates for pollExtensions.
func (a *app) preloadWebViews() {
	x := &a.extensions
	if len(x.reopen) == 0 {
		return
	}
	select {
	case scan := <-x.scanning:
		x.scanning <- scan
		a.reopenFrom(&scan)
	default:
	}
}

func (a *app) reopenFrom(scan *extensionScan) {
	x := &a.extensions
	if x.paused {
		return
	}
	// Limit concurrent requests for packaged HTML. Each completion
	// calls back here to start the next page.
	for i := 0; i < min(4, len(x.reopen)); {
		s := &x.reopen[i]
		if s.run != 0 {
			i++
			continue
		}
		ext := scan.byID(s.Extension)
		if ext == nil || x.disabled[s.Extension] || !a.extensionAllowed(ext) || !a.desktopExtensions() || webHelper() == "" {
			a.dropWebView(i)
			continue
		}
		spec, ok := ext.WebViews[s.View]
		if !ok {
			a.dropWebView(i)
			continue
		}
		q := extbridge.Run{View: s.View, Action: "reopen", Location: "tab"}
		if s.slot == webSide {
			q.Location = "right"
		}
		s.run = a.launchExtension(ext, spec.Title, extbridge.WebMessage, q)
		if s.run == 0 {
			a.dropWebView(i)
			continue
		}
		x.runs[s.run].reopen = true
		// Start the browser alongside the approved extension's HTML request.
		if a.win != nil && a.web.client == nil {
			a.web.start()
		}
		i++
	}
}

// A manual open or move supersedes only that view and, when docking,
// any pending sidebar. Other tabs can still finish opening.
func (a *app) claimWeb(slot int, w *extensionWeb) {
	x := &a.extensions
	for i := len(x.reopen) - 1; i >= 0; i-- {
		s := x.reopen[i]
		if slot == webSide && s.slot == webSide || s.Extension == w.owner.ID && s.View == w.name {
			a.dropWebView(i)
		}
	}
}

func (a *app) restoreWebTab(s savedWebView, p *webPane, earlier int) {
	t := newWebTab(p)
	t.Pinned, t.Used = s.Pinned, s.Used
	// The pending list is in tab order. Earlier pending tabs have no
	// entry in a.Tabs yet, so discount them until their replies arrive.
	i := clamp(s.Index-earlier, 0, len(a.Tabs))
	a.Tabs = slices.Insert(a.Tabs, i, t)
	if i <= a.Active && len(a.Tabs) > 1 {
		a.Active++ // keep the same document selected
	}
	if s.Active && a.undisturbed() {
		// Restore the selected tab without handing it keyboard input.
		focus := a.focus
		a.showTab(i)
		a.focus = focus
	}
}

type webTheme struct {
	palette    *palette
	sans, mono string
	size       float64
}

func (a *app) updateWebTheme(p *webPane) {
	w := p.extension
	if w == nil || !w.ready || a.palette == nil {
		return
	}
	theme := webTheme{a.palette, a.sansName, a.monoName, a.prefs.InterfaceSize}
	if w.theme == theme {
		return
	}
	a.web.send(p.id, "message "+a.webThemePacket(w))
}

// Capture the exact values sent on navigation so readiness only sends a
// follow-up if the theme changed while the page was loading.
func (a *app) webThemePacket(w *extensionWeb) string {
	if a.palette == nil {
		return ""
	}
	w.theme = webTheme{a.palette, a.sansName, a.monoName, a.prefs.InterfaceSize}
	color := func(c ink) string { return fmt.Sprintf("#%06x", uint32(c)&0xffffff) }
	values := map[string]string{
		"background": color(a.bg), "panel": color(a.pane),
		"foreground": color(a.fg), "muted": color(a.dim),
		"border": color(a.border), "accent": color(a.blue),
		"error": color(a.red), "success": color(a.green),
		"font": strconv.Quote(a.sansName) + ",system-ui",
		"mono": strconv.Quote(a.monoName) + ",monospace",
		"size": fmt.Sprintf("%gpx", a.prefs.InterfaceSize),
	}
	values["scheme"] = "dark"
	if a.palette.lightBackground() {
		values["scheme"] = "light"
	}
	return base64.StdEncoding.EncodeToString(extbridge.Data(map[string]any{"theme": values}))
}

func (w *extensionWeb) dispose(id int) {
	if w.process != nil {
		w.process.cancel()
	}
	if w.client.ctx.Err() == nil && !w.client.send(extbridge.Message{Kind: extbridge.Event, Extension: w.owner.ID, Method: extbridge.WebDispose, Data: extbridge.Data(id)}) {
		w.client.stop()
	}
}

const webExisting = -1 // reveal in place, or use a free sidebar before creating a tab

func (a *app) showExtensionWeb(slot int, w *extensionWeb) (*webPane, error) {
	v := &a.web
	for _, p := range v.live {
		if p.extension.owner.ID == w.owner.ID && p.extension.name == w.name {
			if slot != webExisting && (p == v.panes[webSide]) != (slot == webSide) {
				return p, a.moveWeb(p)
			}
			a.revealWeb(p)
			return p, nil
		}
	}
	if slot == webExisting {
		slot = webSide
		if v.panes[webSide] != nil {
			slot = webTab
		}
		// Respect tabs and sidebars still being restored at project open.
		for _, pending := range a.extensions.reopen {
			if pending.Extension == w.owner.ID && pending.View == w.name {
				slot = pending.slot
				break
			}
			if pending.slot == webSide {
				slot = webTab
			}
		}
	}
	if slot == webSide && v.panes[webSide] != nil {
		return nil, webSideOccupied()
	}
	a.claimWeb(slot, w)
	p := a.createWeb(slot, w)
	a.revealWeb(p)
	return p, nil
}

func webSideOccupied() error {
	return extbridge.Errorf(extbridge.Busy, "Close the other WebView sidebar first")
}

// Transfer the live browser before removing its old tab. The normal tab
// cleanup then has no browser to dispose. No navigation or process restart.
func (a *app) moveWeb(p *webPane) error {
	v := &a.web
	if p == v.panes[webSide] {
		a.claimWeb(webTab, p.extension)
		v.panes[webSide] = nil
	} else {
		if v.panes[webSide] != nil {
			return webSideOccupied()
		}
		a.claimWeb(webSide, p.extension)
		if v.panes[webTab] == p {
			v.panes[webTab] = nil
		}
		v.panes[webSide] = p
		a.removeTab(a.webTabIndex(p), false)
	}
	a.revealWeb(p)
	return nil
}

func (a *app) closeExtensionWebViews(owner string) {
	for _, p := range a.web.live {
		if owner != "" && p.extension.owner.ID != owner {
			continue
		}
		if p == a.web.panes[webSide] {
			a.closeWeb(p)
		} else {
			a.removeTab(a.webTabIndex(p), false)
		}
	}
}

type webRequest struct {
	Workspace                     bool
	Title                         string
	Run                           uint64
	View, Location, HTML, Program string
	Instance, Process             int
	Payload                       json.RawMessage
}

// Parse and encode on the extension reader, outside the UI budget.
func (c *extensionClient) webRequest(m extbridge.Message) func(*app) {
	var q webRequest
	if json.Unmarshal(m.Data, &q) != nil || len(q.Payload) > extbridge.MaxText || len(q.HTML) > 2<<20 {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "Invalid WebView request"))
		return nil
	}
	q.Title = extensionText(q.Title, 160)
	var packet string
	if m.Method == "webviews.post" {
		if len(q.Payload) == 0 || len(q.Payload) > 256<<10 {
			c.reply(m.ID, nil, extbridge.Errorf(extbridge.TooLarge, "Expected up to 256 KiB of JSON"))
			return nil
		}
		packet = base64.StdEncoding.EncodeToString(extbridge.Data(map[string]json.RawMessage{"payload": q.Payload}))
	}
	return func(a *app) {
		fail := func(code, text string) { c.reply(m.ID, nil, extbridge.Errorf(code, text)) }
		if m.Method == "webviews.show" {
			r := c.running(a, m, q.Run)
			if r == nil {
				return
			}
			spec, ok := r.ext.WebViews[q.View]
			if !ok || r.ext.API < 7 || !a.extensionAllowed(r.ext) || q.HTML == "" || (q.Location != "right" && q.Location != "tab" && !(q.Location == "existing" && r.ext.API >= 10)) {
				fail(extbridge.InvalidArgument, "Unknown WebView or location")
				return
			}
			if webHelper() == "" || !a.desktopExtensions() {
				fail(extbridge.NotFound, "WebViews require a local project and quack-ext beside Quack")
				return
			}
			slot := webSide
			switch q.Location {
			case "existing":
				slot = webExisting
			case "tab":
				slot = webTab
			}
			w := &extensionWeb{owner: r.ext, name: q.View, title: spec.Title, html: q.HTML, client: c}
			if r.reopen {
				x := &a.extensions
				i := slices.IndexFunc(x.reopen, func(s savedWebView) bool {
					return s.run == q.Run && s.slot == slot && s.View == w.name && s.Extension == w.owner.ID
				})
				if i < 0 || slot == webSide && a.web.panes[webSide] != nil {
					fail(extbridge.Cancelled, "The WebView changed")
					return
				}
				s := x.reopen[i]
				x.reopen = slices.Delete(x.reopen, i, i+1)
				p := a.createWeb(slot, w)
				if slot == webTab {
					a.restoreWebTab(s, p, i)
				}
				a.paint = true
				c.reply(m.ID, p.id, nil)
				return
			}
			p, err := a.showExtensionWeb(slot, w)
			if err != nil {
				c.reply(m.ID, nil, err)
				return
			}
			r.origin = a.extensionOrigin()
			c.reply(m.ID, p.id, nil)
			return
		}
		p := a.web.live[q.Instance]
		if p == nil || p.extension == nil || p.extension.client != c || p.extension.owner.ID != m.Extension || !a.extensionAllowed(p.extension.owner) {
			fail(extbridge.Cancelled, "The WebView was closed")
			return
		}
		w := p.extension
		proc := w.process
		switch m.Method {
		case "webviews.setTitle":
			if w.owner.API < 16 {
				fail(extbridge.PermissionDenied, "WebView titles require API 16")
				return
			}
			title := q.Title
			if title == "" {
				title = w.owner.WebViews[w.name].Title
			}
			if title != w.title {
				w.title = title
				if i := a.webTabIndex(p); i >= 0 {
					t := a.Tabs[i]
					t.Title, t.page.title = title, title
				}
				a.paint = true
			}
		case "webviews.post":
			if !w.ready || a.web.state != "ready" {
				fail(extbridge.Busy, "The WebView is not ready")
				return
			}
			a.web.send(p.id, "message "+packet)
		case "webviews.start":
			args := w.owner.Permissions.Processes[q.Program]
			if len(args) == 0 || a.remote != nil {
				fail(extbridge.PermissionDenied, "Declare the interactive command in permissions.processes")
				return
			}
			if !w.ready || proc != nil && proc.ctx.Err() == nil {
				fail(extbridge.Busy, "The view is not ready or already has a running process")
				return
			}
			if a.webProcessRoot() == "" {
				fail(extbridge.PermissionDenied, "Select an unrestricted local workspace folder to run this program")
				return
			}
			c.authorize(a, m.ID, a.tool(w.owner, args[0], "process"), func(tool toolRequest, err error) {
				if err != nil {
					c.reply(m.ID, nil, err)
					return
				}
				if a.web.live[q.Instance] != p || w.process != proc || !w.ready {
					fail(extbridge.Cancelled, "The WebView changed")
					return
				}
				w.sequence++
				proc = newWebProcess(c.ctx, w.sequence)
				proc.tool = tool
				w.process = proc
				if entry := w.owner.Permissions.BackgroundProcesses[q.Program]; entry != "" {
					proc.address = a.workerAddress(w.owner, q.Program)
					proc.record = backgroundRecord(w.owner, proc.address)
					proc.worker = extbridge.Background{Directory: w.owner.dir, Entry: entry}
					a.watchStatus(w.owner, q.Program, proc)
				}
				a.extensions.webWorkers.Go(func() { proc.run(tool.root, args) })
				if q.Workspace && a.workspace != nil {
					c.reply(m.ID, map[string]any{"process": proc.id, "folders": a.processRoots(tool)}, nil)
				} else {
					c.reply(m.ID, proc.id, nil)
				}
			})
			return
		case "webviews.next", "webviews.send", "webviews.stop":
			if proc == nil || proc.id != q.Process {
				fail(extbridge.Cancelled, "The process has ended")
				return
			}
			switch m.Method {
			case "webviews.next":
				// One parked reader per program must not occupy a general
				// extension worker or be interrupted by unrelated work.
				if !proc.reading.CompareAndSwap(false, true) {
					fail(extbridge.Busy, "Already reading process output")
					return
				}
				go func() {
					batch, err := proc.next()
					c.reply(m.ID, batch, err)
				}()
				return
			case "webviews.stop":
				if proc.address != "" {
					a.extensions.webWorkers.Go(func() { stopBackground(proc.address) })
				}
				proc.cancel()
			case "webviews.send":
				if len(q.Payload) == 0 || proc.ctx.Err() != nil {
					fail(extbridge.Cancelled, "The process has stopped")
					return
				}
				select {
				case proc.input <- q.Payload:
				default:
					fail(extbridge.Busy, "The process is not reading input")
					return
				}
			}
		default:
			fail(extbridge.InvalidArgument, "Unknown WebView method")
			return
		}
		c.reply(m.ID, nil, nil)
	}
}

// Each browser interaction has a short-lived command context. Nothing from
// the page can choose the target extension, the child command or the run ID.
func (a *app) webMessage(p *webPane, data []byte) {
	w := p.extension
	if w == nil || w.client != a.extensions.client || w.client.ctx.Err() != nil || !a.extensionAllowed(w.owner) {
		return
	}
	q := extbridge.Run{View: w.name, Instance: p.id}
	if string(data) == "ready" {
		if w.ready {
			return
		}
		w.ready = true
		w.visible = p.area.w > 0
		q.Visible = w.visible
		a.updateWebTheme(p)
		q.Action = "ready"
	} else {
		if !w.ready || len(data) > 64<<10 || !json.Valid(data) {
			return
		}
		q.Payload = data
	}
	if q.Action != "ready" && len(a.extensions.runs) >= 32 {
		return
	}
	if id := a.launchExtension(w.owner, w.title, extbridge.WebMessage, q); id != 0 {
		a.extensions.runs[id].web = p
	}
}

func (p *webPane) visibility(visible bool) {
	w := p.extension
	if w == nil || !w.ready || w.visible == visible || w.owner.API < 10 {
		return
	}
	w.visible = visible
	if w.client.ctx.Err() == nil && !w.client.send(extbridge.Message{Kind: extbridge.Event, Extension: w.owner.ID, Method: extbridge.WebVisibility, Data: extbridge.Data(extbridge.Run{Instance: p.id, Visible: visible})}) {
		w.client.stop()
	}
}
