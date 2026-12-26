package main

import (
	"context"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"
)

// Show a wait only once it is long enough to notice. Escape keeps its usual
// meaning until then.
const remoteWaitLabel = 500 * time.Millisecond

// A save that takes this long offers to stop.
const slowSave = 3 * time.Second

// Opening, creating and renaming a remote file need an answer before the
// editor can continue. The request runs on a worker. Keep the window alive
// until it is done, and leave the input for the main loop.
func (a *app) waitRemote(done <-chan struct{}, cancel func(), stop <-chan os.Signal, next func(int) (event, bool)) {
	begin := time.Now()
	defer func() {
		if a.waiting {
			a.waiting, a.paint = false, true
		}
	}()
	quit := func() {
		a.quit = true
		cancel()
	}
	for {
		select {
		case <-done:
			return
		case sig := <-stop:
			a.quitFor(sig)
			cancel()
		default:
		}
		if !a.waiting && time.Since(begin) >= remoteWaitLabel {
			a.waiting, a.paint = true, true
		}
		if a.waiting && a.paint && a.win != nil {
			a.render()
		}
		// The worker wakes the event queue when it finishes.
		e, ok := next(50)
		if !ok {
			continue
		}
		switch {
		case e.kind == evQuit || e.kind == evWindow && e.button == windowClose:
			quit()
			continue
		case e.kind == evUp && e.button == 1 && a.strip.hit(e.x, e.y) == closeButton:
			quit()
			continue
		case e.kind == evWindow:
			a.paint = true
		case e.kind == evKey && e.key == "Escape" && a.waiting:
			// Input meant for a file that is not going to open.
			a.queued = slices.DeleteFunc(a.queued, func(e event) bool {
				return e.kind != evWindow && e.kind != evRaise && e.kind != evKeyUp
			})
			cancel()
			continue
		case e.kind == evMouse && len(a.queued) > 0 && a.queued[len(a.queued)-1].kind == evMouse:
			a.queued[len(a.queued)-1] = e
			continue
		}
		a.queued = append(a.queued, e)
	}
}

// Replay input that arrived during a wait before asking for more.
func (a *app) nextEvent(ms int) (event, bool) {
	if len(a.queued) > 0 {
		e := a.queued[0]
		a.queued = a.queued[1:]
		return e, true
	}
	return a.win.next(ms)
}

// Regaining focus refreshes the tree and open files. Nobody asked for it, so
// it must not hold up typing. It has a connection of its own.
type remoteRefresh struct {
	cancel   context.CancelFunc
	done     chan remoteState
	tabs     map[*tab]tabRevision
	expanded map[string]bool
	listed   int
	saving   bool
	live     bool // started by the server
}

type tabRevision struct {
	name string
	disk os.FileInfo
}

type remoteState struct {
	stat func(string) (os.FileInfo, error)
	list []entry
	err  error

	files    map[*tab]liveFile
	outdated []*tab // kept as they are, for one notice
}

func (t *tab) revision() tabRevision {
	r := tabRevision{name: t.Name}
	if t.doc != nil {
		r.disk = t.doc.disk
	}
	return r
}

func (a *app) refreshRemote() {
	if a.refreshing != nil {
		a.refreshing.live = false // the user is back
		return
	}
	a.startRefresh(false)
}

func (a *app) startRefresh(live bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	r := a.remote
	w := &remoteRefresh{
		cancel: cancel, done: make(chan remoteState, 1), tabs: map[*tab]tabRevision{},
		expanded: maps.Clone(a.Expanded), listed: r.listed, saving: a.saving != nil, live: live,
	}
	reload := map[*tab]tabRevision{}
	for _, t := range a.Tabs {
		w.tabs[t] = t.revision()
		if live && !t.Untitled && t.doc != nil && !t.dirty() && t.download == nil {
			reload[t] = w.tabs[t]
		}
	}
	stats, list := statsRequest(a.Tabs), listRequest(a.Expanded)
	a.refreshing = w
	load := func() (s remoteState) {
		if len(stats.Files) > 0 {
			v, err := r.exchange(ctx, &r.checks, stats, nil, nil)
			s.stat, s.err = r.tabInfo(v), err
		}
		if s.err == nil {
			v, err := r.exchange(ctx, &r.checks, list, nil, nil)
			s.list, s.err = v.entries(), err
		}
		return s
	}
	go func() {
		defer cancel()
		s := load()
		if live && s.err != nil {
			// The connection can die unnoticed while nothing uses it.
			s = load()
		}
		if s.err == nil {
			s.files = r.readChanged(ctx, s.stat, reload)
		}
		w.done <- s
		postWake()
	}()
}

func (a *app) pollRefresh() {
	w := a.refreshing
	// A drag or a moving view holds on to offsets in the current text.
	if w == nil || w.live && (a.drag != "" || a.scrolling()) {
		return
	}
	var s remoteState
	select {
	case s = <-w.done:
	default:
		return
	}
	a.refreshing = nil
	a.remote.watch.refreshed(s.err)
	if s.err != nil {
		if !w.live {
			a.notify(iconWarning, s.err.Error())
		}
		return
	}
	if s.stat != nil {
		// Skip a tab that was saved, renamed or reloaded meanwhile.
		a.checkTabs(s.stat, func(t *tab) bool {
			old, ok := w.tabs[t]
			if !ok || old != t.revision() {
				return false
			}
			if !w.live {
				return true
			}
			need, _ := a.checkLive(t, &s)
			return need
		}, w.live)
		a.announce(s.outdated)
	}
	if a.remote.listed == w.listed && maps.Equal(a.Expanded, w.expanded) {
		// Uploads of other people come and go.
		if w.saving || w.live {
			s.list = slices.DeleteFunc(s.list, uploading)
		}
		a.remote.initial = s.list
		a.rebuild()
	}
}

func (a *app) stopRefresh() {
	if a.refreshing != nil {
		a.refreshing.cancel()
		a.refreshing = nil
	}
}

func (a *app) slowSaving() bool {
	return a.saving != nil && a.remote != nil && time.Since(a.saving.started) >= slowSave
}

// The server may have stored the file before it went quiet. The draft stays,
// and the next save checks the revision.
func (a *app) stopSaveKey(e event) bool {
	if e.key != "Escape" || !a.slowSaving() || !a.quit && !a.closeProject && (a.dialog != "" || a.settings != nil || a.popupOpen()) {
		return false
	}
	a.remote.stopSaves()
	return true
}

var errRemoteStopped = errors.New("Stopped waiting for the server · refresh to retry")
var errRemoteTimeout = errors.New("The server did not answer in time")

func statsRequest(tabs []*tab) sshRequest {
	q := sshRequest{Op: "stats"}
	for _, t := range tabs {
		if !t.Untitled && (t.doc != nil || t.missing) {
			q.Files = append(q.Files, filepath.ToSlash(t.Name))
		}
	}
	return q
}

func listRequest(expanded map[string]bool) sshRequest {
	q := sshRequest{Op: "list"}
	for name, yes := range expanded {
		if yes {
			q.Expanded = append(q.Expanded, filepath.ToSlash(name))
		}
	}
	return q
}
