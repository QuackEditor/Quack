package main

import (
	"context"
	"math"
	"os"
	"sync/atomic"
)

// A remote file that is too large to download without asking.
type downloadRequest struct {
	name string
	size int64
}

// A large download belongs to its tab. Closing the tab stops it.
type download struct {
	size   int64
	got    atomic.Int64
	base   os.FileInfo // the open version this one replaces, if any
	cancel context.CancelFunc
	done   chan downloadResult
	label  string
}

type downloadResult struct {
	file *sshDownload
	err  error
}

// Leave room for the file to grow, so that a busy log does not ask every time.
func (t *tab) downloadLimit() int64 {
	return min(t.Accepted, math.MaxInt64-askDownloadSize) + askDownloadSize
}

func (a *app) askDownload(name string, size int64) {
	a.download = &downloadRequest{name, size}
	a.dialog, a.focus, a.closeFocus = "download", "dialog", closeCancel
	a.dialogPressed = noPart
	a.paint = true
}

// Download a file the user has already agreed to, or else ask. An open file
// only asks after an explicit refresh, never when the window regains focus.
func (a *app) wantDownload(t *tab, ask bool) {
	if t.large == 0 || t.download != nil {
		return
	}
	if t.Accepted > 0 && t.large <= t.downloadLimit() {
		a.startDownload(t)
	} else if ask {
		a.askDownload(t.Name, t.large)
	}
}

func (a *app) confirmDownload(yes bool) {
	r := a.download
	a.download, a.dialog, a.focus = nil, "", "code"
	if !yes {
		return
	}
	for _, t := range a.Tabs {
		if t.Name == r.name {
			t.Accepted, t.large = r.size, r.size
			a.wantDownload(t, false)
			return
		}
	}
	defer a.remember(a.location())
	t := &tab{Name: r.name, Accepted: r.size, large: r.size}
	a.startDownload(t)
	a.showTab(a.insertTabs(t))
}

func (a *app) startDownload(t *tab) {
	_, rel, remote, err := a.fileTarget(t.Name)
	if err != nil || remote == nil {
		a.message("SSH folder unavailable")
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d := &download{size: t.large, cancel: cancel, done: make(chan downloadResult, 1)}
	if t.doc != nil {
		d.base = t.doc.disk
	}
	t.setFileError(nil)
	t.download = d
	a.paint = true
	go func(r *sshProject, name string, limit int64) {
		file, err := r.fetch(ctx, name, limit, &d.got)
		d.done <- downloadResult{file, err}
	}(remote, rel, t.downloadLimit())
}

// Wait for the transfer to end and remove what it received.
func (d *download) discard() {
	d.cancel()
	if r := <-d.done; r.file != nil {
		os.Remove(r.file.path)
	}
}

func (t *tab) stopDownload() {
	if t.download != nil {
		t.download.cancel()
		go t.download.discard()
		t.download = nil
	}
}

// Cancelling also withdraws consent, so returning to the tab asks again.
func (a *app) cancelDownload(t *tab) {
	size := t.download.size
	t.stopDownload()
	t.Accepted, t.large = 0, size
	t.problem = "Download cancelled · refresh to download"
	a.paint = true
}

// Escape has other uses. Only take it when the message offering it is visible
// and, in Vim, never on the way out of Insert or Visual mode.
func (a *app) downloadKey(e event) bool {
	if e.key != "Escape" || a.session == nil || a.settings != nil || a.dialog != "" || a.naming != nil || a.scanning != nil || a.popupOpen() {
		return false
	}
	if a.focus != "code" && !a.sidebarFocused() && (a.focus != "search" || a.quick || a.search.text != "") {
		return false
	}
	t := a.current()
	if t == nil || t.download == nil || t.doc != nil && (a.keys.vim.mode != normal || a.keys.vim.pending != "") {
		return false
	}
	a.cancelDownload(t)
	return true
}

func (d *download) progress() string {
	return "Downloading…  " + fileSize(int(d.got.Load())) + " of " + fileSize(int(d.size)) + "  Esc to cancel"
}

func (a *app) downloading() bool {
	if a.session == nil || a.remote == nil && a.workspace == nil {
		return false
	}
	for _, t := range a.Tabs {
		if t.download != nil {
			return true
		}
	}
	return false
}

func (a *app) pollDownloads() {
	if !a.downloading() {
		return
	}
	for _, t := range a.Tabs {
		// A save changes the revision that decides whether to keep the result.
		if t.download == nil || a.busy(t) {
			continue
		}
		select {
		case r := <-t.download.done:
			a.finishDownload(t, r)
		default:
			if s := t.download.progress(); t == a.current() && s != t.download.label {
				t.download.label = s
				a.paint = true
			}
		}
	}
}

func (a *app) finishDownload(t *tab, r downloadResult) {
	d := t.download
	d.cancel()
	t.download = nil
	a.paint = true
	if r.err != nil {
		t.setFileError(r.err)
		if t.large == 0 && !t.missing {
			t.large = d.size
		}
		return
	}
	if t.doc != nil && t.doc.disk != d.base {
		// Saved or renamed meanwhile. The next refresh compares again.
		os.Remove(r.file.path)
		return
	}
	t.fetched = r.file
	if t.doc != nil {
		a.reloadTab(t)
		return
	}
	if a.loadTab(t) == nil && t == a.current() {
		a.bindEditor()
		if len(t.doc.conflict) > 0 {
			a.notify(iconWarning, "Unresolved edits · Ctrl+Shift+R to review")
		}
	}
	a.scheduleSearch()
}
