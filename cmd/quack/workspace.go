package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/localfile"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

const workspaceExt = ".quack-workspace"

// Only these fields are portable. In particular no saved buffers, grants,
// connection options, commands or window state come from a workspace file.
type workspaceFile struct {
	Name    string              `json:"name,omitempty"`
	Folders []workspaceLocation `json:"folders"`
}
type workspaceLocation struct {
	Path string `json:"path"`
	Name string `json:"name,omitempty"`
}

type workspace struct {
	watchedTabs int
	title       string
	folders     []*workspaceFolder
	byKey       map[string]*workspaceFolder
}
type workspaceFolder struct {
	branchBadge box
	restricted  bool
	workspaceLocation
	key     string
	ssh     *sshProject
	listing []entry
	pending chan workspaceList
	cancel  context.CancelFunc
	refresh bool
	reload  bool
	retry   time.Time
	failure string
}
type workspaceList struct {
	reload    bool
	entries   []entry
	err       error
	remote    remoteState
	revisions map[*tab]tabRevision
}

func readWorkspace(filename string) (workspaceFile, error) {
	var config workspaceFile
	file, err := os.Open(filename)
	if err != nil {
		return config, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return config, err
	}
	if !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return config, errors.New("Expected a workspace file under 1 MiB")
	}
	b, err := io.ReadAll(io.LimitReader(file, (1<<20)+1))
	if err == nil {
		err = json.Unmarshal(b, &config)
	}
	if err != nil {
		return config, fmt.Errorf("read workspace: %w", err)
	}
	if len(config.Folders) == 0 || len(config.Folders) > 128 {
		return config, errors.New("Choose between 1 and 128 workspace folders")
	}
	return config, nil
}

func resolveFolder(base string, loc workspaceLocation) (*workspaceFolder, error) {
	f := &workspaceFolder{workspaceLocation: loc}
	if strings.ContainsAny(loc.Name, "\r\n\x00") || loc.Path == "" {
		return nil, errors.New("Invalid workspace folder")
	}
	if strings.HasPrefix(loc.Path, "ssh:") {
		r, err := parseSSH(loc.Path)
		if err != nil {
			return nil, err
		}
		f.Path, f.ssh = r.url, r
		f.key = path.Base(r.root)
	} else {
		p := filepath.FromSlash(loc.Path)
		if !filepath.IsAbs(p) {
			p = filepath.Join(base, p)
		}
		p = filepath.Clean(p)
		if info, err := os.Stat(p); err == nil {
			if !info.IsDir() {
				return nil, fmt.Errorf("%s is not a folder", p)
			}
			p, err = toolpath.Canonical(p)
			if err != nil {
				return nil, err
			}
		}
		f.Path, f.key = p, filepath.Base(p)
		f.restricted = folderRestricted(p)
	}
	if !filepath.IsLocal(f.key) || f.key == "." || strings.ContainsAny(f.key, "/\\\n\r") {
		f.key = "Folder"
	}
	return f, nil
}

// Names in a session are prefixed with a stable, private key. Reserve keys
// even after removal so old drafts can never attach to a replacement folder.
func (s *session) initWorkspace(config workspaceFile) error {
	w := &workspace{title: config.Name, byKey: map[string]*workspaceFolder{}}
	if w.title == "" {
		w.title = strings.TrimSuffix(filepath.Base(s.root), workspaceExt)
	}
	if s.FolderKeys == nil {
		s.FolderKeys = map[string]string{}
	}
	for _, loc := range config.Folders {
		f, err := resolveFolder(filepath.Dir(s.root), loc)
		if err != nil {
			return err
		}
		base := f.key
		for k, p := range s.FolderKeys {
			if p == f.Path {
				f.key = k
				break
			}
		}
		for n := 2; s.FolderKeys[f.key] != "" && s.FolderKeys[f.key] != f.Path; n++ {
			f.key = fmt.Sprintf("%s (%d)", base, n)
		}
		if w.byKey[f.key] != nil {
			return fmt.Errorf("Folder already in workspace: %s", f.Path)
		}
		if s.FolderKeys[f.key] == "" {
			s.FolderKeys[f.key] = f.Path
			s.Expanded[f.key] = true
		}
		w.byKey[f.key] = f
		w.folders = append(w.folders, f)
	}
	s.workspace = w
	return nil
}

func (s *session) folderFor(name string) (*workspaceFolder, string) {
	if s.workspace == nil || !filepath.IsLocal(name) || filepath.Clean(name) != name {
		return nil, ""
	}
	key, rel, _ := strings.Cut(name, string(filepath.Separator))
	if rel == "" {
		rel = "."
	}
	if !filepath.IsLocal(rel) {
		return nil, ""
	}
	return s.workspace.byKey[key], rel
}

