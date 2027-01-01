package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/QuackEditor/Quack/internal/toolpath"
)

const restrictedNotice = "Restricted project · Change this in Preferences → Git & tools"

// Acquire the folder lock directly. Forwarding to an existing window could
// open a document before that window has adopted the restriction.
func openRestrictedProject(arg string) (*session, error) {
	if arg == "" {
		return nil, errors.New("-restricted requires a local project folder")
	}
	path, err := filepath.Abs(arg)
	if err != nil {
		return nil, err
	}
	root, err := toolpath.Canonical(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("-restricted requires a local project folder")
	}
	s, err := openSession(root)
	if err != nil {
		if _, ok := err.(projectInUse); ok {
			return nil, errors.New("close this project first or restrict it in Preferences → Git & tools")
		}
		return nil, err
	}
	s.Restricted = true
	s.inheritedRestriction = false
	if err := s.persist(); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

// Check ancestor sessions without acquiring their locks or restoring tabs.
func restrictedParent(base, root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", nil
	}
	for dir := filepath.Dir(root); dir != root; dir = filepath.Dir(dir) {
		root = dir
		var flags struct{ Restricted bool }
		data, err := os.ReadFile(filepath.Join(sessionDir(base, dir), "session.json"))
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return "", err
		}
		if err = json.Unmarshal(data, &flags); err != nil {
			return "", err
		}
		if flags.Restricted {
			return dir, nil
		}
	}
	return "", nil
}

func (a *app) restricted() bool { return a.session != nil && a.Restricted }

func (a *app) blockRestricted() bool {
	if !a.restricted() {
		return false
	}
	a.message(restrictedNotice)
	return true
}

func (a *app) allowTerminalClipboard(p *termPane, id int) bool {
	return a.session != nil && a.TerminalClipboard && !a.Restricted && a.focused && a.settings == nil && id != 0 && p.id == id && p.shown && a.terminalInput() == p
}

func (a *app) reviewRestrictions() {
	if a.session == nil || a.root == "" || a.remote != nil {
		return
	}
	s := a.session
	if s.inheritedRestriction {
		a.message("Allow tools in the restricted parent project first")
		return
	}
	restrict := !s.Restricted
	title, action, detail := "Restrict this project?", "Restrict project", "Stops extension jobs, WebViews, language servers and all terminal tabs."
	if !restrict {
		title, action, detail = "Allow tools again?", "Allow tools", "Previously approved extensions and servers can run with your access."
	}
	a.askMenu(choice(iconWarning, title, nil), cancelChoice(), choice(iconCheck, action, func() {
		if a.session == s {
			a.setRestricted(restrict)
		}
	}), choice(iconWarning, detail, nil))
}

func (a *app) stopRestrictedWorker(x *installedExtension) {
	if len(x.Permissions.BackgroundProcesses) > 0 && a.Extensions[x.ID] == x.grant() {
		a.removeFeeds(func(key statusSource) bool { return key.ext == x })
		// Pausing a project keeps its stored status and approvals intact.
		for id := range x.Permissions.BackgroundProcesses {
			for _, address := range a.workerAddresses(x, id) {
				a.extensions.webWorkers.Go(func() { stopBackground(address) })
			}
		}
	}
}

func (a *app) setRestricted(on bool) {
	if a.Restricted == on {
		return
	}
	a.Restricted = on
	if a.workspaceGitEnabled() {
		a.git.requested = true
	}
	if on {
		if b := a.saving; b != nil {
			if b.stopFormat != nil {
				b.stopFormat()
			}
			for tab, item := range b.pending {
				item.format = nil
				b.pending[tab] = item
			}
		}
		a.stopTerminals()
		a.stopLSP()
		a.avatars.stop()
		clear(a.avatarTiles)
		for _, r := range a.extensions.runs {
			if r.stopFormat != nil {
				r.stopFormat()
			}
		}
		a.extensions.programs.stop(nil)
		a.closeExtensionView()
		a.stopExtensions()
		a.resolvePageTabs()
		for _, x := range a.extensions.installed {
			a.stopRestrictedWorker(x)
		}
	} else {
		for _, x := range a.extensions.installed {
			a.startStatusFeeds(x)
		}
	}
	a.paint = true
	a.checkpointSoon()
}
