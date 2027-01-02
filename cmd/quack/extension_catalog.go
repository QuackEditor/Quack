package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// Find the installed extensions in a worker. Saved WebViews start discovery during window setup.
func scanExtensions() (s extensionScan) {
	var dirs []string
	base, err := configFile("extensions")
	if err != nil {
		s.problems = append(s.problems, err.Error())
		s.incomplete = true
		return s
	}
	list, err := os.ReadDir(base)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		s.problems = append(s.problems, err.Error())
		s.incomplete = true
	}
	for _, e := range list {
		if !strings.HasPrefix(e.Name(), ".") {
			dirs = append(dirs, filepath.Join(base, e.Name()))
		}
	}
	var config extensionConfig
	if err := readConfig(extensionsFile, &config); err != nil {
		s.incomplete = true
		s.problems = append(s.problems, "Could not read "+extensionsFile+" · "+err.Error())
	}
	own := len(dirs)
	dirs = append(dirs, config.Folders...)
	seen := make(map[string]bool)
	names := make(map[string]bool) // shortcuts.json knows commands by name
	for _, c := range shortcutCommands {
		names[c.name] = true
	}
	for i, dir := range dirs {
		m, err := extbridge.ReadManifest(dir)
		if err != nil {
			if i >= own || extbridge.ValidID(filepath.Base(dir)) || !errors.Is(err, os.ErrNotExist) {
				s.incomplete = true
				s.problems = append(s.problems, filepath.Base(dir)+" · "+err.Error())
			}
			continue
		}
		if seen[m.ID] {
			s.problems = append(s.problems, m.ID+" is installed twice")
			continue
		}
		seen[m.ID] = true
		x := &installedExtension{Manifest: m, dir: dir, linked: i >= own}
		if v, ok := config.Installed[m.ID]; ok && !x.linked && filepath.Base(dir) == m.ID {
			x.source = v
		}
		s.installed = append(s.installed, x)
		s.addAssociations(x)
		s.addThemes(x)
		s.addServers(x)
		add := func(id, title, shortcut string, view bool) {
			name := m.Name + ": " + title
			if names[name] {
				s.problems = append(s.problems, m.ID+" · There already is a command "+name)
				return
			}
			names[name] = true
			s.commands = append(s.commands, extensionCommand{command{name: name}, shortcut, x, id, view})
		}
		for _, id := range slices.Sorted(maps.Keys(m.Commands)) {
			add(id, m.Commands[id].Title, m.Commands[id].Shortcut, false)
		}
		for _, id := range slices.Sorted(maps.Keys(m.Views)) {
			add(id, "Show "+m.Views[id].Title, m.Views[id].Shortcut, true)
		}
	}
	for id := range config.Installed {
		if !seen[id] {
			s.problems = append(s.problems, "Could not load "+id)
			s.incomplete = true
		}
	}
	for i := range s.commands {
		s.commands[i].command.id = extensionCommands + commandID(i)
		if c := s.commands[i]; !c.view && c.ext.Commands[c.id].Sidebar {
			s.sidebarCommands = append(s.sidebarCommands, c)
		}
	}
	return s
}

func (a *app) scanExtensions() {
	x := &a.extensions
	x.scanned = true
	done := make(chan extensionScan, 1)
	x.scanning = done
	before := a.prefs.Pack
	go func() {
		scan := scanExtensions()
		scan.refreshSavedTheme(before)
		done <- scan
		postWake()
	}()
}

func (a *app) extensionPalette() (list []command) {
	if !a.desktopExtensions() {
		return nil
	}
	for _, c := range a.extensions.commands {
		list = append(list, c.command)
	}
	list = append(list, command{name: "Extensions: Manage", id: manageExtensions}, command{name: "Extensions: Install from Git", id: installExtension}, command{name: "Extensions: Load Folder", id: loadExtension})
	if p := a.extensions.pending; p != nil {
		list = append(list, command{name: "Extensions: Finish Installing " + p.Name, id: finishInstall})
	}
	if len(a.extensions.installed) > 0 {
		list = append(list, command{name: "Extensions: Reload", id: reloadExtensions})
	}
	if len(a.extensions.runs) > 0 || a.extensions.stopFetch != nil {
		list = append(list, command{name: "Extensions: Cancel Running Commands", id: cancelExtensions})
	}
	if len(a.Programs) > 0 {
		list = append(list, command{name: "Extensions: Change Project Commands", id: changePrograms})
	}
	return list
}

