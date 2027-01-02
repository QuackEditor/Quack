package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func openWorkspace(ctx context.Context, filename string) projectResult {
	config, err := readWorkspace(filename)
	if err != nil {
		return projectResult{err: err}
	}
	s, err := openSession(filename)
	if owner, ok := err.(projectInUse); ok && owner.raise(ctx, "") == nil {
		return projectResult{raised: true}
	}
	if err != nil {
		return projectResult{err: err}
	}
	if s.WorkspaceLayout != nil {
		config = *s.WorkspaceLayout
	}
	if err = s.initWorkspace(config); err != nil {
		s.close()
		return projectResult{err: err}
	}
	s.restoreOffline()
	s.rememberWorkspaceName()
	for _, f := range s.workspace.folders {
		if f.ssh != nil && s.WorkspaceSSH[f.Path] {
			f.ssh.multiplex()
		}
	}
	return projectResult{session: s}
}

func (s *session) workspaceConfig() workspaceFile {
	if s.workspace == nil {
		return workspaceFile{Name: s.title(), Folders: []workspaceLocation{{Path: s.root}}}
	}
	c := workspaceFile{Name: s.title()}
	for _, f := range s.workspace.folders {
		c.Folders = append(c.Folders, f.workspaceLocation)
	}
	return c
}

func (config workspaceFile) export(filename string) error {
	config.Folders = slices.Clone(config.Folders)
	for i, loc := range config.Folders {
		if remoteURL(loc.Path) {
			continue
		}
		if rel, err := filepath.Rel(filepath.Dir(filename), loc.Path); err == nil {
			config.Folders[i].Path = filepath.ToSlash(rel)
		}
	}
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filename, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = file.Write(append(data, '\n'))
	err = errors.Join(err, file.Close())
	if err != nil {
		os.Remove(filename)
	}
	return err
}

func (s *session) newWorkspace(config workspaceFile) (string, error) {
	dir := filepath.Join(filepath.Dir(filepath.Dir(s.state)), "workspaces")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	filename := filepath.Join(dir, fmt.Sprintf("Workspace %d%s", time.Now().UnixNano(), workspaceExt))
	if err := config.export(filename); err != nil {
		return "", err
	}
	next, err := openSession(filename)
	if err != nil {
		return "", err
	}
	defer next.close()
	if err = next.initWorkspace(config); err != nil {
		return "", err
	}
	next.WorkspaceSSH = map[string]bool{}
	for _, f := range next.workspace.folders {
		if f.ssh != nil {
			next.WorkspaceSSH[f.Path] = true
		}
	}
	next.Window, next.Width, next.Font, next.FontBase = s.Window, s.Width, s.Font, s.FontBase
	next.SidebarShare, next.LeftSidebarHidden, next.RightSidebarHidden = s.SidebarShare, s.LeftSidebarHidden, s.RightSidebarHidden
	next.GitControls, next.GraphShare = s.GitControls, s.GraphShare
	next.Restricted = s.Restricted
	prefix := next.workspace.folders[0].key
	for name, open := range s.Expanded {
		next.Expanded[filepath.Join(prefix, name)] = open
	}
	for _, name := range s.QuickFiles {
		next.QuickFiles = append(next.QuickFiles, filepath.Join(prefix, name))
	}
	next.Wraps = workspaceSettings(prefix, s.Wraps)
	next.Indents = workspaceSettings(prefix, s.Indents)
	next.Languages = workspaceSettings(prefix, s.Languages)
	for _, t := range s.Tabs {
		if t.diff != nil || t.page != nil {
			continue
		}
		t.capture()
		b, err := json.Marshal(t)
		if err != nil {
			return "", err
		}
		copy := new(tab)
		if err = json.Unmarshal(b, copy); err != nil {
			return "", err
		}
		copy.Name = t.Name
		if !copy.Untitled {
			copy.Name = filepath.Join(prefix, t.Name)
			if err = s.copyOfflineTab(next, t, copy); err != nil {
				return "", err
			}
		}
		if t == s.current() {
			next.Active = len(next.Tabs)
		}
		next.Tabs = append(next.Tabs, copy)
	}
	return filename, next.persist()
}

func workspaceSettings[T any](prefix string, settings map[string]T) map[string]T {
	if len(settings) == 0 {
		return nil
	}
	result := map[string]T{}
	for name, v := range settings {
		result[filepath.Join(prefix, name)] = v
	}
	return result
}

func (a *app) workspaceLocationPrompt(title string, submit func(string) error) {
	initial := a.root
	if a.workspace != nil {
		initial = filepath.Dir(initial)
	}
	if a.remote != nil {
		initial = ""
	} else {
		initial += string(filepath.Separator)
	}
	a.askText(title, initial, func(value string) {
		a.warnError(submit(strings.TrimSpace(value)))
	})
}
func (a *app) askAddFolder() {
	a.chooseDesktopFolder(func(a *app, dir string, err error) {
		switch {
		case a.quit || a.closeProject:
			return
		case err != nil && a.picker == nil && a.dialog == "":
			a.notify(iconWarning, "Could not open the folder picker · Enter the path instead")
			a.workspaceLocationPrompt("Add folder · absolute path", a.addWorkspaceFolder)
		case err != nil:
			a.notify(iconWarning, err.Error())
		case dir != "":
			a.warnError(a.addWorkspaceFolder(dir))
		}
	})
}

