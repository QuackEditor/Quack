package main

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// The reader can receive a publication during didOpen, during a symbol
// request, or long after its response. Keep only the latest set per open
// draft. An empty set is significant: it clears the previous annotations.
type diagnosticInbox struct {
	mu               sync.Mutex
	open             map[string]*draftDiagnostics
	active           *draftDiagnostics
	revision         uint64
	changed, refresh chan struct{}

	// The rest of the project, whose files may never be opened.
	project  chan struct{}
	openOnly atomic.Bool
	files    map[string][]lspbridge.Diagnostic // by URI, not yet reported
	listed   map[string]bool                   // URIs last seen with problems
	reported bool
}

type draftDiagnostics struct {
	raw     []serverDiagnostic
	version int
	items   []lspbridge.Diagnostic
	ready   bool
	wait    chan struct{} // a background check is waiting for the first publication
}

func (d *diagnosticInbox) track(uri string, version int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.open == nil {
		d.open = make(map[string]*draftDiagnostics)
	}
	if d.open[uri] == d.active {
		d.active = nil
	}
	if version == 0 {
		delete(d.open, uri)
	} else {
		d.open[uri] = &draftDiagnostics{version: version}
	}
}

func signal(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func (d *diagnosticInbox) focus(uri string, revision uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.active, d.revision = d.open[uri], revision
	if d.active != nil && d.active.ready {
		signal(d.changed)
	}
}

type serverDiagnostic struct {
	lspbridge.Diagnostic
	Data json.RawMessage
	Code any // LSP Diagnostic.code is a string or integer.
}

func (d *diagnosticInbox) publish(uri string, version *int, raw []serverDiagnostic) {
	d.mu.Lock()
	defer d.mu.Unlock()
	// Push servers can publish every file in the workspace. Skip unsolicited
	// problems before converting or forwarding them to the window.
	if d.openOnly.Load() && d.open[uri] == nil && len(raw) != 0 {
		return
	}
	d.store(uri, version, raw)
}

// An answer about a tab can come after it was edited or closed.
func (d *diagnosticInbox) answer(uri string, version int, raw []serverDiagnostic) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.open[uri] != nil {
		d.store(uri, &version, raw)
	}
}

func (d *diagnosticInbox) store(uri string, version *int, raw []serverDiagnostic) {
	doc := d.open[uri]
	if doc != nil && version != nil && *version != doc.version {
		return
	}
	var items []lspbridge.Diagnostic
	for _, v := range raw {
		item := v.Diagnostic
		if item.Severity == 0 {
			item.Severity = lspbridge.Error
		}
		item.Message = strings.TrimSpace(item.Message)
		if item.Severity != lspbridge.Error && item.Severity != lspbridge.Warning || item.Message == "" {
			continue
		}
		if v.Code != nil {
			item.Code = fmt.Sprint(v.Code)
		}
		items = append(items, item)
	}
	d.list(uri, items)
	if doc == nil {
		return
	}
	doc.raw = raw
	doc.items, doc.ready = items, true
	if doc.wait != nil {
		close(doc.wait)
		doc.wait = nil
	}
	if doc == d.active {
		signal(d.changed)
	}
}

// Servers may confirm every clean file. Only pass on the ones that had problems.
func (d *diagnosticInbox) list(uri string, items []lspbridge.Diagnostic) {
	if len(items) > 0 || d.listed[uri] {
		if d.files == nil {
			d.files = make(map[string][]lspbridge.Diagnostic)
		}
		if d.listed == nil {
			d.listed = make(map[string]bool)
		}
		d.files[uri] = items
		if d.listed[uri] = len(items) > 0; !d.listed[uri] {
			delete(d.listed, uri)
		}
	} else if d.reported {
		return
	}
	signal(d.project)
}

func (d *diagnosticInbox) projectReport(root, group string) *lspbridge.ProjectReport {
	d.mu.Lock()
	defer d.mu.Unlock()
	r := &lspbridge.ProjectReport{Group: group, Reset: !d.reported, Files: make(map[string][]lspbridge.Diagnostic)}
	for uri, items := range d.files {
		if name := localFile(root, uri); name != "" {
			r.Files[name] = items
		}
	}
	d.files, d.reported = nil, true
	return r
}

