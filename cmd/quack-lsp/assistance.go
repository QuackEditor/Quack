package main

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode/utf16"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func completionItems(raw json.RawMessage, prefix string) ([]lspbridge.CompletionItem, error) {
	type item struct {
		lspbridge.CompletionItem
		SortText, FilterText string
		InsertTextFormat     int
		Preselect            bool
	}
	var list struct{ Items []item }
	if len(raw) > 0 && raw[0] == '[' {
		if err := json.Unmarshal(raw, &list.Items); err != nil {
			return nil, err
		}
	} else if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	// Some servers return every member on every keystroke. Narrow these
	// lists before applying the bridge limit, preserving server-ranked fuzzy
	// matches when there are no prefix matches.
	matches := list.Items[:0]
	prefix = strings.ToLower(prefix)
	for _, v := range list.Items {
		if v.Label == "" || v.InsertTextFormat == 2 {
			continue
		}
		key := v.FilterText
		if key == "" {
			key = v.Label
		}
		if prefix == "" || strings.HasPrefix(strings.ToLower(key), prefix) {
			matches = append(matches, v)
		}
	}
	if len(matches) > 0 {
		list.Items = matches
	}
	for i, v := range list.Items {
		if v.SortText == "" {
			list.Items[i].SortText = v.Label
		}
	}
	sort.SliceStable(list.Items, func(i, j int) bool {
		a, b := list.Items[i], list.Items[j]
		if a.Preselect != b.Preselect {
			return a.Preselect
		}
		return a.SortText < b.SortText
	})
	var out []lspbridge.CompletionItem
	for _, v := range list.Items {
		if v.Label == "" || v.InsertTextFormat == 2 {
			continue
		}
		if v.InsertText == "" {
			v.InsertText = v.Label
		}
		out = append(out, v.CompletionItem)
		if len(out) == 200 {
			break
		}
	}
	return out, nil
}

func signatureHelp(raw json.RawMessage) (*lspbridge.SignatureHelp, error) {
	var help struct {
		ActiveSignature, ActiveParameter int
		Signatures                       []struct {
			Label           string
			ActiveParameter *int
			Parameters      []struct{ Label json.RawMessage }
		}
	}
	if err := json.Unmarshal(raw, &help); err != nil {
		return nil, err
	}
	if len(help.Signatures) == 0 {
		return nil, nil
	}
	i := help.ActiveSignature
	if i < 0 || i >= len(help.Signatures) {
		i = 0
	}
	sig := help.Signatures[i]
	h := &lspbridge.SignatureHelp{Label: sig.Label, Index: i, Count: len(help.Signatures)}
	p := help.ActiveParameter
	if sig.ActiveParameter != nil {
		p = *sig.ActiveParameter
	}
	if p < 0 || p >= len(sig.Parameters) {
		return h, nil
	}
	// String labels follow declaration order. Offset labels identify the
	// exact occurrence even when several parameters have the same type.
	label := sig.Parameters[p].Label
	if json.Unmarshal(label, &h.Parameter) == nil {
		at := strings.IndexByte(sig.Label, '(') + 1
		for _, param := range sig.Parameters[:p] {
			var name string
			if json.Unmarshal(param.Label, &name) == nil {
				if n := strings.Index(sig.Label[at:], name); n >= 0 {
					at += n + len(name)
				}
			}
		}
		if n := strings.Index(sig.Label[at:], h.Parameter); n >= 0 {
			h.ParameterStart = at + n
		}
	} else {
		var span []int
		if json.Unmarshal(label, &span) == nil && len(span) == 2 {
			units := utf16.Encode([]rune(sig.Label))
			if span[0] >= 0 && span[0] < span[1] && span[1] <= len(units) {
				h.ParameterStart = len(string(utf16.Decode(units[:span[0]])))
				h.Parameter = string(utf16.Decode(units[span[0]:span[1]]))
			}
		}
	}
	return h, nil
}

