package main

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

type renameFile struct {
	name  string
	disk  os.FileInfo
	edits []lspbridge.TextEdit
}

func (a *app) reviewRename(s lspSnapshot, edits map[string][]lspbridge.TextEdit) {
	a.reviewWorkspaceEdits(s, edits, "Rename to "+s.query.NewName, "Rename", "Renamed")
}

func (a *app) reviewWorkspaceEdits(s lspSnapshot, edits map[string][]lspbridge.TextEdit, title, operation, done string) {
	if len(edits) == 0 {
		a.message("No edits returned")
		return
	}
	var files []renameFile
	total := 0
	for name, list := range edits {
		if !a.projectFile(name) {
			a.message(operation + " stopped · file outside project or missing")
			return
		}
		info, err := a.stat(name)
		if err != nil || info.Size() > lspbridge.MaxDocument {
			a.message(operation + " unavailable in " + name)
			return
		}
		// The server read this file itself, perhaps before another program
		// changed it. Ignore times in the future, which say nothing.
		changed := info.ModTime()
		if a.remoteFor(name) == nil {
			changed = changeTime(a.absolutePath(name), info)
		}
		if _, draft := s.roots[name]; !draft && !changed.Before(s.asked) && !changed.After(time.Now()) {
			a.message(operation + " stopped · " + name + " changed meanwhile")
			return
		}
		total += len(list)
		files = append(files, renameFile{name, info, list})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	items := []string{"Apply to drafts · " + plural(total, "edit") + " in " + plural(len(files), "file"), "Cancel"}
	for _, f := range files {
		items = append(items, fmt.Sprintf("%s · %d", f.name, len(f.edits)))
	}
	var review func()
	review = func() {
		a.choices(title+" · Review changes", items, func(i int) {
			switch i {
			case 0:
				if err := a.applyRename(s, files); err != nil {
					a.notify(iconWarning, operation+" stopped · "+err.Error())
				} else {
					a.message(done + " in " + plural(len(files), "file") + " · Drafts only")
				}
			case 1:
				return
			default:
				f := files[i-2]
				rows := []string{"Back to " + strings.ToLower(operation)}
				for _, edit := range f.edits {
					rows = append(rows, workspaceEditLabel(edit))
				}
				a.choices(f.name, rows, func(int) { review() })
			}
		})
	}
	review()
}

func workspaceEditLabel(edit lspbridge.TextEdit) string {
	start, end := edit.Range.Start, edit.Range.End
	at := fmt.Sprintf("%d:%d", start.Line+1, start.Character+1)
	text := strings.ReplaceAll(edit.NewText, "\n", " ↵ ")
	if start == end {
		return at + "   Insert   " + text
	}
	span := fmt.Sprintf("%s–%d:%d", at, end.Line+1, end.Character+1)
	if text == "" {
		return span + "   Delete"
	}
	return span + "   →   " + text
}

func lspChanges(d *document, edits []lspbridge.TextEdit) ([]change, error) {
	if d.binary() || len(d.conflict) > 0 || d.root.len() > lspbridge.MaxDocument {
		return nil, errors.New("not an editable UTF-8 draft")
	}
	if d.src != nil && d.src.ready != nil {
		if err := d.installIndex(<-d.src.indexResults()); err != nil {
			return nil, err
		}
	}
	ops := make([]change, 0, len(edits))
	for _, e := range edits {
		start, ok := lspOffset(d.root, e.Range.Start)
		end, valid := lspOffset(d.root, e.Range.End)
		if !ok || !valid || start > end || strings.ContainsRune(e.NewText, 0) {
			return nil, errors.New("invalid edit range")
		}
		ops = append(ops, change{start, end, e.NewText})
	}
	if !disjointChanges(ops) {
		return nil, errors.New("overlapping edits")
	}
	return ops, nil
}

// Installing a completed line index rebuilds nodes without changing their
// source ranges. A rename can still use the positions from that snapshot.
func sameRenameText(a, b *tree) bool {
	if a == b {
		return true
	}
	return a != nil && b != nil && a.size == b.size &&
		a.p.src == b.p.src && a.p.lo == b.p.lo && a.p.hi == b.p.hi &&
		sameRenameText(a.left, b.left) && sameRenameText(a.right, b.right)
}

// Stage every file before changing any document. Never write to disk or
// turn each replacement into a new cursor. Each tab gets one undo step.
func (a *app) applyRename(s lspSnapshot, files []renameFile) error {
	if !a.lspAvailable() || a.languageRoot() != s.dir || a.activeName() != s.query.Name || a.moving != nil {
		return errors.New("project changed")
	}
	tabs := make(map[string]*tab)
	for _, t := range a.Tabs {
		tabs[t.Name] = t
	}
	for name, root := range s.roots {
		if t := tabs[name]; t == nil || t.doc == nil || !sameRenameText(t.doc.root, root) {
			return fmt.Errorf("%s changed", name)
		}
	}
	var added []*tab
	committed := false
	defer func() {
		if !committed {
			for _, t := range added {
				if t.doc != nil {
					t.doc.close()
				}
			}
		}
	}()
	changes := make([][]change, len(files))
	paths := map[string]bool{}
	for i, f := range files {
		path, err := a.absolutePath(f.name), error(nil)
		if a.remoteFor(f.name) == nil {
			path, err = a.resolveProjectPath(f.name)
		}
		if err != nil || paths[path] {
			return fmt.Errorf("invalid file %s", f.name)
		}
		paths[path] = true
		info, err := a.stat(f.name)
		if err != nil || !info.Mode().IsRegular() || !sameFile(f.disk, info) {
			return fmt.Errorf("%s changed", f.name)
		}
		t := tabs[f.name]
		if t == nil {
			t = &tab{Name: f.name}
			added = append(added, t)
			tabs[f.name] = t
		}
		if err := a.loadTab(t); err != nil {
			return err
		}
		if _, included := s.roots[f.name]; a.busy(t) || !sameFile(t.doc.disk, info) || t.dirty() && !included {
			return fmt.Errorf("%s changed", f.name)
		}
		changes[i], err = lspChanges(t.doc, f.edits)
		if err != nil {
			return fmt.Errorf("%s · %w", f.name, err)
		}
	}
	committed = true
	a.insertTabs(added...)
	for i, f := range files {
		t := tabs[f.name]
		t.Preview = false
		t.doc.applyInPlace(changes[i])
	}
	a.editDone()
	return nil
}
