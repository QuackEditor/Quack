// quack-lsp serves one Quack project over stdin/stdout. Only the most
// recently used language server stays warm, for at most five idle minutes.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

func (p *project) languageFor(name string, lookup toolpath.Lookup) (language, command string, args []string) {
	language, group := lspbridge.Language(name)
	switch group {
	case "go":
		return language, "gopls", nil
	case "rust":
		return language, "rust-analyzer", nil
	case "python":
		return language, "pyright-langserver", []string{"--stdio"}
	case "cpp":
		return language, "clangd", nil
	case "":
		return "", "", nil
	}
	if lspbridge.TypeScriptCommand(p.root, lookup) == "tsc" {
		return language, "tsc", []string{"--lsp", "--stdio"}
	}
	return language, "typescript-language-server", []string{"--stdio"}
}

type project struct {
	root    string
	active  *server
	events  *json.Encoder
	status  lspbridge.ServerStatus
	reports bool // the editor accepts ProjectReports
}

func (p *project) report(state, reason string) {
	p.status.State, p.status.Reason = state, reason
	if state == lspbridge.Idle || state == lspbridge.Failed {
		p.status.PID = 0
	}
	if p.events != nil {
		p.events.Encode(lspbridge.Reply{Server: &p.status})
	}
}

func (p *project) close() {
	if p.active != nil {
		p.active.close()
		p.active = nil
	}
}

func (p *project) failed(err error) error {
	reason := err.Error()
	if s := p.active; s != nil {
		p.close()
		if exit := s.cmd.ProcessState; exit != nil && exit.ExitCode() > 0 {
			reason += " · " + exit.String()
		}
		if p.status.State == lspbridge.Starting {
			// Wait has finished draining the child's stderr.
			if detail := strings.TrimSpace(string(s.stderr)); detail != "" {
				reason += " · " + detail
			}
		}
	}
	if len(reason) > 2048 {
		reason = reason[:2048] + "…"
	}
	p.report(lspbridge.Failed, reason)
	return err
}

