package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// The window never waits for an extension. The UI only adds messages to
// client.out without blocking, and runs what workers put in client.inbox for
// at most extensionBudget per frame. Workers start the process, use its pipes
// and read files.
const (
	extensionBudget     = time.Millisecond
	extensionChanges    = 250 * time.Millisecond // after the last edit
	extensionNotices    = 250 * time.Millisecond // between two of them
	extensionLabel      = 400 * time.Millisecond // until a slow command says so
	extensionLinks      = 2 * time.Second        // between two links of a run
	extensionInbox      = 256
	maxExtensionEdits   = 1000
	maxExtensionChoices = 1000
)

// Commands of extensions come after the built-in ones. Look them up by name,
// since loading another extension moves the numbers.
const extensionCommands commandID = 1 << 20

const extensionsFile = "extensions.json"

type extensionConfig struct {
	Folders   []string                   // outside the extensions folder
	Installed map[string]extensionSource `json:",omitempty"` // from Git, by ID
}

type installedExtension struct {
	*extbridge.Manifest
	dir    string
	linked bool // from extensionsFile
	source extensionSource
}

// What the user allows. The same ID and rights from somewhere else is another
// extension.
func (x *installedExtension) grant() string {
	if x.source.URL != "" {
		return x.Digest() + " " + x.source.URL
	}
	if x.dir != "" {
		return x.Digest() + " " + x.dir
	}
	return x.Digest()
}

type extensionCommand struct {
	command
	shortcut string // suggested
	ext      *installedExtension
	id       string
	view     bool // show the view with this ID
}

type extensionScan struct {
	associations    *fileAssociations
	installed       []*installedExtension
	commands        []extensionCommand
	sidebarCommands []extensionCommand
	problems        []string
	themes          map[string]savedTheme
	removed         string                      // confirmed uninstall, even if an unrelated pack failed to load
	incomplete      bool                        // missing entries cannot establish removal
	servers         map[string]*extensionServer // by extension or name of the file
	wraps           map[extensionWrap][]string
}

type extensionStatus struct {
	ext *installedExtension
	extbridge.Status
}

// Everything here belongs to the UI thread, except for the client's channels.
type extensionStore struct {
	webWorkers sync.WaitGroup
	reopen     []savedWebView // pending tabs in order, then the optional sidebar
	hint       *hintRequest
	hintWork   chan func(*app)
	link       string // waits for the extension scan and an idle prompt
	catalog    catalog
	scanned    bool
	scanning   chan extensionScan
	extensionScan
	done       string // to say when the scan ends without problems
	fetched    chan func(*app)
	stopFetch  context.CancelCauseFunc
	chosen     chan func(*app) // while the folder picker is open
	stopChoice context.CancelFunc
	pending    *extensionPackage
	served     map[string]*extensionServer
	serving    *extensionServer // the last one that quack-lsp was asked for
	client     *extensionClient
	extensionRecovery
	serial       uint64 // of documents, for revisions
	next         uint64 // call to the host
	runs         map[uint64]*extensionRun
	programs     programSet
	loads        map[uint64]viewLoad
	view         *extensionView
	page         *extensionPage
	status       []extensionStatus
	feeds        map[statusSource]*statusFeed
	statusEvents chan statusChange
	counters     []statusCounter
	input        time.Time // the last key or movement
	watched      *document
	awaitFile    bool
	version      uint64
	changed      time.Time // when to tell extensions about it
	notice       string    // waits for its turn
	icon         symbol
	noticeAt     time.Time // earliest time for the next one
}

type extensionRun struct {
	web            *webPane
	reopen         bool
	selection      *selectionSnapshot
	view           *extensionView
	cancelled      bool
	programStarted bool
	stopPrograms   bool
	createdDraft   bool
	openedPage     bool
	stopFormat     context.CancelFunc
	ext            *installedExtension
	name           string
	origin         extensionOrigin
	labelAt        time.Time
	linkAt         time.Time // earliest time to open the next link
	ask            uint64    // of the host, answered by the picker
	picker         *commandPalette
}

