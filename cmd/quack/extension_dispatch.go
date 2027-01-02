package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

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