func (a *app) askAddSSHFolder() {
	a.askText("SSH or SFTP folder · sftp://user@host/path", "", func(location string) {
		location = strings.TrimSpace(location)
		if !remoteURL(location) {
			a.message("Enter an SSH or SFTP URL with an absolute folder path")
			return
		}
		a.warnError(a.addWorkspaceFolder(location))
	})
}

func (a *app) addFolderActions() []menuAction {
	return []menuAction{choice(iconNewFolder, "Add Folder to Workspace…", a.askAddFolder), choice(iconTerminal, "Add SSH Folder to Workspace…", a.askAddSSHFolder)}
}

func (a *app) addWorkspaceFolder(location string) error {
	if !filepath.IsAbs(location) && !remoteURL(location) {
		return errors.New("Enter an absolute folder path or SSH URL")
	}
	f, err := resolveFolder("", workspaceLocation{Path: location})
	if err != nil {
		return err
	}
	if f.ssh == nil {
		if _, err = os.Stat(f.Path); err != nil {
			return err
		}
	}
	config := a.workspaceConfig()
	if len(config.Folders) >= 128 {
		return errors.New("Workspace folder limit reached")
	}
	for _, other := range config.Folders {
		if other.Path == f.Path {
			return errors.New("Folder already in this workspace")
		}
	}
	config.Folders = append(config.Folders, f.workspaceLocation)
	if a.workspace == nil {
		config.Name = a.title() + " + " + f.key
		filename, err := a.newWorkspace(config)
		if err != nil {
			return err
		}
		a.nextWorkspace, a.closeProject = filename, true
		return nil
	}
	if err := a.updateWorkspace(config); err != nil {
		return err
	}
	added := a.workspace.folders[len(config.Folders)-1]
	if added.ssh != nil {
		a.connectFolder(added)
	}
	return nil
}

func (a *app) updateWorkspace(config workspaceFile) error {
	prev := a.workspace
	if err := a.initWorkspace(config); err != nil {
		return err
	}
	w := a.workspace
	a.git.panel.stop()
	a.git.requested = true
	if w.byKey[a.GitFolder] == nil {
		a.GitFolder = ""
	}
	var retained []folderRepo
	for _, r := range a.git.panel.repos {
		if w.byKey[r.key] != nil {
			retained = append(retained, r)
		}
	}
	a.applyRepositories(retained)
	for i, f := range w.folders {
		if old := prev.byKey[f.key]; old != nil {
			old.Name = f.Name
			w.folders[i], w.byKey[f.key] = old, old
		}
	}
	for _, old := range prev.folders {
		if w.byKey[old.key] == nil && old.ssh != nil {
			if old.pending != nil {
				old.cancel()
				<-old.pending
			}
			old.ssh.close()
		}
	}
	a.WorkspaceLayout = &config
	if prev.title != w.title {
		a.rememberWorkspaceName()
	}
	if a.win != nil && prev.title != w.title {
		a.win.setTitle(w.title)
	}
	if a.updateAnnouncement != nil {
		a.updateAnnouncement()
	}
	a.rebuild()
	if a.search.text != "" {
		a.scheduleSearch()
	}
	return a.persist()
}