// Where the user was. A result only takes the focus while that hasn't changed.
type extensionOrigin struct {
	group   *editorGroup
	tab     *tab
	doc     *document
	version uint64
	caret   cursor
	focus   string
}

func (a *app) setExtensionStatus(ext string, s extbridge.Status) {
	x := &a.extensions
	i := slices.IndexFunc(x.status, func(v extensionStatus) bool { return v.ext.ID == ext })
	at := slices.IndexFunc(x.installed, func(v *installedExtension) bool { return v.ID == ext })
	switch {
	case i >= 0 && s.Text == "":
		x.status = slices.Delete(x.status, i, i+1)
	case i >= 0:
		x.status[i].Status = s
	case s.Text != "" && at >= 0:
		x.status = append(x.status, extensionStatus{x.installed[at], s})
	}
	a.paint = true
}

// Whether something else has the user's attention.
func (a *app) undisturbed() bool {
	return a.picker == nil && a.dialog == "" && a.settings == nil && a.treeMenu == nil && a.naming == nil && !a.quit && !a.closeProject
}

func (a *app) extensionOrigin() extensionOrigin {
	o := extensionOrigin{tab: a.current(), doc: a.doc(), focus: a.focus}
	if a.groups != nil {
		o.group = a.groups.focus
	}
	if o.doc != nil {
		o.version, o.caret = o.doc.version, o.doc.main()
	}
	return o
}

// The answer to a picker or prompt. Closing it in any other way counts as none.
func (c *extensionClient) answer(a *app, r *extensionRun, v any) {
	if r.ask == 0 {
		return
	}
	c.reply(r.ask, v, nil)
	r.ask, r.picker = 0, nil
	r.origin = a.extensionOrigin()
}

func (c *extensionClient) trackPicker(a *app, r *extensionRun, ask uint64) {
	r.ask, r.picker = ask, a.picker
	a.picker.cancel = func() { c.answer(a, r, nil) }
	if a.picker.focus == "web" {
		a.picker.returnWeb = a.web.panes[a.web.focus]
	}
}

func (a *app) pickFor(c *extensionClient, r *extensionRun, ask uint64, title string, items []extbridge.PickItem) {
	if len(items) == 0 {
		a.message("No results")
		c.reply(ask, nil, nil)
		return
	}
	list := make([]menuAction, len(items))
	for i, v := range items {
		list[i] = choice(iconRight, v.Label, func() { c.answer(a, r, i) }).noted(v.Note)
	}
	if title == "" {
		title = r.name
	}
	a.syncMenu(choice(iconExtension, title, nil), list...)
	c.trackPicker(a, r, ask)
}

func (a *app) promptFor(c *extensionClient, r *extensionRun, ask uint64, title, value string) {
	a.askText(title, value, func(s string) { c.answer(a, r, s) })
	// ctx.prompt distinguishes an empty answer from cancellation (null).
	a.picker.allowEmpty = true
	c.trackPicker(a, r, ask)
}

func (a *app) cancelAsk(ask uint64) {
	for _, r := range a.extensions.runs {
		if r.ask == ask && r.picker != nil && a.picker == r.picker {
			r.ask = 0
			a.finishCommands(false)
		}
	}
}

type extensionOpenTarget struct {
	extbridge.Position
	Symbol *string
}

func (c *extensionClient) openFor(a *app, r *extensionRun, id uint64, name string, p *extensionOpenTarget) {
	root, rel, remote, problem := a.extensionFileTarget(name)
	if problem != nil {
		c.reply(id, nil, problem)
		return
	}
	// A missing file or a slow disk must not hold up the window.
	c.worker(id, func() {
		var err error
		if remote == nil {
			err = checkExtensionFile(root, rel)
		}
		if err != nil {
			c.reply(id, nil, err)
			return
		}
		c.post(func(a *app) {
			if !c.inPlace(a, r, id) {
				return
			}
			switch {
			case p == nil:
				a.open(name)
			case p.Symbol != nil:
				a.openFileSymbol(name, *p.Symbol)
			default:
				a.openExtensionLocation(name, &p.Position)
			}
			r.origin = a.extensionOrigin()
			c.reply(id, nil, nil)
		})
	})
}

