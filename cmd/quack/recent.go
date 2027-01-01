package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/QuackEditor/Quack/internal/localfile"
)

const recentLimit = 30

type recentProject struct {
	root, name     string
	remote, edited bool
}

// Only parse saved locations here. The welcome screen looks for missing
// folders in the background, since an unresponsive mount can block.
func recentLocation(root string) (recentProject, bool) {
	if strings.HasPrefix(root, "ssh:") {
		r, err := parseSSH(root)
		if err != nil {
			return recentProject{}, false
		}
		return recentProject{root: r.url, name: path.Base(r.root), remote: true}, true
	}
	if !filepath.IsAbs(root) || strings.ContainsRune(root, 0) {
		return recentProject{}, false
	}
	root = filepath.Clean(root)
	return recentProject{root: root, name: strings.TrimSuffix(filepath.Base(root), workspaceExt)}, true
}

func readRecent(dir string) ([]recentProject, error) {
	data, err := os.ReadFile(filepath.Join(dir, "recent.json"))
	if os.IsNotExist(err) && filepath.Base(dir) == "quack" {
		data, err = os.ReadFile(filepath.Join(filepath.Dir(dir), "qe", "recent.json"))
	}
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var roots []string
	if err = json.Unmarshal(data, &roots); err != nil {
		return nil, err
	}
	var projects []recentProject
	seen := make(map[string]bool)
	for _, root := range roots {
		if item, valid := recentLocation(root); valid && !seen[item.root] {
			seen[item.root] = true
			projects = append(projects, item)
			if len(projects) == recentLimit {
				break
			}
		}
	}
	return projects, nil
}

const hiddenFile = "recent-hidden.json"

// Projects with drafts that were removed from the list. A damaged file only
// brings them back.
func readHidden(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, hiddenFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var roots []string
	if json.Unmarshal(data, &roots) != nil {
		return nil, nil
	}
	return roots, nil
}

func loadRecent() ([]recentProject, error) {
	base, err := localfile.StateHome()
	if err != nil {
		return nil, err
	}
	projects, err := readRecent(filepath.Join(base, "quack"))
	hidden, _ := readHidden(filepath.Join(base, "quack"))
	known := make(map[string]int, len(projects))
	for i, p := range projects {
		known[sessionID(p.root)] = i
	}
	// Also check previous session directories. Only inspect local checkpoints, even
	// when the actual project is remote, unmounted or open in another window.
	for _, name := range stateNames {
		dir := filepath.Join(base, name)
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			if !entry.IsDir() || len(entry.Name()) != sessionIDLength {
				continue
			}
			i, recent := known[entry.Name()]
			var root string
			if recent {
				root = projects[i].root
			}
			folder := filepath.Join(dir, entry.Name())
			draft := readDraftRoot(filepath.Join(folder, "session.json"), root)
			if draft == "" || sessionDir(base, draft) != folder {
				continue
			}
			if recent && root == draft {
				projects[i].edited = true
			} else if item, ok := recentLocation(draft); ok && item.root == draft && !slices.Contains(hidden, draft) {
				item.edited = true
				projects = append(projects, item)
			}
		}
	}
	// Only read labels from private local state. A portable workspace
	// file can live on an unavailable mount.
	for i, p := range projects {
		if strings.HasSuffix(p.root, workspaceExt) {
			path := filepath.Join(sessionDir(base, p.root), "workspace-name")
			if b, err := os.ReadFile(path); err == nil && len(b) > 0 && len(b) <= 4096 && !strings.ContainsAny(string(b), "\n\r\x00") {
				projects[i].name = string(b)
			}
		}
	}
	return projects, err
}

