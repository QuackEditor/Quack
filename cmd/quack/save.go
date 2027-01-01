package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"
)

// The worker reads an immutable tree snapshot. The editor keeps its own
// cursor, undo stack and live root while the kernel writes and syncs files.
type saveItem struct {
	capture  timelineCapture
	tab      *tab
	snapshot document
	err      error
	indexing bool
	format   *formatJob
}
type saveBatch struct {
	waiters    []func([]string)
	formatting bool
	stopFormat context.CancelFunc
	warnings   []string
	labelAt    time.Time
	then       func() // a Git operation that waits for its drafts
	items      []saveItem
	pending    map[*tab]saveItem
	failures   []string
	count      int
	closeAfter *tab
	stage      *stageRequest
	checkout   *checkoutRequest
	done       chan struct{}
	started    time.Time
	slow       bool // offers to stop
}

func (a *app) busy(t *tab) bool {
	if a.saving != nil {
		if _, ok := a.saving.pending[t]; ok {
			return true
		}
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
		if a.shared != nil {
			a.shared.send(sharedMessage{Op: "save-all", Roots: a.sharedRoots()})
		}
		return a.queueSave(nil, nil, saveNormal)
	}
	if a.current() == nil {
		return false
	}
	if a.current().Untitled {
		a.promptSaveAs(false)
		return false
	}
	return a.queueSave(a.current(), nil, saveNormal)
}

// A nil target saves all dirty tabs that have a file. Staging can save a specific background tab.
func (a *app) saveSelected(target *tab, include func(*tab) bool) bool {
	return a.queueSave(target, include, saveUnformatted)
}

type saveMode int

const (
	saveNormal saveMode = iota
	saveUnformatted
	saveRestore
)

func (a *app) queueSave(target *tab, include func(*tab) bool, mode saveMode) bool {
	format := mode == saveNormal
	if a.moving != nil {
		a.message(waitForRename)
		return false
	}
	batch := a.saving
	if batch == nil {
		batch = &saveBatch{}
	}
	requested := false
	for _, t := range a.Tabs {
		if t.Untitled || target != nil && target != t || include != nil && !include(t) || !t.dirty() && !a.busy(t) {
			continue
		}
		if root := a.syncUI.mergeWriting; root != "" {
			if dir, _, _, err := a.fileTarget(t.Name); err == nil && dir == root {
				a.notify(iconWarning, "Merge in progress · save again when it finishes")
				continue
			}
		}
		if a.shared != nil && t.doc != nil {
			select {
			case <-a.shared.connected:
			default:
				a.notify(iconWarning, "Shared session reconnecting · save again when connected")
				continue
			}
			if a.shared.resume[t.doc.sharedPath] != nil {
				a.notify(iconWarning, "Checking the recovered draft · save again when connected")
				continue
			}
			if v := a.shared.views[t.doc.sharedPath]; v != nil && v.blocked {
				a.notify(iconWarning, "Resolve the other window’s draft before saving "+t.Name)
				continue
			}
		}
		item := saveItem{tab: t, err: a.loadTab(t)}
		if item.err == nil {
			rules := t.doc.rules
			if format && !t.doc.binary() && !t.doc.readOnly {
				switch rules.get("charset") {
				case "utf-8-bom":
					t.doc.bom = true
				case "utf-8":
					t.doc.bom = false
				}
			}
			item.snapshot = *t.doc
			item.capture = a.captureTimeline(t.Name, t.doc)
			if mode == saveRestore {
				item.capture.job.event, item.capture.job.eventDetail = timelineRestore, "revision"
			}
			if format && (a.remoteFor(t.Name) == nil || a.remoteFor(t.Name).server != nil) && !t.doc.binary() && !t.doc.readOnly {
				id := a.FormatOnSave[formatSuffix(t.Name)]
				switch value := rules.get("format_on_save"); value {
				case "", "true", "unset", id:
					// Only the user's per-suffix choice can enable a formatter.
				default:
					id = ""
				}
				if id != "" {
					if ext := a.extensions.byID(id); ext != nil && a.extensionAllowed(ext) && !t.doc.binary() && !t.doc.readOnly && !a.privateToolPath(t.Name) {
						item.format = a.newFormatJob(t, ext, false)
					}
				}
			}
			item.indexing = t.doc.src.ready != nil
			if format && !item.indexing && !t.doc.readOnly && !t.doc.binary() && rules.cleanup() && t.doc.root.len() <= 8<<20 {
				if item.format == nil {
					item.format = &formatJob{name: t.Name, text: t.doc.root, version: t.doc.version, eol: t.doc.eol}
				}
				item.format.rules = rules
			}
			t.doc.lastType = time.Time{}
		}
		requested = true
		if a.saving == nil {
			batch.items = append(batch.items, item)
		} else {
			// Freeze the revision at the keypress. A newer request for the
			// same tab supersedes any write that hasn't started yet.
			if batch.pending == nil {
				batch.pending = make(map[*tab]saveItem)
			}
			batch.pending[t] = item
		}
	}
	if !requested {
		return false
	}
	if a.saving == nil {
		a.saving = batch
		if a.remote != nil {
			a.remote.allowSaves()
		} else if a.workspace != nil {
			for _, f := range a.workspace.folders {
				if f.ssh != nil {
					f.ssh.allowSaves()
				}
			}
		}
		batch.start()
	}
	a.notice = ""
	return true
}

