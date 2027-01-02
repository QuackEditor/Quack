package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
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

type extensionClient struct {
	ctx   context.Context
	stop  context.CancelFunc
	out   chan extbridge.Message
	query *extensionQuery // UI thread only
	work  chan struct{}   // limits the workers
	page  chan struct{}   // full while one waits for the UI
	mu    sync.Mutex
	room  *sync.Cond
	inbox []func(*app)
}

func newExtensionClient() *extensionClient {
	ctx, stop := context.WithCancel(context.Background())
	c := &extensionClient{ctx: ctx, stop: stop, out: make(chan extbridge.Message, 256), work: make(chan struct{}, 8), page: make(chan struct{}, 1)}
	c.room = sync.NewCond(&c.mu)
	context.AfterFunc(ctx, func() { c.mu.Lock(); c.room.Broadcast(); c.mu.Unlock() })
	return c
}

// Hand something to the UI. A host that floods the window waits here, which
// only holds up its own pipe.
func (c *extensionClient) post(f func(*app)) {
	c.mu.Lock()
	for len(c.inbox) >= extensionInbox && c.ctx.Err() == nil {
		c.room.Wait()
	}
	first := len(c.inbox) == 0
	c.inbox = append(c.inbox, f)
	c.mu.Unlock()
	if first {
		postWake()
	}
}

func (c *extensionClient) take() (f func(*app)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.inbox) > 0 {
		f = c.inbox[0]
		c.inbox[0] = nil
		c.inbox = c.inbox[1:]
		c.room.Signal()
	}
	return f
}

func (c *extensionClient) waiting() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.inbox) > 0
}

// Never blocks. A host that has stopped reading gets no more messages.
func (c *extensionClient) send(m extbridge.Message) bool {
	select {
	case c.out <- m:
		return true
	default:
		return false
	}
}

func (c *extensionClient) reply(id uint64, v any, err error) {
	m := extbridge.Message{ID: id, Kind: extbridge.Reply, Error: extbridge.AsError(err)}
	if err == nil && v != nil {
		m.Data = extbridge.Data(v)
	}
	if !c.send(m) {
		c.stop() // it would wait forever for this answer
	}
}

// Reserve a worker before changing UI state. The worker releases its
// slot on every exit, including cancelled requests.
func (c *extensionClient) worker(id uint64, work func()) bool {
	select {
	case c.work <- struct{}{}:
		go func() {
			defer func() { <-c.work }()
			work()
		}()
		return true
	default:
		c.reply(id, nil, extbridge.Errorf(extbridge.Busy, "Too many calls are running"))
		return false
	}
}

func (c *extensionClient) background(id uint64, work func() (any, error)) {
	c.worker(id, func() {
		v, err := work()
		c.reply(id, v, err)
	})
}

var extensionHost = func(ctx context.Context) (*exec.Cmd, error) {
	path, err := helperPath("quack-ext")
	if err != nil {
		return nil, err
	}
	cmd := backgroundCommand(ctx, path, "serve")
	cmd.Env = toolpath.InheritedEnvironment()
	return cmd, nil
}

// The end of what the host printed before it stopped.
type lastOutput struct {
	mu   sync.Mutex
	text []byte
}

func (l *lastOutput) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.text = append(l.text, b...)
	l.text = l.text[max(0, len(l.text)-4096):]
	return len(b), nil
}

func (l *lastOutput) last() string {
	lines := strings.Split(l.tail(), "\n")
	return strings.TrimPrefix(lines[len(lines)-1], "quack-ext: ")
}

func (l *lastOutput) tail() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.TrimSpace(string(l.text))
}

// Runs in a worker for as long as the host lives.
func (c *extensionClient) run(host func(context.Context) (*exec.Cmd, error)) {
	var output lastOutput
	err := func() error {
		cmd, err := host(c.ctx)
		if err != nil {
			return err
		}
		cmd.Stderr = &output
		in, out, err := startHelper(c.ctx, cmd, 0)
		if err != nil {
			return err
		}
		go func() {
			defer in.Close()
			for {
				select {
				case <-c.ctx.Done():
					return
				case m := <-c.out:
					b, err := extbridge.Encode(m)
					if err != nil { // only a reply can be this long
						b, _ = extbridge.Encode(extbridge.Message{ID: m.ID, Kind: extbridge.Reply, Error: extbridge.AsError(err)})
					}
					if _, err := in.Write(b); err != nil {
						return
					}
				}
			}
		}()
		err = c.receive(out)
		c.stop()
		if waitErr := cmd.Wait(); waitErr != nil && (err == nil || err == io.EOF) {
			return waitErr
		}
		return err
	}()
	text := output.tail()
	if text == "" && err != nil && err != io.EOF && !errors.Is(err, os.ErrClosed) {
		text = err.Error()
	}
	c.stop()
	// The inbox no longer has a limit, so this can't block.
	c.post(func(a *app) { a.extensionsStopped(c, text) })
}