func checkExtensionFile(root, name string) error {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	info, err := dir.Stat(name)
	if err == nil && !info.Mode().IsRegular() {
		return extbridge.Errorf(extbridge.InvalidArgument, name+" is not a file")
	}
	if errors.Is(err, os.ErrNotExist) {
		return extbridge.Errorf(extbridge.NotFound, "There is no file "+filepath.ToSlash(name))
	}
	return err
}

func (a *app) openExtensionLocation(name string, p *extbridge.Position) {
	if p == nil {
		a.open(name)
		return
	}
	a.openLocation(name + ":" + strconv.Itoa(max(0, p.Line)+1) + ":" + strconv.Itoa(max(0, p.Character)+1))
}

// Ask once in each project, and again when the extension wants more.
func (a *app) startExtension(c extensionCommand) { a.startTarget(c, nil) }

func (a *app) startTarget(c extensionCommand, target *extbridge.CommandTarget) {
	if a.extensions.disabled[c.ext.ID] {
		a.message(c.ext.Name + " is disabled · Use Extensions: Reload to try again")
		return
	}
	run := func() {
		if c.view {
			a.openExtensionView(c.ext, c.id)
		} else {
			a.launchExtension(c.ext, c.name, extbridge.RunCommand, extbridge.Run{Command: c.id, Target: target})
		}
	}
	if a.extensionAllowed(c.ext) {
		run()
		return
	}
	a.askExtension(c.ext, run)
}

func (a *app) askExtension(ext *installedExtension, then func()) {
	if a.blockRestricted() {
		return
	}
	allow := choice(iconCheck, "Allow "+ext.Name+" in this project", func() {
		a.allowExtension(ext)
		then()
	})
	list := []menuAction{cancelChoice(), allow}
	a.askMenu(choice(iconWarning, "Allow "+ext.Name+"?", nil), append(list, permissionList(ext)...)...)
}

func permissionList(ext *installedExtension) (list []menuAction) {
	for _, s := range ext.Describe() {
		list = append(list, section("It can", choice(iconRight, s, nil))...)
	}
	return list
}

func (a *app) showPermissions(ext *installedExtension) {
	a.askMenu(choice(iconInfo, "Permissions of "+ext.Name, nil), append([]menuAction{closeChoice()}, permissionList(ext)...)...)
}

// Ask the host for something. Start it if needed, but never wait for it.
func (a *app) callExtension(ext *installedExtension, method string, q extbridge.Run) (uint64, error) {
	q.ProxyFiles = a.workspace != nil || a.remote != nil
	q.PrivateStorage = a.PrivateStorage
	q.Dir, q.Root, q.Allowed, q.Source = ext.dir, a.root, ext.Digest(), ext.source.URL
	return a.sendExtension(ext, method, extbridge.Data(q))
}

func (a *app) sendExtension(ext *installedExtension, method string, data json.RawMessage) (uint64, error) {
	x := &a.extensions
	if a.restricted() {
		return 0, errors.New(restrictedNotice)
	}
	if x.paused || x.disabled[ext.ID] {
		return 0, errors.New(ext.Name + " stopped · Use Extensions: Reload to try again")
	}
	if x.client == nil {
		a.startExtensionHost()
	} else if x.client.ctx.Err() != nil {
		// Let pollExtensions drain the exit notification before replacing it.
		return 0, errors.New("Extension host is stopping")
	}
	x.next++
	if !x.client.send(extbridge.Message{ID: x.next, Kind: extbridge.Call, Extension: ext.ID, Method: method, Data: data}) {
		return 0, errors.New("The extensions are busy")
	}
	if x.active == nil {
		x.active = make(map[string]bool)
	}
	x.active[ext.ID] = true
	return x.next, nil
}