func (p *project) query(ctx context.Context, q lspbridge.Request) (r lspbridge.Reply, err error) {
	if !filepath.IsLocal(q.Name) || len(q.Text) > lspbridge.MaxDocument || q.Offset < 0 || q.Offset > len(q.Text) || !utf8.ValidString(q.Text[:q.Offset]) {
		return r, errors.New("invalid draft or cursor")
	}
	switch q.Action {
	case lspbridge.Completion, lspbridge.Signature, lspbridge.WorkspaceSymbol, lspbridge.Diagnostics, lspbridge.Hover, lspbridge.Definition, lspbridge.TypeDefinition, lspbridge.Implementation, lspbridge.References:
	case lspbridge.CodeAction:
		if q.End < q.Offset || q.End > len(q.Text) || !utf8.ValidString(q.Text[:q.End]) {
			return r, errors.New("invalid selection")
		}
	case lspbridge.Rename:
		if strings.TrimSpace(q.NewName) == "" {
			return r, errors.New("empty symbol name")
		}
	default:
		return r, errors.New("unsupported action")
	}
	language, command, args := p.languageFor(q.Name, q.Lookup)
	_, group := q.Server.Language(q.Name)
	if command == "" && group != "" {
		language, _ = q.Server.Language(q.Name)
		command, args = q.Server.Command[0], q.Server.Command[1:]
	} else {
		q.Server = nil // Quack's own servers go first
	}
	if command == "" {
		return r, errors.New("no language server configured for this file type")
	}
	loc, err := q.Lookup.Resolve(p.root, command)
	if err == nil && loc != q.Approved {
		err = errors.New("Executable changed. Choose Retry to review the new path")
	}
	if err != nil {
		p.close()
		p.status = lspbridge.ServerStatus{Group: group, Name: command}
		p.report(lspbridge.Starting, "")
		return r, p.failed(err)
	}
	starting := p.active == nil || p.active.location != loc || p.active.node != q.Node || !reflect.DeepEqual(p.active.tools, q.Lookup) || p.active.command != command || !reflect.DeepEqual(p.active.config, q.Server)
	if starting {
		name := command
		if q.Server != nil {
			name = q.Server.Title
		}
		p.status = lspbridge.ServerStatus{Group: group, Name: name}
		p.close()
		folder := map[string]string{"uri": fileURI(p.root), "name": filepath.Base(p.root)}
		cmd := exec.Command(loc.Path, args...)
		cmd.Env = q.Lookup.Environment(p.root)
		p.active, err = startCommand(cmd, folder)
		if err == nil {
			p.active.command = command
			p.active.config = q.Server
			p.active.tools, p.active.location, p.active.node = q.Lookup, loc, q.Node
			cmd := p.active.cmd
			p.status.Path, p.status.Args, p.status.PID = cmd.Path, cmd.Args[1:], cmd.Process.Pid
		}
		p.report(lspbridge.Starting, "")
		if err != nil {
			return r, p.failed(err)
		}
	}
	// A stalled server may block a write, even before we start waiting
	// for its response. A cancelled query discards this session.
	cmd := p.active.cmd
	stop := context.AfterFunc(ctx, func() { terminate(cmd) })
	defer stop()
	if starting || q.Action == lspbridge.Diagnostics {
		p.active.diagnostics.openOnly.Store(!q.WholeProject)
	}
	if p.reports && (starting || q.Action == lspbridge.Diagnostics) {
		if err = p.active.syncDisk(p.root, group); err != nil {
			return r, p.failed(err)
		}
	}
	if starting {
		if err = p.active.initialize(ctx); err != nil {
			if command == "tsc" {
				err = fmt.Errorf("install typescript-language-server or TypeScript 7+ · %w", err)
			}
			return r, p.failed(err)
		}
		p.report(lspbridge.Running, "")
	}
	uri := fileURI(filepath.Join(p.root, q.Name))
	if err = p.active.syncWorkspace(p.root, q); err != nil {
		return r, p.failed(err)
	}
	if q.Action == lspbridge.Diagnostics {
		p.active.diagnosticURI = uri
		p.active.diagnostics.focus(uri, q.Revision)
		t := &p.active.tokens
		if !q.Highlight || t.uri != uri {
			t.clear()
		}
		if q.Highlight {
			t.uri, t.revision, t.version = uri, q.Revision, p.active.drafts[uri].version
			r.TokenMode = t.provider.mode
		}
		return r, p.active.pullDiagnostics(ctx)
	}
	params := map[string]any{
		"textDocument": map[string]string{"uri": uri},
		"position":     lspbridge.EndPosition(q.Text[:q.Offset]),
	}
	method := "textDocument/" + q.Action
	switch q.Action {
	case lspbridge.WorkspaceSymbol:
		// gopls matches an empty query against nothing. A dot matches
		// the separator in every package-qualified symbol.
		if q.Query == "" && p.active.command == "gopls" {
			q.Query = "."
		}
		method, params = q.Action, map[string]any{"query": q.Query}
	case lspbridge.CodeAction:
		start, end := lspbridge.EndPosition(q.Text[:q.Offset]), lspbridge.EndPosition(q.Text[:q.End])
		delete(params, "position")
		params["range"] = map[string]position{"start": start, "end": end}
		if q.ResolveID != 0 {
			r.Edits, err = p.active.resolveCodeAction(ctx, p.root, q.ResolveID)
			return r, err
		}
		actionContext := map[string]any{"diagnostics": p.active.diagnostics.forActions(uri, start, end), "triggerKind": 1}
		if q.Only != "" {
			actionContext["only"] = []string{q.Only}
		}
		params["context"] = actionContext
	case lspbridge.References:
		params["context"] = map[string]bool{"includeDeclaration": true}
	case lspbridge.Rename:
		params["newName"] = q.NewName
	}
	result, err := p.active.lookup(ctx, method, params, starting && language == "rust" && q.Action != lspbridge.Rename)
	if err != nil {
		var rpcErr *responseError
		if errors.As(err, &rpcErr) {
			return r, err
		}
		return r, p.failed(err)
	}
	switch q.Action {
	case lspbridge.Completion:
		r.Completions, err = completionItems(result, q.Query)
	case lspbridge.Signature:
		r.Signature, err = signatureHelp(result)
	case lspbridge.WorkspaceSymbol:
		r.Symbols, err = workspaceSymbols(p.root, result)
	case lspbridge.CodeAction:
		r.Actions, err = p.active.codeActions(p.root, result)
	case lspbridge.Hover:
		r.HoverBlocks, err = hover(result, language)
	case lspbridge.Rename:
		r.Edits, err = p.active.renameEdits(ctx, p.root, params, result)
	default:
		r.Definitions, err = definitions(p.root, result)
	}
	return r, err
}

