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
	theme             webTheme
}

type savedWebView struct {
	Extension, View string
	Width           int    `json:",omitempty"` // right sidebar
	Index           int    `json:",omitempty"` // among the tabs kept by checkpointTabs
	Used            int    `json:",omitempty"`
	Pinned          bool   `json:",omitempty"`
	Active          bool   `json:",omitempty"`
	run             uint64 // pending in this window only
}

func (a *app) saveWebView(slot int) *savedWebView {
	p := a.web.panes[slot]
	if p == nil {
		// A second restart can interrupt discovery or activation.
		return a.extensions.reopen[slot]
	}
	w := p.extension
	if w == nil {
		return nil
	}
	s := &savedWebView{Extension: w.owner.ID, View: w.name}
	if slot == webSide {
		s.Width = a.web.requested
		return s
	}
	for i, t := range a.Tabs {
		if t.page == nil {
			s.Index++
		} else if t.page.web {
			s.Used, s.Pinned, s.Active = t.Used, t.Pinned, i == a.Active
			return s
		}
	}
	return nil
}

// Ask for fresh packaged pages without repeating the commands that opened
// them. Either view can arrive first, even when both share one extension.
func (a *app) reopenWebViews() {
	x := &a.extensions
	for slot, s := range x.reopen {
		if s == nil || s.run != 0 {
			continue
		}
		x.reopen[slot] = nil
		ext := x.byID(s.Extension)
		if ext == nil || !a.extensionAllowed(ext) || a.remote != nil || webDownloadSize() == 0 {
			continue
		}
		spec, ok := ext.WebViews[s.View]
		if !ok {
			continue
		}
		q := extbridge.Run{View: s.View, Action: "reopen", Location: "right"}
		if slot == webTab {
			q.Location = "tab"
		}
		if id := a.launchExtension(ext, spec.Title, extbridge.WebMessage, q); id != 0 {
			s.run = id
			x.runs[id].reopen = true
			x.reopen[slot] = s
		}
	}
}

// A manual open or move takes priority over a late restore, even if the
// user closes the new browser before the old request finishes.
func (a *app) claimWeb(slot int, w *extensionWeb) {
	for at, s := range a.extensions.reopen {
		if s != nil && (slot == at || s.Extension == w.owner.ID && s.View == w.name) {
			a.extensions.reopen[at] = nil
		}
	}
}

func (a *app) restoreWebTab(s *savedWebView, title string) {
	t := newWebTab(title)
	t.Pinned, t.Used = s.Pinned, s.Used
	i := clamp(s.Index, 0, len(a.Tabs))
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
	w.theme = theme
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
	a.web.sendText(p, "message", string(extbridge.Data(map[string]any{"theme": values})))
}

func (w *extensionWeb) dispose(id int) {
	if w.process != nil {
		w.process.cancel()
	}
	if w.client.ctx.Err() == nil && !w.client.send(extbridge.Message{Kind: extbridge.Event, Extension: w.owner.ID, Method: extbridge.WebDispose, Data: extbridge.Data(id)}) {
		w.client.stop()
	}
}

func (a *app) showExtensionWeb(slot int, w *extensionWeb) (*webPane, error) {
	for at, p := range a.web.panes {
		if p != nil && p.extension != nil && p.extension.owner.ID == w.owner.ID && p.extension.name == w.name {
			if at == slot {
				a.revealWeb(slot)
				return p, nil
			}
			return p, a.moveWeb(at)
		}
	}
	if a.web.panes[slot] != nil {
		return nil, webOccupied(slot)
	}
	a.createWeb(slot, w)
	a.revealWeb(slot)
	return a.web.panes[slot], nil
}

func webOccupied(slot int) error {
	if slot == webTab {
		return extbridge.Errorf(extbridge.Busy, "Close the other WebView tab first")
	}
	return extbridge.Errorf(extbridge.Busy, "Close the other WebView sidebar first")
}

// Transfer the live browser before removing its old tab. The normal tab
// cleanup then has no browser to dispose. No navigation or process restart.
func (a *app) moveWeb(from int) error {
	to := 1 - from
	v := &a.web
	if v.panes[to] != nil {
		return webOccupied(to)
	}
	a.claimWeb(to, v.panes[from].extension)
	v.panes[to], v.panes[from] = v.panes[from], nil
	if from == webTab {
		a.removeTab(a.webTabIndex(), false)
	}
	a.revealWeb(to)
	return nil
}

func (a *app) closeExtensionWebViews(owner string) {
	for slot, p := range a.web.panes {
		if p == nil || p.extension == nil || owner != "" && p.extension.owner.ID != owner {
			continue
		}
		if slot == webTab {
			a.removeTab(a.webTabIndex(), false)
		} else {
			a.closeWeb(webSide)
		}
	}
}

type webRequest struct {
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
			if !ok || r.ext.API < 7 || !a.extensionAllowed(r.ext) || q.HTML == "" || (q.Location != "right" && q.Location != "tab") {
				fail(extbridge.InvalidArgument, "Unknown WebView or location")
				return
			}
			if webDownloadSize() == 0 || a.remote != nil {
				fail(extbridge.NotFound, "WebViews require a local Linux build with quack-webview")
				return
			}
			slot := webSide
			if q.Location == "tab" {
				slot = webTab
			}
			w := &extensionWeb{owner: r.ext, name: q.View, title: spec.Title, html: q.HTML, client: c}
			if r.reopen {
				s := a.extensions.reopen[slot]
				if s == nil || s.run != q.Run || s.View != q.View || a.web.panes[slot] != nil {
					fail(extbridge.Cancelled, "The WebView changed")
					return
				}
				a.createWeb(slot, w)
				if slot == webTab {
					a.restoreWebTab(s, w.title)
				} else {
					a.web.requested = s.Width
				}
				a.paint = true
				c.reply(m.ID, a.web.panes[slot].id, nil)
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
		p := a.web.byID(q.Instance)
		if p == nil || p.extension == nil || p.extension.client != c || p.extension.owner.ID != m.Extension || !a.extensionAllowed(p.extension.owner) {
			fail(extbridge.Cancelled, "The WebView was closed")
			return
		}
		w := p.extension
		proc := w.process
		switch m.Method {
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
			w.sequence++
			proc = newWebProcess(c.ctx, w.sequence)
			w.process = proc
			root := a.root
			if entry := w.owner.Permissions.BackgroundProcesses[q.Program]; entry != "" {
				proc.address = backgroundAddress(root, w.owner, q.Program)
				proc.worker = extbridge.Background{Directory: w.owner.dir, Entry: entry}
			}
			a.extensions.webWorkers.Go(func() { proc.run(root, args) })
			c.reply(m.ID, proc.id, nil)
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