func (a *app) runExtensionCommand(c command) bool {
	if !a.desktopExtensions() && c.id >= loadExtension {
		a.message("Extensions are not available in SSH projects")
		return true
	}
	switch c.id {
	case manageExtensions:
		a.manageExtensions()
	case loadExtension:
		a.chooseExtensionFolder()
	case installExtension:
		a.askExtensionAddress()
	case finishInstall:
		a.askInstall()
	case changePrograms:
		a.changePrograms()
	case reloadExtensions:
		a.reloadExtensions()
	case cancelExtensions:
		if stop := a.extensions.stopFetch; stop != nil {
			stop(errPackageCancelled)
		}
		a.extensions.programs.stop(nil)
		if c := a.extensions.client; c != nil && c.query != nil {
			c.query.cancel()
		}
		for id, run := range a.extensions.runs {
			run.cancelled = true
			if run.stopFormat != nil {
				run.stopFormat()
			}
			if !a.extensions.client.send(extbridge.Message{ID: id, Kind: extbridge.Cancel}) {
				a.stopExtensions() // it no longer reads
				break
			}
		}
	default:
		if c.id < extensionCommands {
			return false
		}
		for _, v := range a.extensions.commands {
			if v.name == c.name {
				a.startExtension(v)
				return true
			}
		}
		a.message("That extension is no longer installed")
	}
	return true
}

func (a *app) reloadExtensions() {
	var saved world
	a.saveWebViews(&saved)
	a.stopExtensions()
	a.queueWebViews(&saved)
	a.extensions.extensionRecovery = extensionRecovery{}
	a.scanExtensions()
	a.message("Extensions reloaded")
}

func (a *app) askExtensionAddress() {
	a.askText("Address of the Git repository", "", a.installExtension)
}

// Tests replace it, as they have no desktop.
var pickDesktopFolder = func(a *app, ctx context.Context) (string, error) {
	if a.win == nil {
		return "", errors.New("There is no window")
	}
	return a.win.pickFolder(ctx)
}

func (a *app) chooseExtensionFolder() {
	a.chooseDesktopFolder((*app).extensionFolderChosen)
}

// Use the same native chooser as the welcome screen. Dispatch its result
// on the window thread and cancel it when leaving the current project.
func (a *app) chooseDesktopFolder(done func(*app, string, error)) {
	x := &a.extensions
	if x.chosen != nil {
		return // the picker is already open
	}
	ctx, stop := context.WithCancel(context.Background())
	chosen := make(chan func(*app), 1)
	x.chosen, x.stopChoice = chosen, stop
	pick := func() {
		dir, err := pickDesktopFolder(a, ctx)
		chosen <- func(a *app) { done(a, dir, err) }
		postWake()
	}
	// AppKit and the Windows shell run modal dialogs on the window thread.
	if runtime.GOOS == "darwin" || runtime.GOOS == "windows" {
		pick()
	} else {
		go pick()
	}
}

func (a *app) extensionFolderChosen(dir string, err error) {
	switch {
	case err == nil && dir != "":
		a.addExtensionFolder(dir)
	case err != nil && a.picker == nil && a.dialog == "":
		// A minimal desktop can have no picker, so let the user type it.
		a.notify(iconWarning, "Could not open the folder picker · Enter the path instead")
		a.askText("Folder of the extension", "", a.addExtensionFolder)
	case err != nil:
		a.notify(iconWarning, extensionText(err.Error(), 200))
	}
}

// Close a picker that is still open when the window goes away.
func (a *app) stopChoosing() {
	if x := &a.extensions; x.chosen != nil {
		x.stopChoice()
		select {
		case <-x.chosen:
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (a *app) addExtensionFolder(dir string) {
	dir = strings.TrimSpace(dir)
	if rest, ok := strings.CutPrefix(dir, "~"); ok {
		if home, err := os.UserHomeDir(); err == nil {
			dir = home + rest
		}
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(a.root, dir)
	}
	a.changeExtensionFolders("Could not load the extension", func(config *extensionConfig) error {
		if _, err := extbridge.ReadManifest(dir); err != nil {
			return err
		}
		if dir := filepath.Clean(dir); !slices.Contains(config.Folders, dir) {
			config.Folders = append(config.Folders, dir)
		}
		return nil
	})
}

func (a *app) changeExtensionFolders(problem string, change func(*extensionConfig) error) {
	a.changeExtensions(problem, "", "", func() error { return saveExtensionConfig(change) })
}

// change runs in a worker, followed by a scan.
func (a *app) changeExtensions(problem, success, removed string, change func() error) {
	a.extensions.done = success
	done := make(chan extensionScan, 1)
	a.extensions.scanning = done
	go func() {
		defer postWake()
		before, _ := loadPreferences()
		err := change()
		s := scanExtensions()
		if err == nil {
			s.removed = removed
			s.refreshSavedTheme(before.Pack)
		} else {
			s.incomplete = true
			s.problems = append([]string{problem + " · " + err.Error()}, s.problems...)
		}
		done <- s
	}()
}

func saveExtensionConfig(change func(*extensionConfig) error) error {
	var config extensionConfig
	if err := readConfig(extensionsFile, &config); err != nil {
		return err
	}
	folders, installed := slices.Clone(config.Folders), maps.Clone(config.Installed)
	if err := change(&config); err != nil || slices.Equal(folders, config.Folders) && maps.Equal(installed, config.Installed) {
		return err
	}
	path, err := configFile(extensionsFile)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return atomicWrite(path, 0o600, func(w io.Writer) error {
		_, err := io.Copy(w, bytes.NewReader(append(b, '\n')))
		return err
	}, nil)
}