func (batch *saveBatch) start() {
	batch.done = make(chan struct{})
	batch.started, batch.slow = time.Now(), false
	// Formatting is a separate worker pass, never ctx.exec (which waits for saves).
	for _, item := range batch.items {
		if item.format != nil {
			batch.formatting = true
			ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
			batch.stopFormat = cancel
			go func() {
				defer close(batch.done)
				defer cancel()
				for _, v := range batch.items {
					if v.format != nil {
						v.format.run(ctx)
					}
				}
			}()
			return
		}
	}
	go func() {
		defer close(batch.done)
		batch.writeFiles()
	}()
}

func (a *app) finishSave(wait bool) bool {
	batch := a.saving
	for {
		if wait {
			<-batch.done
		} else {
			select {
			case <-batch.done:
			default:
				return false
			}
		}
		if batch.formatting {
			batch.formatting = false
			batch.stopFormat = nil
			for i := range batch.items {
				item := &batch.items[i]
				job := item.format
				item.format = nil
				if job == nil || job.ext != nil && a.restricted() {
					continue
				}
				t := item.tab
				if _, newer := batch.pending[t]; newer {
					continue
				}
				if job.pending != nil && a.undisturbed() && a.extensions.chosen == nil {
					a.reviewTool(*job.pending, func(ok bool) {
						if ok {
							a.message("Formatter approved for future saves")
						}
					})
				}
				if job.err != nil {
					batch.warnings = append(batch.warnings, t.Name+" · "+job.err.Error())
				} else if job.current(a, t) && len(job.ops) > 0 {
					job.apply(a, t.doc)
					item.snapshot = *t.doc
					item.capture = a.captureTimeline(t.Name, t.doc)
				}
			}
			batch.start()
			continue
		}
		batch.reconcile(a)
		if a.extensions.client != nil {
			for i := range batch.items {
				if batch.items[i].err == nil {
					a.extensionEvent("save", batch.items[i].tab.Name)
				}
			}
		}
		if len(batch.pending) == 0 {
			break
		}
		batch.items = batch.items[:0]
		for _, t := range a.Tabs {
			if item, ok := batch.pending[t]; ok {
				if a.restricted() {
					item.format = nil
				}
				batch.items = append(batch.items, item)
			}
		}
		batch.pending = nil
		batch.start()
	}
	a.saving = nil
	a.indexGoTypes(true)
	if a.workspace == nil {
		a.git.requested = true
	}
	failures := batch.failures
	a.extensions.programs.saved(len(failures) == 0)
	for _, f := range batch.waiters {
		f(failures)
	}
	a.scheduleSearch()
	if len(failures) != 0 {
		a.notify(iconWarning, strings.Join(failures, " · "))
	} else if len(batch.warnings) > 0 {
		a.notify(iconWarning, "Saved without formatting · "+batch.warnings[0])
	} else if batch.count == 1 {
		a.notify(iconCheck, "Saved")
	} else {
		a.notify(iconCheck, fmt.Sprintf("Saved %d files", batch.count))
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
	if ok && batch.then != nil && !a.quit && !a.closeProject {
		batch.then()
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

func (batch *saveBatch) reconcile(a *app) {
	for _, item := range batch.items {
		t := item.tab
		if item.err != nil {
			delete(batch.pending, t) // Never retry an ambiguous or failed write automatically.
			if errors.Is(item.err, os.ErrNotExist) {
				t.setFileError(item.err)
				batch.failures = append(batch.failures, t.Name+" · "+missingFileTitle)
			} else {
				batch.failures = append(batch.failures, fmt.Sprintf("%s · %v", t.Name, item.err))
			}
			continue
		}
		t.setFileError(nil)
		if a.workspace != nil {
			a.repoSaved(t.Name)
		}
		d := t.doc
		d.disk, d.savedBOM = item.snapshot.disk, item.snapshot.bom
		if d.version == item.snapshot.version {
			d.saved = d.root
			if a.lsp != nil && a.lsp.diagnostics.doc == d {
				a.lsp.diagnostics.saved = true
				a.lsp.diagnostics.due = time.Now()
			}
		} else if item.indexing && d.src.ready == nil {
			// Line indexing may have completed while the snapshot was on disk.
			d.saved = item.snapshot.root.reindex()
		} else {
			d.saved = item.snapshot.root
		}
		if next, ok := batch.pending[t]; ok {
			// Rebase only against our own successful write. The next worker
			// must still reject any intervening external change.
			next.snapshot.disk, next.snapshot.saved, next.snapshot.savedBOM = d.disk, d.saved, d.savedBOM
			batch.pending[t] = next
		} else {
			batch.count++
		}
		t.logged = nil
	}
}

// A stalled host must not hold up local writes or the uploads to another
// server. Preserve the order of writes within each connection.
func (batch *saveBatch) writeFiles() {
	groups := map[*sshProject][]*saveItem{}
	for i := range batch.items {
		item := &batch.items[i]
		var project *sshProject
		if remote, ok := item.snapshot.disk.(*sshFile); ok {
			project = remote.project
		}
		groups[project] = append(groups[project], item)
	}
	var wg sync.WaitGroup
	write := func(items []*saveItem) {
		for _, item := range items {
			if item.err == nil {
				item.err = item.writeShared()
			}
		}
	}
	for project, items := range groups {
		if project != nil {
			wg.Go(func() { write(items) })
		}
	}
	write(groups[nil])
	wg.Wait()
}