func (c *extensionClient) receive(out io.Reader) error {
	r := extbridge.NewReader(out)
	for {
		m, err := r.Next()
		if err != nil {
			return err
		}
		if f := c.handle(m); f != nil {
			c.post(f)
		}
	}
}

// Text for one line of the window.
func extensionText(s string, limit int) string {
	if len(s) > 4*limit {
		s = s[:4*limit]
	}
	s = strings.ToValidUTF8(s, "")
	s = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, s)
	if utf8.RuneCountInString(s) > limit {
		s = string([]rune(s)[:limit]) + "…"
	}
	return strings.TrimSpace(s)
}

// Bound queued pages and diffs together until the window takes each one.
func (c *extensionClient) reservePage() bool {
	select {
	case c.page <- struct{}{}:
		return true
	case <-c.ctx.Done():
		return false
	}
}

// Runs in the reader. Check and shorten everything here, and leave only the
// change of the window to the UI thread.
func (c *extensionClient) handle(m extbridge.Message) func(*app) {
	switch m.Kind {
	case extbridge.Event:
		if m.Method == extbridge.WebDispose && m.Extension != "" {
			return func(a *app) { a.closeExtensionWebViews(m.Extension) }
		}
		return nil
	case extbridge.Reply:
		return c.handleReply(m)
	case extbridge.Cancel:
		return func(a *app) {
			if q := c.query; q != nil && q.call == m.ID {
				q.cancel()
			}
			a.cancelAsk(m.ID)
			a.extensions.programs.stop(func(p *extensionProgram) bool {
				return p.call == m.ID || p.stream != nil && p.stream.call.Load() == m.ID
			})
		}
	case extbridge.Call:
		return c.handleCall(m)
	default:
		return nil
	}
}

func parseExtensionData(data json.RawMessage, v any) error {
	if err := json.Unmarshal(data, v); err != nil {
		return extbridge.Errorf(extbridge.InvalidArgument, err.Error())
	}
	return nil
}

func (c *extensionClient) handleReply(m extbridge.Message) func(*app) {
	if m.Method == extbridge.ProvideHints {
		return c.hintReply(m)
	}
	var items []extbridge.Item
	var buttons []extbridge.ViewButton
	if m.Error == nil && len(m.Data) > 0 {
		var err error
		if m.Data[0] == '{' {
			var response struct {
				Items   []extbridge.Item
				Buttons []extbridge.ViewButton
			}
			err = parseExtensionData(m.Data, &response)
			items, buttons = response.Items, response.Buttons
			if len(buttons) > 12 {
				err = extbridge.Errorf(extbridge.TooLarge, "Too many view buttons")
			}
		} else {
			err = parseExtensionData(m.Data, &items)
		}
		if err != nil {
			m.Error = extbridge.AsError(err)
		} else {
			items, m.Error = extensionItems(items)
		}
	}
	return func(a *app) {
		if l, ok := a.extensions.loads[m.ID]; ok {
			delete(a.extensions.loads, m.ID)
			if m.Error == nil && l.node == &l.view.top {
				l.view.setButtons(buttons)
			}
			a.finishView(l, items, m.Error)
			return
		}
		a.finishExtension(m.ID, m.Error)
	}

}

func (c *extensionClient) refuseCall(id uint64, err error) func(*app) {
	c.reply(id, nil, err)
	return nil
}