func (d *diagnosticInbox) report() *lspbridge.DiagnosticReport {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.active == nil || !d.active.ready {
		return nil
	}
	return &lspbridge.DiagnosticReport{Revision: d.revision, Items: d.active.items}
}

func (s *server) pullDiagnostics(ctx context.Context) error {
	if s.provider == nil || s.diagnosticURI == "" {
		return nil
	}
	items, full, err := s.pull(ctx, s.diagnosticURI)
	if err == nil && full {
		s.diagnostics.publish(s.diagnosticURI, nil, items)
	}
	return err
}

type diagnosticProvider struct {
	Identifier           string
	WorkspaceDiagnostics bool
}

func (s *server) checksClosed(group string) bool {
	return !s.diagnostics.openOnly.Load() && (group == "typescript" || s.provider != nil && s.provider.WorkspaceDiagnostics)
}

// The active pull finishes before the reply. Follow it with the other tabs,
// including unsaved ones, before asking about anything outside the editor.
// Only this goroutine owns the snapshot. The next sync cancels its requests.
func (s *server) pullBackground(ctx context.Context, root, group string) {
	s.cancelPull()
	active := s.diagnosticURI
	closed := s.checksClosed(group)
	if active == "" || !closed && (s.provider == nil || len(s.drafts) < 2) {
		return
	}
	drafts := maps.Clone(s.drafts)
	disk := s.disk
	ctx, s.stopPull = context.WithCancel(ctx)
	go func() {
		if s.provider != nil {
			for _, uri := range slices.Sorted(maps.Keys(drafts)) {
				if uri == active {
					continue
				}
				items, full, err := s.pull(ctx, uri)
				if ctx.Err() != nil {
					return
				}
				if err == nil && full {
					s.diagnostics.answer(uri, drafts[uri].version, items)
				}
			}
		}
		if !closed || ctx.Err() != nil {
			return
		}
		if group == "typescript" {
			s.pullTypeScript(ctx, root, disk, drafts)
		} else {
			s.pullWorkspace(ctx)
		}
	}()
}

// Workspace answers can overlap the document pulls. Keep the more recent
// draft's answer, including when a closed file just became an open tab.
func (d *diagnosticInbox) closed(ctx context.Context, uri string, raw []serverDiagnostic) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if ctx.Err() == nil && d.open[uri] == nil {
		d.store(uri, nil, raw)
	}
}

func (s *server) pullWorkspace(ctx context.Context) {
	params := map[string]any{"previousResultIds": []string{}}
	if s.provider.Identifier != "" {
		params["identifier"] = s.provider.Identifier
	}
	result, err := s.lookup(ctx, "workspace/diagnostic", params, false)
	var report struct {
		Items []struct {
			URI, Kind string
			Items     []serverDiagnostic
		}
	}
	if err != nil || json.Unmarshal(result, &report) != nil {
		return
	}
	for _, doc := range report.Items {
		if doc.Kind == "full" {
			s.diagnostics.closed(ctx, canonicalURI(doc.URI), doc.Items)
		}
	}
}

func (s *server) cancelPull() {
	if s.stopPull != nil {
		s.stopPull()
		s.stopPull = nil
	}
}

func (s *server) pull(ctx context.Context, uri string) (items []serverDiagnostic, full bool, err error) {
	params := map[string]any{"textDocument": map[string]string{"uri": uri}}
	if s.provider.Identifier != "" {
		params["identifier"] = s.provider.Identifier
	}
	result, err := s.lookup(ctx, "textDocument/diagnostic", params, false)
	if err != nil {
		return nil, false, err
	}
	var report struct {
		Kind  string
		Items []serverDiagnostic
	}
	if err := json.Unmarshal(result, &report); err != nil {
		return nil, false, err
	}
	return report.Items, report.Kind == "full", nil
}
