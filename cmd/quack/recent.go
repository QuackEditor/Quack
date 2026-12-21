package main

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

const recentLimit = 30

type recentProject struct {
	root, name     string
	remote, edited bool
}

// Only parse saved locations here. Opening the welcome screen never probes
// the network or touches a potentially unmounted project directory.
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
	return recentProject{root: root, name: filepath.Base(root)}, true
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

func loadRecent() ([]recentProject, error) {
	base, err := stateHome()
	if err != nil {
		return nil, err
	}
	projects, err := readRecent(filepath.Join(base, "quack"))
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
			} else if item, ok := recentLocation(draft); ok && item.root == draft {
				item.edited = true
				projects = append(projects, item)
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

// Keep the shared list independent of each project's lock and draft log.
// Another window can finish starting at the same time.
func rememberProject(root string) error {
	project, ok := recentLocation(root)
	if !ok {
		return os.ErrInvalid
	}
	base, err := stateHome()
	if err != nil {
		return err
	}
	dir := filepath.Join(base, "quack")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dir, "recent.lock"), os.O_CREATE|os.O_RDWR, 0600)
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
	list, err := readRecent(dir)
	// A damaged index can be rebuilt on the next open. Leave it alone
	// on filesystem errors, which may only be temporary.
	var syntax *json.SyntaxError
	var shape *json.UnmarshalTypeError
	if err != nil && !errors.As(err, &syntax) && !errors.As(err, &shape) {
		return err
	}
	if len(list) > 0 && list[0].root == project.root {
		return nil
	}
	roots := []string{project.root}
	for _, item := range list {
		if item.root != project.root {
			roots = append(roots, item.root)
		}
		if len(roots) == recentLimit {
			break
		}
	}
	return atomicWrite(filepath.Join(dir, "recent.json"), 0600, func(w io.Writer) error { return json.NewEncoder(w).Encode(roots) }, nil)
}
