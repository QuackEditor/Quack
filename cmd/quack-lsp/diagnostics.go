package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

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
	files    map[string][]lspbridge.Diagnostic // by URI, not yet reported
	listed   map[string]bool                   // URIs last seen with problems
	reported bool
}

type draftDiagnostics struct {
	version int
	items   []lspbridge.Diagnostic
	ready   bool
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
	Code any // LSP Diagnostic.code is a string or integer.
}

func (d *diagnosticInbox) publish(uri string, version *int, raw []serverDiagnostic) {
	d.mu.Lock()
	defer d.mu.Unlock()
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
	doc.items, doc.ready = items, true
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

// Ask about the other tabs in the background, so a long list never delays the
// active file or the next request, which cancels this.
func (s *server) pullOpen(ctx context.Context) {
	s.cancelPull()
	if s.provider == nil || len(s.clean) == 0 {
		return
	}
	versions := make(map[string]int, len(s.clean))
	for uri := range s.clean {
		versions[uri] = s.drafts[uri].version
	}
	ctx, s.stopPull = context.WithCancel(ctx)
	go func() {
		for uri, version := range versions {
			items, full, err := s.pull(ctx, uri)
			if ctx.Err() != nil {
				return
			}
			if err == nil && full {
				s.diagnostics.answer(uri, version, items)
			}
		}
	}()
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
