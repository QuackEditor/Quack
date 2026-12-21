package main

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// The worker reads an immutable tree snapshot. The editor keeps its own
// cursor, undo stack and live root while the kernel writes and syncs files.
type saveItem struct {
	tab      *tab
	snapshot document
	err      error
}
type saveBatch struct {
	pull       *pullPlan
	items      []saveItem
	closeAfter *tab
	stage      *stageRequest
	checkout   *checkoutRequest
	done       chan struct{}
}

func (a *app) busy(t *tab) bool {
	if a.saving != nil {
		for i := range a.saving.items {
			if a.saving.items[i].tab == t {
				return true
			}
		}
	}
	return false
}
func (a *app) saveFiles(all bool) bool {
	if all {
		return a.saveTab(nil)
	}
	if a.current() == nil {
		return false
	}
	return a.saveTab(a.current())
}

// A nil target saves all dirty tabs. Staging can save a specific background tab.
func (a *app) saveTab(target *tab) bool { return a.saveSelected(target, nil) }
func (a *app) saveSelected(target *tab, include func(*tab) bool) bool {
	if a.moving != nil {
		a.message(waitForRename)
		return false
	}
	if a.saving != nil {
		a.message("Save in progress · new edits remain in drafts")
		return false
	}
	batch := &saveBatch{done: make(chan struct{})}
	for _, t := range a.Tabs {
		if (target != nil && target != t) || !t.dirty() || include != nil && !include(t) {
			continue
		}
		item := saveItem{tab: t, err: a.loadTab(t)}
		if item.err == nil {
			item.snapshot = *t.doc
			t.doc.lastType = time.Time{}
		}
		batch.items = append(batch.items, item)
	}
	if len(batch.items) == 0 {
		return false
	}
	a.saving = batch
	a.notice = ""
	go func() {
		defer close(batch.done)
		for i := range batch.items {
			item := &batch.items[i]
			if item.err == nil {
				item.err = item.snapshot.save()
			}
		}
	}()
	return true
}

func (a *app) finishSave(wait bool) bool {
	batch := a.saving
	if wait {
		<-batch.done
	} else {
		select {
		case <-batch.done:
		default:
			return false
		}
	}
	a.saving = nil
	a.git.requested = true
	var failures []string
	for _, item := range batch.items {
		t := item.tab
		if item.err != nil {
			if errors.Is(item.err, os.ErrNotExist) {
				t.setFileError(item.err)
				failures = append(failures, t.Name+" · "+missingFileTitle)
			} else {
				failures = append(failures, fmt.Sprintf("%s · %v", t.Name, item.err))
			}
			continue
		}
		t.setFileError(nil)
		d := t.doc
		d.disk = item.snapshot.disk
		if d.version == item.snapshot.version {
			d.saved = d.root
			if a.lsp != nil && a.lsp.diagnostics.doc == d {
				a.lsp.diagnostics.saved = true
				a.lsp.diagnostics.due = time.Now()
			}
		} else {
			// Line indexing may have completed while the snapshot was on disk.
			d.saved = item.snapshot.root.reindex()
		}
		t.logged = nil
	}
	a.scheduleSearch()
	if len(failures) != 0 {
		a.notify(iconWarning, strings.Join(failures, " · "))
	} else if len(batch.items) == 1 {
		a.notify(iconCheck, "Saved")
	} else {
		a.notify(iconCheck, fmt.Sprintf("Saved %d files", len(batch.items)))
	}
	if r := batch.stage; r != nil && len(failures) == 0 {
		if r.tab.doc != nil && r.tab.doc.root == r.snapshot && r.tab.Name == r.item.name && !r.tab.dirty() {
			r.disk = r.tab.doc.disk
			a.applyStage(r)
		} else {
			a.message(errChangeMoved.Error())
		}
	}
	if t := batch.closeAfter; t != nil && !t.dirty() && t == a.current() {
		a.removeTab(a.Active, true)
		return true
	}
	ok := a.store() && len(failures) == 0
	if p := batch.pull; ok && p != nil && !a.quit && !a.closeProject {
		if slices.ContainsFunc(a.Tabs, func(t *tab) bool { return t.dirty() && p.draftAffected(a, t) }) {
			a.message("New edits arrived · Pull canceled")
		} else {
			a.prepareStash(*p)
		}
	}
	if r := batch.checkout; ok && r != nil && !a.quit && !a.closeProject {
		if a.hasDrafts() {
			a.message("New edits remain in drafts · Switch cancelled")
		} else {
			a.requestCheckout(*r)
		}
	}
	return ok
}
