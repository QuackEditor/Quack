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
	params := map[string]any{"textDocument": map[string]string{"uri": s.diagnosticURI}}
	if s.provider.Identifier != "" {
		params["identifier"] = s.provider.Identifier
	}
	result, err := s.lookup(ctx, "textDocument/diagnostic", params, false)
	if err != nil {
		return err
	}
	var report struct {
		Kind  string
		Items []serverDiagnostic
	}
	if err := json.Unmarshal(result, &report); err != nil {
		return err
	}
	if report.Kind == "full" {
		s.diagnostics.publish(s.diagnosticURI, nil, report.Items)
	}
	return nil
}