func (s *session) fileTarget(name string) (root, rel string, r *sshProject, err error) {
	if s.workspace == nil {
		return s.root, name, s.remote, nil
	}
	f, rel := s.folderFor(name)
	if f == nil {
		return "", "", nil, errors.New("Choose a folder in this workspace")
	}
	if f.ssh != nil && !s.WorkspaceSSH[f.Path] {
		return "", "", nil, errors.New("Right-click the folder and choose Connect via SSH")
	}
	return f.Path, rel, f.ssh, nil
}
func (s *session) remoteFor(name string) *sshProject {
	if s.workspace == nil {
		return s.remote
	}
	if f, _ := s.folderFor(name); f != nil {
		return f.ssh
	}
	return nil
}

func (f *workspaceFolder) shortName() string { return firstText(f.Name, f.key) }
func (f *workspaceFolder) label() string {
	label := f.shortName()
	if f.ssh != nil {
		label += strings.TrimPrefix(f.ssh.title, path.Base(f.ssh.root))
		if f.pending != nil && f.listing == nil {
			label += " · Connecting…"
		}
	}
	if f.failure != "" {
		label += " · " + f.failure
	}
	return label
}

func (s *session) closeWorkspace() {
	if s.workspace == nil {
		return
	}
	for _, f := range s.workspace.folders {
		if f.pending != nil {
			f.cancel()
			<-f.pending
		}
		if f.ssh != nil {
			f.ssh.close()
		}
	}
}