func (c *extensionClient) handleCall(m extbridge.Message) func(*app) {
	if strings.HasPrefix(m.Method, "webviews.") {
		return c.webRequest(m)
	}
	switch m.Method {
	case "project.readFile":
		var q struct{ Path string }
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) { c.readWorkspaceFile(a, m, filepath.FromSlash(q.Path)) }
	case "inlineHints.readLines":
		return c.hintRead(m)
	case "ui.playSound":
		var q struct{ Name string }
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		var notes [2]int
		switch q.Name {
		case "completion":
			notes = [2]int{660, 988}
		case "notification":
			notes = [2]int{784, 784}
		case "warning":
			notes = [2]int{587, 440}
		default:
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.InvalidArgument, "Unknown sound"))
		}
		return func(a *app) { a.win.playSound(notes); c.reply(m.ID, nil, nil) }
	case "ui.notify":
		var q extbridge.Notice
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		text, icon := extensionText(q.Text, 200), iconInfo
		if q.Level == "warning" {
			icon = iconWarning
		}
		return func(a *app) {
			a.extensions.notice, a.extensions.icon = text, icon
			c.reply(m.ID, nil, nil)
		}
	case "ui.setStatusCounts":
		var counts extbridge.StatusCounts
		if err := parseExtensionData(m.Data, &counts); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) { c.reply(m.ID, nil, a.setStatusCounts(m.Extension, counts)) }
	case "ui.setStatus":
		var q extbridge.Status
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		q.Text = extensionText(q.Text, 40)
		return func(a *app) {
			a.setExtensionStatus(m.Extension, q)
			c.reply(m.ID, nil, nil)
		}
	case "views.refresh":
		var q extbridge.Run
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) {
			a.refreshSoon(m.Extension, q.View)
			c.reply(m.ID, nil, nil)
		}
	case "ui.showDiff":
		return c.diffRequest(m)
	case "ui.showPage", "ui.actionPage":
		return c.pageRequest(m)
	case "ui.showView":
		return c.viewRequest(m)
	case "ui.pick", "ui.pickMany", "ui.prompt", "project.open":
		return c.choiceRequest(m)
	case "ui.openExternal", "git.status", "git.checkout", "git.reviewPush", extbridge.Confirm, extbridge.Secret:
		return c.handleService(m)
	case "quack.run":
		var q extbridge.RunQuack
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) {
			if r := c.running(a, m, q.Run); r != nil {
				c.reply(m.ID, nil, a.runForExtension(r, q.Command))
			}
		}
	case "quack.prepareRun", "quack.format":
		var q struct {
			Run    uint64
			Reset  bool
			Action string
		}
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) {
			if r := c.running(a, m, q.Run); r != nil {
				if m.Method == "quack.format" {
					c.formatFor(a, r, q.Run, m.ID, q.Action)
				} else {
					c.prepareRun(a, r, m.ID, q.Reset)
				}
			}
		}
	case "quack.readOutput":
		var q struct {
			Run, Stream uint64
			Stop        bool
		}
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) { c.readProgram(a, m, q.Run, q.Stream, q.Stop) }
	case extbridge.TokenTool:
		var account string
		if err := parseExtensionData(m.Data, &account); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) {
			x := a.extensions.byID(m.Extension)
			if x == nil || !a.extensionAllowed(x) || len(x.Permissions.Accounts[account].TokenCommand) == 0 {
				c.reply(m.ID, nil, errToolDenied)
				return
			}
			name := x.Permissions.Accounts[account].TokenCommand[0]
			c.authorize(a, m.ID, a.tool(x, name, "account"), func(r toolRequest, err error) { c.reply(m.ID, r.approved, err) })
		}
	case "quack.exec":
		var q extbridge.Exec
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) { c.execFor(a, m, q) }
	case "ui.setAnnotations":
		var q *annotationBatch
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		if q != nil && len(q.Marks) > maxAnnotations {
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.TooLarge, "At most 10,000 annotations"))
		}
		return func(a *app) { c.setAnnotations(a, m, q) }
	case "ui.output":
		return c.outputRequest(m)
	case "ui.setProblems":
		var q extbridge.SetProblems
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		if len(q.Problems) > extbridge.MaxProblems {
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.TooLarge, "There can be at most 2,000 problems"))
		}
		for i, v := range q.Problems {
			q.Problems[i].Message, q.Problems[i].Code = extensionText(v.Message, 1000), extensionText(v.Code, 40)
		}
		return func(a *app) { c.setProblems(a, m, q) }
	case "documents.select":
		var q extbridge.Select
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		if len(q.Selections) > extbridge.MaxSelections {
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.TooLarge, "There can be at most 1,000 selections"))
		}
		if len(q.Selections) == 0 {
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.InvalidArgument, "Pass at least one selection"))
		}
		return func(a *app) {
			if r := c.running(a, m, q.Run); r != nil {
				c.selectIn(a, r, m.ID, q.Selections)
			}
		}
	case "project.findFiles", "project.searchText", "project.searchDrafts", "project.searchTextOptions", "project.searchDraftsOptions", "git.changes", "git.diff", "git.diffDrafts", "documents.symbols", "project.diagnostics", "documents.listTabs":
		var q extensionScanOptions
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) { c.scanFor(a, m, q) }
	case "ui.copyText", "documents.readSelections", "documents.replaceSelections", "documents.previewEdits":
		var q selectionRequest
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		if err := q.check(); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) { c.selectionFor(a, m, q) }
	case "documents.newDraft", "documents.insertSnippet":
		var q struct {
			Run  uint64
			Text string
		}
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		if len(q.Text) > extbridge.MaxText {
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.TooLarge, "Text is limited to 1 MiB"))
		}
		if strings.IndexByte(q.Text, 0) >= 0 {
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.InvalidArgument, "Text must not contain NUL"))
		}
		return func(a *app) { c.insertFor(a, m, q.Run, q.Text) }
	case "documents.active":
		return func(a *app) { c.activeDocument(a, m.ID) }
	case "documents.read":
		var q extbridge.ReadDocument
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		return func(a *app) {
			d, err := a.extensionDocument(q.Path)
			if err != nil {
				c.reply(m.ID, nil, err)
				return
			}
			root, revision := d.root, a.extensionRevision(d)
			c.background(m.ID, func() (any, error) {
				text, err := documentText(root)
				return extbridge.DocumentText{Text: text, Revision: revision}, err
			})
		}
	case "documents.edit":
		var q extbridge.EditDocument
		if err := parseExtensionData(m.Data, &q); err != nil {
			return c.refuseCall(m.ID, err)
		}
		size := 0
		for _, e := range q.Edits {
			size += len(e.Text)
		}
		if len(q.Edits) > maxExtensionEdits || size > extbridge.MaxText {
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.TooLarge, "An edit is limited to 1,000 changes and 1 MiB of text"))
		}
		return func(a *app) { c.editDocument(a, m.ID, q) }
	}
	return c.refuseCall(m.ID, extbridge.Errorf(extbridge.InvalidArgument, "This version of Quack has no "+m.Method))
}