func (a *app) connectFolder(f *workspaceFolder) {
	if a.WorkspaceSSH == nil {
		a.WorkspaceSSH = map[string]bool{}
	}
	if !a.WorkspaceSSH[f.Path] {
		f.ssh.multiplex()
	}
	a.WorkspaceSSH[f.Path] = true
	a.watchWorkspace(f)
	a.initRemote(f.ssh, false)
	if a.updateAnnouncement != nil {
		a.updateAnnouncement()
	}
	a.Expanded[f.key] = true
	f.failure = ""
	a.rebuild()
	a.warnError(a.persist())
}
func (a *app) removeWorkspaceFolder(f *workspaceFolder) {
	if w := a.syncUI.workspaceMerge; w != nil && w.repo.root == f.Path {
		a.message("Finish the merge before removing this folder")
		return
	}
	if len(a.workspace.folders) == 1 {
		a.message("Keep at least one folder in the workspace")
		return
	}
	for _, t := range a.Tabs {
		if !t.Untitled && withinEntry(t.Name, f.key) {
			a.message("Close the folder’s tabs before removing it")
			return
		}
	}
	if a.setups[f.ssh] != nil || a.repoJob != nil || a.copying != nil || a.moving != nil || a.saving != nil || a.trash != nil {
		a.message("Wait for file operations to finish")
		return
	}
	c := a.workspaceConfig()
	c.Folders = slices.DeleteFunc(c.Folders, func(loc workspaceLocation) bool { return loc.Path == f.Path })
	if withinEntry(a.options.Folder, f.key) {
		a.setSearchFolder("")
	}
	a.warnError(a.updateWorkspace(c))
}
func (a *app) workspaceMenu(e event, f *workspaceFolder) {
	item := entry{name: f.key, dir: true}
	var items []menuAction
	if f.ssh != nil && (!a.WorkspaceSSH[f.Path] || f.failure != "") {
		items = append(items, choice(iconFolder, "Connect via SSH · "+f.ssh.displayTitle(), func() { a.connectFolder(f) }))
	} else {
		items = append(items, choice(iconNewFile, "New File", func() { a.beginNaming("newFile", item) }), choice(iconNewFolder, "New Folder", func() { a.beginNaming("newFolder", item) }),
			choice(iconSearch, "Search in Folder", func() { a.setSearchFolder(f.key) }))
	}
	if f.ssh != nil && a.WorkspaceSSH[f.Path] && !f.ssh.sftp.Load() {
		items = append(items, choice(iconTerminal, "Set Up Remote Tools…", func() { a.initRemote(f.ssh, true) }))
	}
	if f.ssh == nil || a.WorkspaceSSH[f.Path] && a.prefs.TimelineSSH {
		items = append(items, choice(iconTimeline, "Recover Deleted File…", func() { a.recoverDeletedFiles(f.key) }))
	}
	index := slices.Index(a.workspace.folders, f)
	if index > 0 {
		items = append(items, choice(iconUp, "Move Folder Up", func() { a.moveWorkspaceFolder(f, -1) }))
	}
	if index+1 < len(a.workspace.folders) {
		items = append(items, choice(iconDown, "Move Folder Down", func() { a.moveWorkspaceFolder(f, 1) }))
	}
	items = append(items, a.addFolderActions()...)
	items = append(items,
		choice(iconRename, "Rename Workspace Folder…", func() {
			a.askText("Folder label", f.Name, func(name string) {
				c := a.workspaceConfig()
				c.Folders[slices.Index(a.workspace.folders, f)].Name = strings.TrimSpace(name)
				a.messageError(a.updateWorkspace(c))
			})
		}),
		choice(iconRename, "Rename Workspace…", a.renameWorkspace),
		choice(iconClipboard, "Copy Path", func() { a.copyWithNotice(f.Path, "Path copied", "path") }),
		choice(iconCollapseAll, "Remove Folder from Workspace", func() { a.removeWorkspaceFolder(f) }))
	a.showRevisionMenu(e, items...)
}

// An explicit second window gets its own view checkpoint, never a second
// writer to the source window's session.json.
func (a *app) openFolderWindow() {
	if a.workspace != nil {
		f := a.activeFolder()
		if _, _, _, err := a.fileTarget(f.key); err != nil {
			a.message(err.Error())
			return
		}
		a.launchFolderView(f.Path)
		return
	}
	file, err := a.newWorkspace(a.workspaceConfig())
	if a.messageError(err) {
		return
	}
	a.launchFolderView(file)
}
func (a *app) launchFolderView(path string) {
	a.asyncScan(func(ctx context.Context) func() {
		err := launchWindow(ctx, []string{path})
		return func() {
			a.warnError(err)
		}
	})
}

func (s *session) rememberWorkspaceName() {
	if s.workspace != nil && s.state != "" {
		_ = os.WriteFile(filepath.Join(filepath.Dir(s.state), "workspace-name"), []byte(s.title()), 0600)
	}
}
func (a *app) moveWorkspaceFolder(f *workspaceFolder, delta int) {
	c := a.workspaceConfig()
	i := slices.Index(a.workspace.folders, f)
	j := i + delta
	if i < 0 || j < 0 || j >= len(c.Folders) {
		return
	}
	c.Folders[i], c.Folders[j] = c.Folders[j], c.Folders[i]
	a.messageError(a.updateWorkspace(c))
}
func (a *app) renameWorkspace() {
	a.askText("Workspace name", a.workspace.title, a.setWorkspaceName)
}

func (a *app) setWorkspaceName(name string) {
	name = strings.TrimSpace(name)
	if name == "" || name == a.workspace.title || strings.ContainsAny(name, "\r\n\x00") {
		return
	}
	c := a.workspaceConfig()
	c.Name = name
	a.messageError(a.updateWorkspace(c))
}

func (a *app) promptOpenWorkspace() {
	a.workspaceLocationPrompt("Open .quack-workspace file", func(name string) error {
		if !filepath.IsAbs(name) || !strings.HasSuffix(name, workspaceExt) {
			return fmt.Errorf("Enter an absolute .quack-workspace path")
		}
		if _, err := readWorkspace(name); err != nil {
			return err
		}
		a.nextWorkspace, a.closeProject = name, true
		return nil
	})
}

func (a *app) promptExportWorkspace() {
	a.workspaceLocationPrompt("Save Workspace As", func(name string) error {
		if !filepath.IsAbs(name) {
			return fmt.Errorf("Enter an absolute path")
		}
		if !strings.HasSuffix(name, workspaceExt) {
			name += workspaceExt
		}
		if err := a.workspaceConfig().export(name); err != nil {
			return err
		}
		a.message("Workspace saved · " + name)
		return nil
	})
}