func (p *project) serve(in io.Reader, out io.Writer, idle time.Duration) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	defer p.close()
	requests := make(chan lspbridge.Request)
	// Keep watching stdin during a slow initialize or query. Closing the
	// editor or disabling LSP closes the pipe and cancels that work.
	go func() {
		defer cancel()
		dec := json.NewDecoder(in)
		for {
			var q lspbridge.Request
			if dec.Decode(&q) != nil {
				return
			}
			select {
			case requests <- q:
			case <-ctx.Done():
				return
			}
		}
	}()
	var folds <-chan lspbridge.FoldReport
	var cancelFolds context.CancelFunc
	enc := json.NewEncoder(out)
	timer := time.NewTimer(idle)
	defer func() { timer.Stop() }()
	for {
		var changed, refresh, listed, colorRefresh, disconnected <-chan struct{}
		var colors <-chan tokenResult
		if p.active != nil {
			disconnected = p.active.disconnected
			changed, refresh = p.active.diagnostics.changed, p.active.diagnostics.refresh
			if p.reports {
				listed = p.active.diagnostics.project
			}
			colors, colorRefresh = p.active.tokens.result, p.active.tokens.refresh
		}
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			if p.active != nil {
				p.report(lspbridge.Idle, "")
			}
			return
		case <-disconnected:
			p.failed(errors.New("Language server disconnected unexpectedly"))
		case report := <-folds:
			folds = nil
			if enc.Encode(lspbridge.Reply{Folds: &report}) != nil {
				return
			}
		case result := <-colors:
			t := &p.active.tokens
			t.stop()
			t.base = result.base
			if enc.Encode(lspbridge.Reply{Colors: &result.report}) != nil {
				return
			}
		case <-colorRefresh:
			t := &p.active.tokens
			if t.id != 0 && t.result == nil && enc.Encode(lspbridge.Reply{Colors: &lspbridge.TokenReport{ID: t.id, Refresh: true}}) != nil {
				return
			}
		case <-changed:
			if report := p.active.diagnostics.report(); report != nil && enc.Encode(lspbridge.Reply{Report: report}) != nil {
				return
			}
		case <-listed:
			if enc.Encode(lspbridge.Reply{Project: p.active.diagnostics.projectReport(p.root, p.status.Group)}) != nil {
				return
			}
		case <-refresh:
			// A server-initiated refresh must not extend the idle lifetime.
			p.active.cancelPull()
			timeout, stop := context.WithTimeout(ctx, 30*time.Second)
			cmd := p.active.cmd
			kill := context.AfterFunc(timeout, func() { terminate(cmd) })
			p.active.pullDiagnostics(timeout)
			kill()
			stop()
			p.active.pullBackground(ctx, p.root, p.status.Group)
		case q := <-requests:
			timer.Stop()
			if q.Action == lspbridge.Semantic {
				// Acknowledge scheduling without holding the editor's request
				// lock while the server computes colors. Never start a server.
				ok := p.active != nil && p.active.startTokens(ctx, q)
				if enc.Encode(lspbridge.Reply{}) != nil {
					return
				}
				if !ok && q.View != nil && enc.Encode(lspbridge.Reply{Colors: &lspbridge.TokenReport{ID: q.View.ID}}) != nil {
					return
				}
				timer = time.NewTimer(idle)
				continue
			}
			if p.active != nil && p.active.tokens.result != nil {
				t := &p.active.tokens
				t.stop()
				if q.Action != lspbridge.Diagnostics && enc.Encode(lspbridge.Reply{Colors: &lspbridge.TokenReport{ID: t.id, Retry: true}}) != nil {
					return
				}
			}
			// Older editors expect exactly one reply per request.
			if q.WatchServer {
				p.events = enc
			}
			p.reports = p.reports || q.Project
			if p.active != nil && q.Action == lspbridge.Diagnostics {
				p.active.cancelPull()
				if cancelFolds != nil {
					cancelFolds()
					folds = nil
				}
			}
			r, err := p.query(ctx, q)
			if err != nil {
				r.Error = err.Error()
			}
			if enc.Encode(r) != nil {
				return
			}
			if err == nil && q.Action == lspbridge.Diagnostics {
				if q.Folding && p.active.folding {
					folds, cancelFolds = p.active.requestFolds(ctx, q.Revision)
				}
				p.active.pullBackground(ctx, p.root, p.status.Group)
			}
			timer = time.NewTimer(idle)
		}
	}
}

func main() {
	if len(os.Args) == 2 && os.Args[1] == "-quack-server" {
		if err := remoteSession(os.Stdin, os.Stdout); err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				os.Exit(exit.ExitCode())
			}
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	p := project{root: root}
	p.serve(os.Stdin, os.Stdout, 5*time.Minute)
}