func (c *extensionClient) diffRequest(m extbridge.Message) func(*app) {
	var q extensionDiff
	if len(m.Data) > extbridge.MaxText {
		return c.refuseCall(m.ID, extbridge.Errorf(extbridge.TooLarge, "Diff exceeds 1 MiB"))
	}
	if err := parseExtensionData(m.Data, &q); err != nil {
		return c.refuseCall(m.ID, err)
	}
	o, err := q.overview()
	if err != nil {
		return c.refuseCall(m.ID, err)
	}
	if !c.reservePage() {
		return nil
	}
	return func(a *app) {
		<-c.page
		if r := c.running(a, m, q.Run); r != nil {
			if r.ext.API < 16 {
				c.reply(m.ID, nil, extbridge.Errorf(extbridge.PermissionDenied, "Diffs require API 16"))
				return
			}
			err := a.showExtensionDiff(r, q.ID, o)
			r.origin = a.extensionOrigin()
			c.reply(m.ID, nil, err)
		}
	}
}

func (c *extensionClient) pageRequest(m extbridge.Message) func(*app) {
	var q extbridge.Page
	if err := parseExtensionData(m.Data, &q); err != nil {
		return c.refuseCall(m.ID, err)
	}
	page, err := newExtensionPage(q)
	if err != nil {
		return c.refuseCall(m.ID, err)
	}
	page.extension = m.Extension
	if !c.reservePage() {
		return nil
	}
	return func(a *app) {
		<-c.page
		if r := c.running(a, m, q.Run); r != nil {
			if err := page.bindActions(r.ext, q.Actions); err != nil {
				c.reply(m.ID, nil, err)
				return
			}
			if q.Tab != nil {
				if err := a.showPageTab(page, r, q.Tab); err != nil {
					c.reply(m.ID, nil, err)
					return
				}
			} else {
				a.showPage(page)
			}
			r.origin = a.extensionOrigin()
			c.reply(m.ID, nil, nil)
		}
	}
}

func (c *extensionClient) viewRequest(m extbridge.Message) func(*app) {
	var q struct {
		Run  uint64
		View string
	}
	if err := parseExtensionData(m.Data, &q); err != nil {
		return c.refuseCall(m.ID, err)
	}
	return func(a *app) {
		if r := c.running(a, m, q.Run); r != nil {
			if _, ok := r.ext.Views[q.View]; !ok {
				c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "There is no view "+q.View))
				return
			}
			a.openExtensionView(r.ext, q.View)
			if v := a.extensions.view; v != nil && v.extension == r.ext.ID && v.id == q.View {
				r.view = v
				if c.query != nil && c.query.run == q.Run {
					c.query.view = v
				}
			}
			r.origin = a.extensionOrigin()
			c.reply(m.ID, nil, nil)
		}
	}
}