func readDraftRoot(path, knownRoot string) string {
	f, err := openShared(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	d := json.NewDecoder(f)
	if start, _ := d.Token(); start != json.Delim('{') {
		return ""
	}
	if key, _ := d.Token(); key == "DraftRoot" {
		var root string
		if d.Decode(&root) == nil {
			return root
		}
		return ""
	}
	// Legacy checkpoints have no root. Use the recent list to identify
	// them and skip decoding the actual edit payloads.
	if knownRoot == "" {
		return ""
	}
	var old struct {
		Tabs []struct{ Edits, Conflicts []struct{} }
	}
	if _, err := f.Seek(0, io.SeekStart); err == nil && json.NewDecoder(f).Decode(&old) == nil {
		for _, tab := range old.Tabs {
			if len(tab.Edits)+len(tab.Conflicts) != 0 {
				return knownRoot
			}
		}
	}
	return ""
}

// Report whether a local folder is gone. Other errors, such as denied access
// or a failing disk, say nothing about that.
func folderMissing(root string) bool {
	info, err := os.Stat(root)
	if err != nil {
		return errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
	}
	return !info.IsDir() && !(info.Mode().IsRegular() && strings.HasSuffix(root, workspaceExt))
}

func rememberProject(root string) error {
	project, ok := recentLocation(root)
	if !ok {
		return os.ErrInvalid
	}
	return updateRecent(func(list []recentProject, hidden []string) ([]recentProject, []string) {
		hidden = slices.DeleteFunc(hidden, func(root string) bool { return root == project.root })
		list = slices.DeleteFunc(list, func(p recentProject) bool { return p.root == project.root })
		list = slices.Insert(list, 0, project)
		return list[:min(len(list), recentLimit)], hidden
	})
}

// Remove a project from the list, not from disk. Drafts normally keep a
// project listed, so hide those until the folder is opened again.
func forgetProject(p recentProject) error {
	return updateRecent(func(list []recentProject, hidden []string) ([]recentProject, []string) {
		list = slices.DeleteFunc(list, func(q recentProject) bool { return q.root == p.root })
		if p.edited && !slices.Contains(hidden, p.root) {
			hidden = append(hidden, p.root)
		}
		return list, hidden
	})
}

// Drop folders that are still missing. Their drafts, if any, stay on disk.
func forgetMissing(roots []string) error {
	gone := make(map[string]bool, len(roots))
	for _, root := range roots {
		gone[root] = folderMissing(root)
	}
	return updateRecent(func(list []recentProject, hidden []string) ([]recentProject, []string) {
		return slices.DeleteFunc(list, func(p recentProject) bool { return gone[p.root] }), hidden
	})
}

// Keep the shared list independent of each project's lock and draft log.
// Another window can finish starting at the same time.
func updateRecent(change func([]recentProject, []string) ([]recentProject, []string)) error {
	return withRecentLock("recent.lock", func(dir string) error {
		return changeRecent(dir, change)
	})
}

func withRecentLock(name string, update func(string) error) error {
	base, err := localfile.StateHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "quack")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	for i := 0; ; i++ {
		if err = lockSession(f); err == nil {
			break
		}
		if i >= 40 {
			return err
		}
		time.Sleep(5 * time.Millisecond)
	}
	return update(dir)
}

func changeRecent(dir string, change func([]recentProject, []string) ([]recentProject, []string)) error {
	list, err := readRecent(dir)
	// A damaged index can be rebuilt on the next open. Leave it alone
	// on filesystem errors, which may only be temporary.
	var syntax *json.SyntaxError
	var shape *json.UnmarshalTypeError
	if err != nil && !errors.As(err, &syntax) && !errors.As(err, &shape) {
		return err
	}
	hidden, err := readHidden(dir)
	if err != nil {
		return err
	}
	before, hiddenBefore := slices.Clone(list), slices.Clone(hidden)
	list, hidden = change(list, hidden)
	save := func(name string, roots []string) error {
		return atomicWrite(filepath.Join(dir, name), 0600, func(w io.Writer) error { return json.NewEncoder(w).Encode(roots) }, nil)
	}
	if !slices.Equal(hiddenBefore, hidden) {
		if err = save(hiddenFile, hidden); err != nil {
			return err
		}
	}
	if slices.Equal(before, list) {
		return nil
	}
	roots := make([]string, len(list))
	for i, item := range list {
		roots[i] = item.root
	}
	return save("recent.json", roots)
}