func workspaceSymbols(root string, raw json.RawMessage) ([]lspbridge.Symbol, error) {
	var symbols []struct {
		Name, ContainerName string
		Location            struct {
			URI   string
			Range *struct{ Start position }
		}
	}
	if err := json.Unmarshal(raw, &symbols); err != nil {
		return nil, err
	}
	var out []lspbridge.Symbol
	for _, v := range symbols {
		name := localFile(root, v.Location.URI)
		if name == "" || v.Location.Range == nil || v.Name == "" {
			continue
		}
		p := v.Location.Range.Start
		if p.Line < 0 || p.Character < 0 {
			continue
		}
		label := v.Name
		if v.ContainerName != "" {
			label += "  ·  " + v.ContainerName
		}
		out = append(out, lspbridge.Symbol{Label: label, Location: lspbridge.Location{Name: name, Line: p.Line, Character: p.Character}})
	}
	return out, nil
}

// Preserve numeric codes and opaque server data when requesting fixes.
func (d *diagnosticInbox) forActions(uri string, start, end position) []map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []map[string]any{}
	before := func(a, b position) bool { return a.Line < b.Line || a.Line == b.Line && a.Character < b.Character }
	if doc := d.open[uri]; doc != nil {
		for _, v := range doc.raw {
			r := v.Range
			if before(r.End, start) || before(end, r.Start) {
				continue
			}
			entry := map[string]any{"range": map[string]position{"start": r.Start, "end": r.End}, "message": v.Message}
			if v.Severity != 0 {
				entry["severity"] = v.Severity
			}
			if v.Source != "" {
				entry["source"] = v.Source
			}
			if v.Code != nil {
				entry["code"] = v.Code
			}
			if len(v.Data) > 0 {
				entry["data"] = v.Data
			}
			out = append(out, entry)
		}
	}
	return out
}

type serverAction struct {
	Title, Kind                   string
	IsPreferred                   bool
	Edit, Command, Disabled, Data json.RawMessage
}

func (v serverAction) usable() bool {
	// Never apply half of an action that also requires a server command.
	return strings.TrimSpace(v.Title) != "" && !present(v.Disabled) && !present(v.Command)
}

func present(v json.RawMessage) bool { return len(v) > 0 && string(v) != "null" }

func (s *server) codeActions(root string, raw json.RawMessage) ([]lspbridge.Action, error) {
	var list []json.RawMessage
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil, err
	}
	// Opaque action data belongs to this server and this batch only. Never
	// replay a previous menu's selection against a replacement server.
	s.deferredActions = nil
	s.actionVersion = s.version
	var preferred, other []lspbridge.Action
	for _, item := range list {
		var v serverAction
		if json.Unmarshal(item, &v) != nil || !v.usable() {
			continue
		}
		action := lspbridge.Action{Title: v.Title, Kind: v.Kind}
		if present(v.Edit) {
			edits, err := s.workspaceEdits(root, v.Edit)
			if err != nil || len(edits) == 0 {
				continue
			}
			action.Edits = edits
		} else if s.resolveActions && present(v.Data) {
			if s.deferredActions == nil {
				s.deferredActions = make(map[int]json.RawMessage)
			}
			s.actionID++
			action.ResolveID = s.actionID
			s.deferredActions[s.actionID] = item
		} else {
			continue
		}
		if v.IsPreferred {
			preferred = append(preferred, action)
		} else {
			other = append(other, action)
		}
	}
	return append(preferred, other...), nil
}

func (s *server) resolveCodeAction(ctx context.Context, root string, id int) (map[string][]lspbridge.TextEdit, error) {
	item := s.deferredActions[id]
	s.deferredActions = nil
	if item == nil || s.actionVersion != s.version {
		return nil, errors.New("code action expired · request it again")
	}
	result, err := s.lookup(ctx, "codeAction/resolve", item, false)
	if err != nil {
		return nil, err
	}
	var v serverAction
	if json.Unmarshal(result, &v) != nil || !v.usable() || !present(v.Edit) {
		return nil, errors.New("server did not return a standalone text edit")
	}
	return s.workspaceEdits(root, v.Edit)
}