func (c *extensionClient) choiceRequest(m extbridge.Message) func(*app) {
	var q struct {
		Run      uint64
		Title    string
		Value    string
		Items    []extbridge.PickItem
		Path     string
		Position *extensionOpenTarget
	}
	if err := parseExtensionData(m.Data, &q); err != nil {
		return c.refuseCall(m.ID, err)
	}
	if len(q.Items) > maxExtensionChoices {
		return c.refuseCall(m.ID, extbridge.Errorf(extbridge.TooLarge, "A list can have at most 1,000 items"))
	}
	for i, v := range q.Items {
		q.Items[i] = extbridge.PickItem{Label: extensionText(v.Label, 300), Note: extensionText(v.Note, 80)}
	}
	if m.Method == "project.open" {
		name := filepath.FromSlash(q.Path)
		if !filepath.IsLocal(name) || strings.ContainsAny(name, "\n\r\x00") {
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.InvalidArgument, "The path must stay inside the project"))
		}
		if p := q.Position; p != nil && p.Symbol != nil && strings.TrimSpace(*p.Symbol) == "" {
			return c.refuseCall(m.ID, extbridge.Errorf(extbridge.InvalidArgument, "Expected a symbol name"))
		}
		q.Path = filepath.Clean(name)
	}
	title, value := extensionText(q.Title, 100), extensionText(q.Value, 1000)
	return func(a *app) {
		r := c.running(a, m, q.Run)
		if r == nil {
			return
		}
		switch m.Method {
		case "project.open":
			if q.Position != nil && q.Position.Symbol != nil && r.ext.API < 13 {
				c.reply(m.ID, nil, extbridge.Errorf(extbridge.PermissionDenied, "Opening a symbol requires API 13"))
				return
			}
			c.openFor(a, r, m.ID, q.Path, q.Position)
		case "ui.pickMany":
			a.pickManyFor(c, r, m.ID, title, q.Items)
		case "ui.pick":
			a.pickFor(c, r, m.ID, title, q.Items)
		default:
			a.promptFor(c, r, m.ID, title, value)
		}
	}
}

// The run that a call belongs to, if it may still change what has the focus.
// Otherwise answer the call.
func (c *extensionClient) running(a *app, m extbridge.Message, id uint64) *extensionRun {
	r := a.extensions.runs[id]
	if r == nil || r.cancelled || r.ext.ID != m.Extension {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The command has finished"))
		return nil
	}
	// Restore a saved view in the background if the user has moved on.
	if r.reopen && m.Method == "webviews.show" {
		return r
	}
	if !c.inPlace(a, r, m.ID) {
		return nil
	}
	return r
}

