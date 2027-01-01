package main

import (
	"cmp"
	"context"
	"sort"
	"strconv"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

type statusSource struct {
	ext     *installedExtension
	process string
}

type statusFeed struct {
	statusSource
	cancel context.CancelFunc
	counts extbridge.StatusCounts
}

type statusChange struct {
	feed   *statusFeed
	counts extbridge.StatusCounts
}

type statusCounter struct {
	ext           *installedExtension
	id, text, tip string
	extbridge.StatusItem
}

// Cache the priority ordering on change, not on each frame.
func (a *app) rebuildCounters() {
	x := &a.extensions
	x.counters = x.counters[:0]
	for _, f := range x.feeds {
		for id, n := range f.counts {
			spec, ok := f.ext.StatusBar[id]
			if !ok || spec.Process != f.process || n <= 0 || n > 999999 {
				continue
			}
			label := spec.Tooltip
			if label == "" {
				label = f.ext.Commands[spec.Command].Title
			}
			text := strconv.Itoa(n)
			x.counters = append(x.counters, statusCounter{f.ext, id, text, f.ext.Name + " · " + label + " · " + text, spec})
		}
	}
	sort.Slice(x.counters, func(a, b int) bool {
		i, j := &x.counters[a], &x.counters[b]
		return cmp.Or(cmp.Compare(j.Priority, i.Priority), cmp.Compare(i.ext.ID, j.ext.ID), cmp.Compare(i.id, j.id)) < 0
	})
	a.paint = true
}

func (a *app) removeFeeds(match func(statusSource) bool) {
	x := &a.extensions
	changed := false
	for key, f := range x.feeds {
		if match == nil || match(key) {
			if f.cancel != nil {
				f.cancel()
			}
			delete(x.feeds, key)
			changed = true
		}
	}
	if changed {
		a.rebuildCounters()
	}
}

func (a *app) newFeed(key statusSource) *statusFeed {
	x := &a.extensions
	if x.feeds == nil {
		x.feeds = make(map[statusSource]*statusFeed)
	}
	f := &statusFeed{statusSource: key}
	if old := x.feeds[key]; old != nil {
		if old.cancel != nil {
			old.cancel()
		}
		f.counts = old.counts
	}
	x.feeds[key] = f
	return f
}

func (a *app) setStatusCounts(id string, counts extbridge.StatusCounts) error {
	ext := a.extensions.byID(id)
	if ext == nil || !a.extensionAllowed(ext) || ext.API < 10 || len(ext.StatusBar) == 0 || !a.desktopExtensions() {
		return extbridge.Errorf(extbridge.PermissionDenied, "Status items require project approval and API 10")
	}
	for key, n := range counts {
		spec, ok := ext.StatusBar[key]
		if !ok || spec.Process != "" || n < 0 || n > 999999 {
			return extbridge.Errorf(extbridge.InvalidArgument, "Expected declared status counts between 0 and 999999")
		}
	}
	f := a.newFeed(statusSource{ext, ""})
	f.counts = counts
	a.rebuildCounters()
	return nil
}

func (a *app) startStatusFeeds(ext *installedExtension) {
	if !a.desktopExtensions() || len(ext.StatusBar) == 0 || !a.extensionAllowed(ext) {
		return
	}
	for id := range ext.Permissions.BackgroundProcesses {
		a.watchStatus(ext, id, nil)
	}
}

func (a *app) pollStatusFeeds() {
	x := &a.extensions
	for range min(len(x.statusEvents), 32) {
		event := <-x.statusEvents
		f := event.feed
		if x.feeds[f.statusSource] == f && a.extensionAllowed(f.ext) {
			f.counts = event.counts
			a.rebuildCounters()
		}
	}
	if len(x.statusEvents) > 0 {
		postWake()
	}
}