func (a *app) launchExtension(ext *installedExtension, name, method string, q extbridge.Run) uint64 {
	id, err := a.callExtension(ext, method, q)
	if err != nil {
		a.notify(iconWarning, err.Error())
		return 0
	}
	a.extensions.runs[id] = &extensionRun{ext: ext, name: name, origin: a.extensionOrigin(), labelAt: time.Now().Add(extensionLabel)}
	if method == extbridge.OpenItem || method == extbridge.RunAction {
		a.extensions.runs[id].view = a.extensions.view
	}
	return id
}

func (a *app) finishExtension(id uint64, err *extbridge.Error) {
	r := a.extensions.runs[id]
	if r == nil {
		return
	}
	if c := a.extensions.client; c != nil && c.query != nil && c.query.run == id {
		c.query.cancel()
	}
	delete(a.extensions.runs, id)
	if r.programStarted && r.view != nil {
		a.paint = true
	}
	if r.reopen {
		for i, s := range a.extensions.reopen {
			if s.run == id {
				a.dropWebView(i)
				break
			}
		}
		if a.extensions.scanning == nil {
			a.reopenWebViews()
		}
	}
	if r.picker != nil && a.picker == r.picker {
		r.ask, r.picker = 0, nil
		a.finishCommands(false)
	}
	if r.stopFormat != nil {
		r.stopFormat()
	}
	a.extensions.programs.stop(func(p *extensionProgram) bool { return p.run == r }) // nothing waits for them
	if err == nil || err.Code == extbridge.Cancelled {
		return
	}
	if err.Code == extbridge.UserMoved {
		a.message(r.name + " stopped, since you went on to something else")
		return
	}
	first, _, _ := strings.Cut(err.Message, "\n")
	a.notify(iconWarning, r.ext.Name+" · "+extensionText(first, 200))
}

// Returns at once. The host ends when its input closes, or is killed.
func (a *app) stopExtensions() {
	a.extensions.active = nil
	a.extensions.reopen = nil
	a.closeExtensionWebViews("")
	a.cancelHints()
	if p := a.extensions.page; p != nil && p.owner != nil {
		a.hidePage()
	}
	if c := a.extensions.client; c != nil {
		c.stop()
		a.extensions.client = nil
		a.clearAnnotations("")
	}
	a.extensions.runs, a.extensions.loads, a.extensions.status = nil, nil, nil
	a.removeFeeds(func(key statusSource) bool { return key.process == "" })
	a.stopView("Extensions stopped · Click to try again")
}

// Tell running extensions. This never starts one.
func (a *app) extensionEvent(name, path string) {
	if c := a.extensions.client; c != nil {
		c.send(extbridge.Message{Kind: extbridge.Event, Method: name, Data: extbridge.Data(map[string]string{"path": filepath.ToSlash(path)})})
	}
}

