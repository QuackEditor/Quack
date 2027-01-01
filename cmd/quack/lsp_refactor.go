package main

import (
	"context"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

var refactorCommands = [...]command{
	{name: "LSP: Extract...", id: lspExtract},
	{name: "LSP: Inline...", id: lspInline},
	{name: "LSP: Rewrite...", id: lspRewrite},
	{name: "LSP: Organize Imports", id: lspOrganizeImports},
	{name: "LSP: Fix All", id: lspFixAll},
}

var actionKinds = map[commandID]string{
	lspRefactor:        "refactor",
	lspExtract:         "refactor.extract",
	lspInline:          "refactor.inline",
	lspRewrite:         "refactor.rewrite",
	lspOrganizeImports: "source.organizeImports",
	lspFixAll:          "source.fixAll",
}

func actionGroup(kind string) string {
	switch {
	case matchesKind(kind, "refactor.extract"):
		return "Extract"
	case matchesKind(kind, "refactor.inline"):
		return "Inline"
	case matchesKind(kind, "refactor.rewrite"):
		return "Rewrite"
	case matchesKind(kind, "refactor.move"):
		return "Move"
	case matchesKind(kind, "refactor"):
		return "Refactor"
	case matchesKind(kind, "source.organizeImports"):
		return "Organize imports"
	case matchesKind(kind, "source.fixAll"):
		return "Fix all"
	case matchesKind(kind, "source"):
		return "Source"
	case matchesKind(kind, "quickfix"):
		return "Quick fix"
	}
	return "Code action"
}

func matchesKind(kind, only string) bool {
	return only == "" || kind == only || strings.HasPrefix(kind, only+".")
}

func (a *app) showCodeActions(s lspSnapshot, actions []lspbridge.Action) {
	only := s.query.Only
	title := "Quick fix and code actions"
	if only != "" {
		title = actionGroup(only)
	}
	var items []menuAction
	for _, action := range actions {
		if !matchesKind(action.Kind, only) {
			continue
		}
		item := choice(iconWrench, action.Title, func() { a.previewAction(s, action) })
		if group := actionGroup(action.Kind); group != title && group != "Code action" {
			item = item.noted(group)
		}
		items = append(items, item)
	}
	if len(items) == 0 {
		if only != "" {
			a.message(title + " · No applicable edits for this selection")
		} else {
			a.message("No applicable code edits here")
		}
		return
	}
	a.syncMenu(choice(iconWrench, title, nil), items...)
}

// Resolve only the chosen action against the snapshot used for the picker.
// Even deferred edits must pass the same draft and disk checks as a rename.
func (a *app) previewAction(s lspSnapshot, action lspbridge.Action) {
	if !a.lspAvailable() || a.languageRoot() != s.dir || a.activeName() != s.query.Name || !sameRenameText(a.doc().root, s.roots[s.query.Name]) {
		a.message("Code action expired · request it again")
		return
	}
	review := func(edits map[string][]lspbridge.TextEdit) {
		a.reviewWorkspaceEdits(s, edits, action.Title, actionGroup(action.Kind), "Applied")
	}
	if action.ResolveID == 0 {
		review(action.Edits)
		return
	}
	s.query.ResolveID = action.ResolveID
	c := a.languageClient()
	a.asyncScan(func(ctx context.Context) func() {
		r, err := s.run(ctx, c)
		return func() {
			if a.lsp != c {
				return
			}
			if err != nil {
				a.message("LSP · " + err.Error())
				return
			}
			if r.Error != "" {
				a.message("LSP · " + r.Error)
				return
			}
			review(r.Edits)
		}
	})
}