// Recheck on the UI thread after slow work, before moving focus.
func (c *extensionClient) inPlace(a *app, r *extensionRun, id uint64) bool {
	if r.cancelled {
		c.reply(id, nil, extbridge.Errorf(extbridge.Cancelled, "The command has finished"))
		return false
	}
	if r.origin != a.extensionOrigin() || !a.undisturbed() {
		c.reply(id, nil, extbridge.Errorf(extbridge.UserMoved, "The user went on to something else"))
		return false
	}
	return true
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

func (a *app) extensionRevision(d *document) string {
	if d.serial == 0 {
		a.extensions.serial++
		d.serial = a.extensions.serial
	}
	return fmt.Sprintf("%d.%d", d.serial, d.version)
}

func (a *app) extensionDocument(path string) (*document, error) {
	for _, t := range a.Tabs {
		if t.doc != nil && !t.Untitled && t.diff == nil && filepath.ToSlash(t.Name) == path {
			if t.doc.binary() {
				return nil, extbridge.Errorf(extbridge.InvalidArgument, path+" is a binary file")
			}
			if t.doc.root.len() > extbridge.MaxText {
				return nil, extbridge.Errorf(extbridge.TooLarge, path+" is over 1 MiB")
			}
			return t.doc, nil
		}
	}
	return nil, extbridge.Errorf(extbridge.NotFound, path+" is not open")
}

func documentText(root *tree) (string, error) {
	b := make([]byte, root.len())
	if err := readWindow(root, 0, b); err != nil {
		return "", err
	}
	if !utf8.Valid(b) {
		return "", extbridge.Errorf(extbridge.InvalidArgument, "The document is not UTF-8 text")
	}
	return string(b), nil
}

func (c *extensionClient) activeDocument(a *app, id uint64) {
	t := a.current()
	if t == nil || t.Untitled || t.diff != nil || t.doc == nil || a.doc() != t.doc || t.doc.binary() {
		c.reply(id, nil, nil)
		return
	}
	d := t.doc
	path, revision, root := filepath.ToSlash(t.Name), a.extensionRevision(d), d.root
	carets := slices.Clone(d.carets[max(0, len(d.carets)-extbridge.MaxSelections):])
	slices.Reverse(carets) // the last one is the main one
	if root.len() > extbridge.MaxText {
		c.reply(id, nil, extbridge.Errorf(extbridge.TooLarge, path+" is over 1 MiB"))
		return
	}
	c.background(id, func() (any, error) {
		text, err := documentText(root)
		if err != nil {
			return nil, err
		}
		list := extensionRanges(text, carets)
		return extbridge.Document{Path: path, Revision: revision, Selection: list[0], Selections: list}, nil
	})
}

// Index multiline drafts once when reporting multiple selections. For a
// single caret the prefix alone is sufficient and needs no allocation.
func extensionRanges(text string, carets []cursor) []extbridge.Range {
	var starts []int
	if len(carets) > 1 {
		starts = extensionLineStarts(text)
	}
	position := func(at int) extbridge.Position {
		at = min(at, len(text))
		if starts == nil {
			return extbridge.Position(lspbridge.EndPosition(text[:at]))
		}
		line, _ := slices.BinarySearch(starts, at+1)
		line--
		return extbridge.Position{Line: line, Character: lspbridge.UTF16Len(text[starts[line]:at])}
	}
	list := make([]extbridge.Range, len(carets))
	for i, c := range carets {
		start := position(c.lo())
		end := start
		if !c.empty() {
			end = position(c.hi())
		}
		list[i] = extbridge.Range{Start: start, End: end}
	}
	return list
}

// Turn positions into bytes in one pass per edit. starts holds the lines.
func extensionOffset(text string, starts []int, p extbridge.Position) (int, bool) {
	if p.Line < 0 || p.Line >= len(starts) || p.Character < 0 {
		return 0, false
	}
	end := len(text)
	if p.Line+1 < len(starts) {
		end = starts[p.Line+1] - 1
	}
	line := text[starts[p.Line]:end]
	n := 0
	for i, r := range line {
		if n == p.Character {
			return starts[p.Line] + i, true
		}
		n++
		if r > 0xffff {
			n++
		}
		if n > p.Character {
			return 0, false // inside a surrogate pair
		}
	}
	return end, n == p.Character
}

func extensionLineStarts(text string) []int {
	starts := make([]int, 1, 1+strings.Count(text, "\n"))
	for offset := 0; offset < len(text); {
		i := strings.IndexByte(text[offset:], '\n')
		if i < 0 {
			break
		}
		offset += i + 1
		starts = append(starts, offset)
	}
	return starts
}

// Keep the first input offset so selections can restore their primary
// caret after sorting without scanning the draft again.
func extensionEdits(text string, edits []extbridge.Edit) ([]change, int, error) {
	starts := extensionLineStarts(text)
	ops := make([]change, len(edits))
	for i, e := range edits {
		from, ok := extensionOffset(text, starts, e.Range.Start)
		to, end := extensionOffset(text, starts, e.Range.End)
		if !ok || !end || from > to {
			return nil, 0, extbridge.Errorf(extbridge.InvalidArgument, fmt.Sprintf("Edit %d has a range outside the document", i+1))
		}
		ops[i] = change{from, to, e.Text}
	}
	first := 0
	if len(ops) > 0 {
		first = ops[0].a
	}
	if !disjointChanges(ops) {
		return nil, 0, extbridge.Errorf(extbridge.InvalidArgument, "Edits must not overlap or start at the same place")
	}
	return ops, first, nil
}

func (c *extensionClient) editDocument(a *app, id uint64, q extbridge.EditDocument) {
	stale := extbridge.Errorf(extbridge.StaleDocument, q.Path+" has changed since it was read")
	d, err := a.extensionDocument(q.Path)
	switch {
	case err != nil:
	case a.extensionRevision(d) != q.Revision:
		err = stale
	case a.doc() != d || d.readOnly || a.privateToolFile():
		err = extbridge.Errorf(extbridge.InvalidArgument, q.Path+" is not in the current tab")
	}
	if err != nil {
		c.reply(id, nil, err)
		return
	}
	root := d.root
	c.worker(id, func() {
		text, err := documentText(root)
		var ops []change
		if err == nil {
			ops, _, err = extensionEdits(text, q.Edits)
		}
		if err != nil {
			c.reply(id, nil, err)
			return
		}
		c.post(func(a *app) {
			// The user's typing wins.
			if a.doc() != d || a.extensionRevision(d) != q.Revision || d.src.ready != nil {
				c.reply(id, nil, stale)
				return
			}
			if len(ops) > 0 {
				d.applyLineEdits(ops)
				a.extensionEdited()
			}
			c.reply(id, map[string]string{"revision": a.extensionRevision(d)}, nil)
		})
	})
}

// Like editDone, but stay at the same place, since the user didn't type.
func (a *app) extensionEdited() {
	for _, r := range a.extensions.runs {
		if r.origin.doc == a.doc() {
			r.origin.version, r.origin.caret = a.doc().version, a.doc().main()
		}
	}
	if a.comparison != nil {
		a.endComparison()
	}
	a.closeHunk()
	a.keepPreview()
	if a.checkpoint.IsZero() {
		a.checkpoint = time.Now().Add(450 * time.Millisecond)
	}
	a.scheduleSearch()
	a.paint = true
}

// Find the installed extensions in a worker. Saved WebViews start discovery during window setup.
func scanExtensions() (s extensionScan) {
	var dirs []string
	base, err := configFile("extensions")
	if err != nil {
		s.problems = append(s.problems, err.Error())
		s.incomplete = true
		return s
	}
	list, err := os.ReadDir(base)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.problems = append(s.problems, err.Error())
		s.incomplete = true
	}
	for _, e := range list {
		if !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, filepath.Join(base, e.Name()))
		}
	}
	var config extensionConfig
	if err := readConfig(extensionsFile, &config); err != nil {
		s.incomplete = true
		s.problems = append(s.problems, "Could not read "+extensionsFile+" · "+err.Error())
	}
	own := len(dirs)
	dirs = append(dirs, config.Folders...)
	seen := make(map[string]bool)
	names := make(map[string]bool) // shortcuts.json knows commands by name
	for _, c := range shortcutCommands {
		names[c.name] = true
	}
	for i, dir := range dirs {
		m, err := extbridge.ReadManifest(dir)
		if err != nil {
			if i >= own || extbridge.ValidID(filepath.Base(dir)) || !errors.Is(err, os.ErrNotExist) {
				s.incomplete = true
				s.problems = append(s.problems, filepath.Base(dir)+" · "+err.Error())
			}
			continue
		}
		if seen[m.ID] {
			s.problems = append(s.problems, m.ID+" is installed twice")
			continue
		}
		seen[m.ID] = true
		x := &installedExtension{Manifest: m, dir: dir, linked: i >= own}
		if v, ok := config.Installed[m.ID]; ok && !x.linked && filepath.Base(dir) == m.ID {
			x.source = v
		}
		s.installed = append(s.installed, x)
		s.addAssociations(x)
		s.addThemes(x)
		s.addServers(x)
		add := func(id, title, shortcut string, view bool) {
			name := m.Name + ": " + title
			if names[name] {
				s.problems = append(s.problems, m.ID+" · There already is a command "+name)
				return
			}
			names[name] = true
			s.commands = append(s.commands, extensionCommand{command{name: name}, shortcut, x, id, view})
		}
		for _, id := range slices.Sorted(maps.Keys(m.Commands)) {
			add(id, m.Commands[id].Title, m.Commands[id].Shortcut, false)
		}
		for _, id := range slices.Sorted(maps.Keys(m.Views)) {
			add(id, "Show "+m.Views[id].Title, m.Views[id].Shortcut, true)
		}
	}
	for id := range config.Installed {
		if !seen[id] {
			s.problems = append(s.problems, "Could not load "+id)
			s.incomplete = true
		}
	}
	for i := range s.commands {
		s.commands[i].command.id = extensionCommands + commandID(i)
		if c := s.commands[i]; !c.view && c.ext.Commands[c.id].Sidebar {
			s.sidebarCommands = append(s.sidebarCommands, c)
		}
	}
	return s
}