func (a *app) pollExtensions(now time.Time) {
	x := &a.extensions
	if !x.scanned && a.win != nil && !a.paint { // after the first frame
		a.scanExtensions()
	}
	if x.scanning != nil {
		select {
		case s := <-x.scanning:
			a.removeFeeds(nil)
			x.scanning, x.extensionScan = nil, s
			if a.welcome == nil {
				for _, ext := range x.installed {
					if a.restricted() {
						a.stopRestrictedWorker(ext)
					} else {
						a.startStatusFeeds(ext)
					}
				}
				a.checkServers()
			}
			a.extensionsFound()
			if a.welcome == nil {
				a.reopenWebViews()
			}
			if len(s.problems) > 0 {
				a.notify(iconWarning, "Extensions · "+extensionText(s.problems[0], 200))
			} else if x.done != "" {
				a.message(x.done)
			}
			x.done = ""
		default:
		}
	}
	if x.chosen != nil {
		select {
		case f := <-x.chosen:
			x.stopChoice()
			x.chosen, x.stopChoice = nil, nil
			f(a)
		default:
		}
	}
	if x.fetched != nil {
		select {
		case f := <-x.fetched:
			x.fetched, x.stopFetch = nil, nil
			f(a)
		default:
		}
	}
	a.pollStatusFeeds()
	a.pollRegistry()
	a.reviewInstall()
	if a.welcome != nil {
		return
	}
	if x.prompt && a.picker == nil && a.dialog == "" {
		a.extensionCrashMenu()
	}
	a.pollHints(now)
	a.pollView(now)
	a.pollPage()
	if x.client == nil {
		return
	}
	for start := now; ; {
		f := x.client.take()
		if f == nil {
			break
		}
		f(a)
		if x.client == nil {
			break
		}
		if now = time.Now(); now.Sub(start) >= extensionBudget {
			break
		}
	}
	if x.notice != "" && !now.Before(x.noticeAt) {
		a.notify(x.icon, x.notice)
		x.notice, x.noticeAt = "", now.Add(extensionNotices)
	}
	if x.client == nil {
		return
	}
	for _, r := range x.runs {
		if r.picker != nil && a.picker != r.picker {
			p := r.picker
			r.picker = nil
			if p.cancel != nil {
				p.cancel()
			} else {
				x.client.answer(a, r, nil) // something else took its place
			}
		}
		if !r.labelAt.IsZero() && !now.Before(r.labelAt) {
			r.labelAt = time.Time{}
			if r.picker == nil {
				a.message(r.name + " …")
			}
		}
	}
	d := a.doc()
	t := a.current()
	if d == nil || t == nil || t.Untitled || t.doc != d {
		x.watched, x.awaitFile = nil, true
		return
	}
	if x.watched != d {
		if x.watched != nil || x.awaitFile {
			a.extensionEvent("activate", t.Name)
		}
		x.watched, x.version, x.changed = d, d.version, time.Time{}
		x.awaitFile = false
	} else if x.version != d.version {
		x.version, x.changed = d.version, now.Add(extensionChanges)
	} else if !x.changed.IsZero() && !now.Before(x.changed) {
		x.changed = time.Time{}
		a.extensionEvent("change", t.Name)
	}
}

// When to poll again. Workers wake the window, so an idle host costs nothing.
func (a *app) extensionWait() int {
	x := &a.extensions
	if p := a.page(); x.client != nil && x.client.waiting() || p != nil && p.measuring() {
		return 1
	}
	wait := 30000
	if h := x.hint; h != nil {
		when := h.deadline
		if !h.due.IsZero() && x.hintWork == nil {
			when = h.due
		}
		if !when.IsZero() {
			wait = clamp(int(time.Until(when)/time.Millisecond)+1, 1, wait)
		}
	}
	if v := x.view; v != nil && v.ext != nil {
		if !v.refreshAt.IsZero() {
			wait = clamp(int(time.Until(v.refreshAt)/time.Millisecond)+1, 1, wait)
		}
		if !v.due.IsZero() {
			wait = clamp(int(time.Until(a.viewDue(v))/time.Millisecond)+1, 1, wait)
		}
	}
	if x.client == nil {
		return wait
	}
	if x.notice != "" || !x.changed.IsZero() {
		return min(wait, 32)
	}
	for _, r := range x.runs {
		if !r.labelAt.IsZero() {
			return min(wait, 80)
		}
	}
	return wait
}

func (a *app) extensionsFound() {
	a.useFileAssociations()
	a.checkThemes()
	x := &a.extensions
	if k := a.shortcutRecorder(); k != nil && k.recording != 0 {
		a.stopRecording() // the row can be another one now
	}
	if a.shortcuts != nil {
		a.shortcuts = a.newKeymap(a.shortcuts.saved)
	}
	if a.desktopExtensions() {
		a.resolveView(x.installed)
		a.resolvePageTabs()
		if a.session.problems.keep(func(id string) bool { return x.byID(id) != nil }) {
			a.closeEmptyProblems()
		}
	}
	a.paint = true
}
