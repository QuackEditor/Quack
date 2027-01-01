package main

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func (a *app) languageRoot() string {
	if a.workspace != nil {
		if f, _ := a.folderFor(a.activeName()); f != nil && (f.ssh == nil || f.ssh.server != nil) && !f.restricted {
			return f.Path
		}
		return ""
	}
	return a.root
}
func (a *app) languagePrefix() string {
	if a.workspace != nil {
		if f, _ := a.folderFor(a.activeName()); f != nil {
			return f.key + string(filepath.Separator)
		}
	}
	return ""
}
func (a *app) toolGrantKey(r toolRequest) string {
	if a.workspace != nil && r.root != a.root {
		return sessionID(r.root) + " " + r.key()
	}
	return r.key()
}

// The helper, language server, compiler and its file watchers see only the
// owning folder. Keep UI names intact until the final protocol boundary.
func stripLanguagePrefix(q *lspbridge.Request, prefix string) error {
	if prefix == "" {
		return nil
	}
	trim := func(name string) (string, error) {
		rel, ok := strings.CutPrefix(name, prefix)
		if !ok || !filepath.IsLocal(rel) || filepath.Clean(rel) != rel {
			return "", errors.New("Language request crossed workspace folders")
		}
		return rel, nil
	}
	var err error
	if q.Name, err = trim(q.Name); err != nil {
		return err
	}
	drafts := make(map[string]string, len(q.Drafts))
	for name, text := range q.Drafts {
		rel, err := trim(name)
		if err != nil {
			return err
		}
		drafts[rel] = text
	}
	q.Drafts = drafts
	open := make([]string, len(q.Open))
	for i, name := range q.Open {
		if open[i], err = trim(name); err != nil {
			return err
		}
	}
	q.Open = open
	return nil
}
func prefixFiles[T any](prefix string, files map[string]T) map[string]T {
	if len(files) == 0 {
		return files
	}
	out := make(map[string]T, len(files))
	for name, value := range files {
		out[prefix+name] = value
	}
	return out
}
func prefixLanguageReply(r *lspbridge.Reply, prefix string) {
	if prefix == "" {
		return
	}
	if r.Project != nil {
		r.Project.Files = prefixFiles(prefix, r.Project.Files)
		r.Project.Group = prefix + r.Project.Group
	}
	for i := range r.Definitions {
		r.Definitions[i].Name = prefix + r.Definitions[i].Name
	}
	for i := range r.Symbols {
		r.Symbols[i].Location.Name = prefix + r.Symbols[i].Location.Name
	}
	r.Edits = prefixFiles(prefix, r.Edits)
	for i := range r.Actions {
		r.Actions[i].Edits = prefixFiles(prefix, r.Actions[i].Edits)
	}
}