func (a *app) listWorkspace(selected string, refresh bool) {
	clear(a.entries)
	a.entries = a.entries[:0]
	add := func(e entry) {
		if e.name == selected {
			a.treeSelect = len(a.entries)
		}
		a.entries = append(a.entries, e)
	}
	for _, f := range a.workspace.folders {
		add(entry{name: f.key, dir: true})
		if !a.Expanded[f.key] {
			continue
		}
		if f.ssh == nil {
			f.failure = ""
			if err := a.listDirectory(f.Path, f.key, selected, 1); err != nil {
				f.failure = "Unavailable"
			}
			continue
		}
		if !a.WorkspaceSSH[f.Path] {
			f.failure = "Disconnected"
			continue
		}
		if refresh {
			if f.pending != nil {
				f.refresh = true
			} else {
				a.startWorkspaceList(f)
			}
		}
		for _, e := range f.listing {
			if !a.Expanded[filepath.Dir(e.name)] || a.saving != nil && uploading(e) {
				continue
			}
			add(e)
		}
	}
}
func (a *app) startWorkspaceList(f *workspaceFolder) {
	expanded := map[string]bool{}
	for name, open := range a.Expanded {
		if folder, rel := a.folderFor(name); open && folder == f && rel != "." {
			expanded[rel] = true
		}
	}
	reload := f.reload
	f.reload = false
	q := sshRequest{Op: "stats"}
	revisions := make(map[*tab]tabRevision)
	read := make(map[*tab]tabRevision)
	for _, t := range a.Tabs {
		owner, rel := a.folderFor(t.Name)
		if owner != f || t.Untitled || t.doc == nil || t.diff != nil || t.download != nil {
			continue
		}
		q.Files = append(q.Files, filepath.ToSlash(rel))
		revisions[t] = t.revision()
		if reload || !t.dirty() {
			read[t] = tabRevision{rel, t.doc.disk}
		}
	}
	if w := f.ssh.watch; w != nil {
		changes := listRequest(expanded)
		changes.Op, changes.Root, changes.Files = "watch", f.ssh.root, q.Files
		select {
		case <-w.sets:
		default:
		}
		w.sets <- changes
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	done := make(chan workspaceList, 1)
	f.cancel, f.pending, f.refresh = cancel, done, false
	go func() {
		v, err := f.ssh.exchange(ctx, &f.ssh.checks, listRequest(expanded), nil, nil)
		list := v.entries()
		for i := range list {
			list[i].name = filepath.Join(f.key, list[i].name)
			list[i].depth++
		}
		result := workspaceList{reload: reload, entries: list, err: err, revisions: revisions}
		if err == nil && len(q.Files) > 0 {
			v, err = f.ssh.exchange(ctx, &f.ssh.checks, q, nil, nil)
			result.err = err
			if err == nil {
				stat := f.ssh.tabInfo(v)
				result.remote.stat = func(name string) (os.FileInfo, error) {
					_, rel, ok := strings.Cut(name, string(filepath.Separator))
					if !ok {
						return nil, os.ErrInvalid
					}
					return stat(rel)
				}
				result.remote.files = f.ssh.readChanged(ctx, stat, read)
			}
		}
		done <- result
		postWake()
	}()
}
func (a *app) pollWorkspace() {
	changed := false
	tabsChanged := len(a.Tabs) != a.workspace.watchedTabs
	a.workspace.watchedTabs = len(a.Tabs)
	for _, f := range a.workspace.folders {
		if f.ssh == nil || !a.WorkspaceSSH[f.Path] {
			continue
		}
		f.ssh.stopped = false
		if w := f.ssh.watch; w != nil && (tabsChanged || a.saving == nil && w.changed.Swap(false)) {
			if f.pending != nil {
				f.refresh = true
			} else {
				a.startWorkspaceList(f)
			}
		}
		if f.pending == nil {
			if !f.retry.IsZero() && time.Now().After(f.retry) && (a.Expanded[f.key] || f.ssh.watch != nil) {
				a.startWorkspaceList(f)
			}
			continue
		}
		select {
		case v := <-f.pending:
			f.cancel()
			f.pending = nil
			f.retry = time.Time{}
			f.failure = ""
			if v.err != nil {
				f.failure = "Offline"
				f.retry = time.Now().Add(15 * time.Second)
			} else {
				f.listing = v.entries
				if v.remote.stat != nil {
					a.checkTabs(v.remote.stat, func(t *tab) bool {
						before, ok := v.revisions[t]
						if !ok || before != t.revision() {
							return false
						}
						if v.reload && !a.busy(t) && t.download == nil {
							if data, ok := v.remote.files[t]; ok {
								file, err := data.store()
								if err != nil {
									a.notify(iconWarning, err.Error())
									return false
								}
								t.fetched = file
								a.reloadTab(t)
								return false
							}
							if info, err := v.remote.stat(t.Name); err == nil && !sameFile(t.doc.disk, info) {
								t.offline = ""
								return true
							}
						}
						need, _ := a.checkLive(t, &v.remote)
						return need
					}, true)
					a.announce(v.remote.outdated)
				}
			}
			if f.refresh {
				a.startWorkspaceList(f)
			}
			changed = true
		default:
		}
	}
	if changed && a.gitView == nil {
		selected := ""
		if a.treeSelect >= 0 && a.treeSelect < len(a.entries) {
			selected = a.entries[a.treeSelect].name
		}
		a.listWorkspace(selected, false)
		a.treeSelect = min(a.treeSelect, len(a.entries)-1)
		if a.options.Folder != "" {
			a.filterTree(selected)
		}
		if a.naming != nil {
			a.locateNaming()
		}
		a.paint = true
	}
}

func (a *app) activeFolder() *workspaceFolder {
	if f, _ := a.folderFor(a.activeName()); f != nil {
		return f
	}
	return a.workspace.folders[0]
}
func (a *app) canRunIn(f *workspaceFolder) bool {
	if f.ssh != nil {
		if !a.WorkspaceSSH[f.Path] {
			a.message("Connect to the folder first")
			return false
		}
		return !a.blockRestricted()
	}
	if a.restricted() || folderRestricted(f.Path) {
		a.message(restrictedNotice)
		return false
	}
	return true
}
func folderRestricted(path string) bool {
	base, err := localfile.StateHome()
	if err != nil {
		return true
	}
	parent, err := restrictedParent(base, path)
	if err != nil || parent != "" {
		return true
	}
	var flags struct{ Restricted bool }
	data, err := os.ReadFile(filepath.Join(sessionDir(base, path), "session.json"))
	return err != nil && !os.IsNotExist(err) || err == nil && (json.Unmarshal(data, &flags) != nil || flags.Restricted)
}

// A nested workspace folder, or an in-project alias, can reach an already
// open file. Reuse its tab without broadening the root used for writes.
func (s *session) workspaceName(name string) string {
	root, rel, r, err := s.fileTarget(name)
	if err != nil {
		return name
	}
	var info os.FileInfo
	if r == nil {
		resolved, e := resolveProjectPath(root, rel)
		if e != nil {
			return name
		}
		info, _ = os.Stat(resolved)
	}
	for _, t := range s.Tabs {
		if t.diff != nil || t.page != nil || t.Untitled || t.Name == name {
			continue
		}
		if r != nil {
			if s.absolutePath(t.Name) == r.fileURL(rel) {
				return t.Name
			}
		} else if info != nil && t.doc != nil && s.remoteFor(t.Name) == nil && os.SameFile(info, t.doc.disk) {
			return t.Name
		}
	}
	return name
}

func (a *app) watchWorkspace(f *workspaceFolder) {
	r := f.ssh
	r.wait = a.workspaceWait
	if r.watch == nil {
		r.startWatch()
	}
	if f.pending != nil {
		f.refresh = true
	} else {
		a.startWorkspaceList(f)
	}
}
