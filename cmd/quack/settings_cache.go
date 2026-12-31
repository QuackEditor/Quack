package main

import (
	"errors"
	"os"
)

// Keep the live documents, undo history, viewport and Git selection intact.
// Per-file wrap choices revert to the editor default.
func (a *app) clearCaches() {
	if a.clearingCaches != nil {
		return
	}
	a.avatars.stop()
	a.resetAtlas()
	a.blame.stop()
	a.git.rows = nil
	a.stopMinimaps()
	a.minimap = minimap{}
	a.status.root, a.status.encoding = nil, ""
	a.goTypes.stop()
	a.goTypes = goTypeIndex{}
	a.indexGoTypes(false)
	for _, tab := range a.Tabs {
		tab.doc.clearCaches()
		if p := tab.diff; p != nil && p.revisionPreview != nil {
			p.old.clearCaches()
			p.draft.clearCaches()
		}
	}
	if p := a.revision; p != nil {
		p.old.clearCaches()
		p.draft.clearCaches()
	}

	if len(a.Wraps) != 0 {
		a.Wraps = nil
		a.changedWrap()
		if a.state != "" {
			a.checkpointSoon()
		}
	}

	a.extensions.catalog.stop()
	// Never remove the parent
	// directory: on Windows it can also contain the Quack installation.
	done := make(chan error, 1)
	a.clearingCaches = done
	go func() {
		err := clearAvatarCache()
		registryDisk.Lock()
		if dir := registryCacheDir(); dir != "" {
			err = errors.Join(err, os.RemoveAll(dir))
		}
		registryDisk.Unlock()
		done <- err
	}()
	a.paint = true
}

func (d *document) clearCaches() {
	if d != nil {
		d.syntax, d.symbols, d.mapEdits = nil, nil, nil
		d.language = detectedLanguage{}
	}
}

func (a *app) pollClearCaches() {
	select {
	case err := <-a.clearingCaches:
		a.clearingCaches = nil
		a.paint = true // Visible Git rows can now request fresh avatars.
		var problem string
		if err != nil {
			problem = "Could not clear caches · " + err.Error()
		}
		if s := a.settings; s != nil {
			s.cachesCleared, s.cacheProblem = err == nil, problem
		} else if problem != "" {
			a.notify(iconWarning, problem)
		}
	default:
	}
}