func (a *app) scanExtensions() {
	x := &a.extensions
	x.scanned = true
	done := make(chan extensionScan, 1)
	x.scanning = done
	before := a.prefs.Pack
	go func() {
		scan := scanExtensions()
		scan.refreshSavedTheme(before)
		done <- scan
		postWake()
	}()
}

func (a *app) extensionPalette() (list []command) {
	if !a.desktopExtensions() {
		return nil
	}
	for _, c := range a.extensions.commands {
		list = append(list, c.command)
	}
	list = append(list, command{name: "Extensions: Manage", id: manageExtensions}, command{name: "Extensions: Install from Git", id: installExtension}, command{name: "Extensions: Load Folder", id: loadExtension})
	if p := a.extensions.pending; p != nil {
		list = append(list, command{name: "Extensions: Finish Installing " + p.Name, id: finishInstall})
	}
	if len(a.extensions.installed) > 0 {
		list = append(list, command{name: "Extensions: Reload", id: reloadExtensions})
	}
	if len(a.extensions.runs) > 0 || a.extensions.stopFetch != nil {
		list = append(list, command{name: "Extensions: Cancel Running Commands", id: cancelExtensions})
	}
	if len(a.Programs) > 0 {
		list = append(list, command{name: "Extensions: Change Project Commands", id: changePrograms})
	}
	return list
}

func (a *app) runExtensionCommand(c command) bool {
	if !a.desktopExtensions() && c.id >= loadExtension {
		a.message("Extensions are not available in SSH projects")
		return true
	}
	switch c.id {
	case manageExtensions:
		a.manageExtensions()
	case loadExtension:
		a.chooseExtensionFolder()
	case installExtension:
		a.askExtensionAddress()
	case finishInstall:
		a.askInstall()
	case changePrograms:
		a.changePrograms()
	case reloadExtensions:
		a.reloadExtensions()
	case cancelExtensions:
		if stop := a.extensions.stopFetch; stop != nil {
			stop(errPackageCancelled)
		}
		a.extensions.programs.stop(nil)
		if c := a.extensions.client; c != nil && c.query != nil {
			c.query.cancel()
		}
		for id, run := range a.extensions.runs {
			run.cancelled = true
			if run.stopFormat != nil {
				run.stopFormat()
			}
			if !a.extensions.client.send(extbridge.Message{ID: id, Kind: extbridge.Cancel}) {
				a.stopExtensions() // it no longer reads
				break
			}
		}
	default:
		if c.id < extensionCommands {
			return false
		}
		for _, v := range a.extensions.commands {
			if v.name == c.name {
				a.startExtension(v)
				return true
			}
		}
		a.message("That extension is no longer installed")
	}
	return true
}

func (a *app) reloadExtensions() {
	var saved world
	a.saveWebViews(&saved)
	a.stopExtensions()
	a.queueWebViews(&saved)
	a.extensions.extensionRecovery = extensionRecovery{}
	a.scanExtensions()
	a.message("Extensions reloaded")
}

func (a *app) askExtensionAddress() {
	a.askText("Address of the Git repository", "", a.installExtension)
}

// Tests replace it, as they have no desktop.
var pickDesktopFolder = func(a *app, ctx context.Context) (string, error) {
	if a.win == nil {
		return "", errors.New("There is no window")
	}
	return a.win.pickFolder(ctx)
}

func (a *app) chooseExtensionFolder() {
	a.chooseDesktopFolder((*app).extensionFolderChosen)
}

// Use the same native chooser as the welcome screen. Dispatch its result
// on the window thread and cancel it when leaving the current project.
func (a *app) chooseDesktopFolder(done func(*app, string, error)) {
	x := &a.extensions
	if x.chosen != nil {
		return // the picker is already open
	}
	ctx, stop := context.WithCancel(context.Background())
	chosen := make(chan func(*app), 1)
	x.chosen, x.stopChoice = chosen, stop
	pick := func() {
		dir, err := pickDesktopFolder(a, ctx)
		chosen <- func(a *app) { done(a, dir, err) }
		postWake()
	}
	// AppKit and the Windows shell run modal dialogs on the window thread.
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		pick()
	} else {
		go pick()
	}
}

func (a *app) extensionFolderChosen(dir string, err error) {
	switch {
	case err == nil && dir != "":
		a.addExtensionFolder(dir)
	case err != nil && a.picker == nil && a.dialog == "":
		// A minimal desktop can have no picker, so let the user type it.
		a.notify(iconWarning, "Could not open the folder picker · Enter the path instead")
		a.askText("Folder of the extension", "", a.addExtensionFolder)
	case err != nil:
		a.notify(iconWarning, extensionText(err.Error(), 200))
	}
}

// Close a picker that is still open when the window goes away.
func (a *app) stopChoosing() {
	if x := &a.extensions; x.chosen != nil {
		x.stopChoice()
		select {
		case <-x.chosen:
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (a *app) addExtensionFolder(dir string) {
	dir = strings.TrimSpace(dir)
	if rest, ok := strings.CutPrefix(dir, "~"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			dir = home + rest
		}
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(a.root, dir)
	}
	a.changeExtensionFolders("Could not load the extension", func(config *extensionConfig) error {
		if _, err := extbridge.ReadManifest(dir); err != nil {
			return err
		}
		if dir := filepath.Clean(dir); !slices.Contains(config.Folders, dir) {
			config.Folders = append(config.Folders, dir)
		}
		return nil
	})
}

func (a *app) changeExtensionFolders(problem string, change func(*extensionConfig) error) {
	a.changeExtensions(problem, "", "", func() error { return saveExtensionConfig(change) })
}

// change runs in a worker, followed by a scan.
func (a *app) changeExtensions(problem, success, removed string, change func() error) {
	a.extensions.done = success
	done := make(chan extensionScan, 1)
	a.extensions.scanning = done
	go func() {
		defer postWake()
		before, _ := loadPreferences()
		err := change()
		s := scanExtensions()
		if err == nil {
			s.removed = removed
			s.refreshSavedTheme(before.Pack)
		} else {
			s.incomplete = true
			s.problems = append([]string{problem + " · " + err.Error()}, s.problems...)
		}
		done <- s
	}()
}

func saveExtensionConfig(change func(*extensionConfig) error) error {
	var config extensionConfig
	if err := readConfig(extensionsFile, &config); err != nil {
		return err
	}
	folders, installed := slices.Clone(config.Folders), maps.Clone(config.Installed)
	if err := change(&config); err != nil || slices.Equal(folders, config.Folders) && maps.Equal(installed, config.Installed) {
		return err
	}
	path, err := configFile(extensionsFile)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicWrite(path, 0o600, func(w io.Writer) error {
		_, err := io.Copy(w, bytes.NewReader(append(b, '\n')))
		return err
	}, nil)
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
