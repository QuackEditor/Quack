package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// The session path is only used to locate the state home. Even projects
// still using a legacy session directory share one Timeline store.
func (s *session) timelineFiles() string {
	if s.state == "" {
		return ""
	}
	dir := filepath.Dir(filepath.Dir(s.state))
	for _, old := range stateNames[1:] {
		if filepath.Base(dir) == old {
			dir = filepath.Join(filepath.Dir(dir), stateNames[0])
			break
		}
	}
	return filepath.Join(dir, "timeline", "files")
}

func (s *session) timelineDir(name string) string {
	files, full := s.timelineFiles(), s.absolutePath(name)
	if files == "" || full == "" {
		return ""
	}
	return filepath.Join(files, sessionID(full))
}

// Convert stored absolute names back to folder-relative names only within
// this root. An SSH URL includes the user, host and port in its identity.
func timelineRelative(root, full string) string {
	if strings.HasPrefix(root, "ssh://") {
		raw, ok := strings.CutPrefix(full, strings.TrimSuffix(root, "/")+"/")
		if !ok {
			return ""
		}
		name, err := url.PathUnescape(raw)
		rel := filepath.FromSlash(name)
		if err != nil || !recoveryPath(rel) || (&sshProject{url: root}).fileURL(rel) != full {
			return ""
		}
		return rel
	}
	rel, err := filepath.Rel(root, full)
	if err != nil || !recoveryPath(rel) || filepath.Join(root, rel) != full {
		return ""
	}
	return rel
}

func timelineFull(root, name string) string {
	if strings.HasPrefix(root, "ssh://") {
		return (&sshProject{url: root}).fileURL(name)
	}
	return filepath.Join(root, name)
}

// A save, a rename and a legacy import can come from different windows.
// Only workers acquire this lock. OS locks are released on process exit.
func lockTimeline(files string) (*os.File, error) {
	if err := os.MkdirAll(files, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(files, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	for until := time.Now().Add(10 * time.Second); ; {
		if err := lockSession(f); err == nil {
			return f, nil
		} else if time.Now().After(until) {
			f.Close()
			return nil, err
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func writeTimelinePath(dir, full string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	meta := filepath.Join(dir, "path")
	if b, err := os.ReadFile(meta); err == nil {
		if string(b) != full {
			return errors.New("Timeline path mismatch")
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return atomicWrite(meta, 0600, func(w io.Writer) error {
		_, err := io.WriteString(w, full)
		return err
	}, nil)
}

// Earlier versions hashed the project root and the relative name separately.
// Check possible roots of this exact file without walking the filesystem.
func timelineParents(full string, visit func(string) error) error {
	if strings.HasPrefix(full, "ssh://") {
		u, err := url.Parse(full)
		if err != nil {
			return err
		}
		for path.IsAbs(u.Path) && u.Path != "/" {
			u.Path, u.RawPath = path.Dir(u.Path), ""
			if err := visit(u.String()); err != nil {
				return err
			}
		}
		return nil
	}
	for parent := filepath.Dir(full); parent != full; parent = filepath.Dir(full) {
		if err := visit(parent); err != nil {
			return err
		}
		full = parent
	}
	return nil
}

func legacyTimelines(files, root string, visit func(string) error) error {
	base := filepath.Dir(filepath.Dir(files))
	for _, app := range stateNames {
		dir := base
		if app != stateNames[0] {
			if filepath.Base(base) != stateNames[0] {
				continue
			}
			dir = filepath.Join(filepath.Dir(base), app)
		}
		if err := visit(filepath.Join(dir, "timeline", sessionID(root))); err != nil {
			return err
		}
	}
	return nil
}

func importTimeline(files, full string) error {
	return timelineParents(full, func(root string) error {
		rel := timelineRelative(root, full)
		if rel == "" {
			return nil
		}
		return legacyTimelines(files, root, func(dir string) error {
			return mergeTimeline(filepath.Join(dir, sessionID(rel)), files, full)
		})
	})
}

// Preserve the timestamps used by saved selections. Never overwrite a
// snapshot when two older project histories converge at the same path.
func mergeTimeline(src, files, full string) error {
	entries, err := timelineEntries(src, true)
	if err != nil || len(entries) == 0 {
		return err
	}
	dst := filepath.Join(files, sessionID(full))
	if err := writeTimelinePath(dst, full); err != nil {
		return err
	}
	current, err := timelineEntries(dst, true)
	if err != nil {
		return err
	}
	used := make(map[int64]bool, len(current))
	for _, v := range current {
		used[v.when] = true
	}
	var last int64
	for _, v := range entries {
		// Selection IDs depend on the timestamp, even for saves with
		// different line counts. Keep both versions on a collision.
		last = max(last+1, v.when)
		for used[last] {
			last++
		}
		name := filepath.Base(v.path)
		if last != v.when {
			name = fmt.Sprintf("%019d%s", last, name[strings.IndexAny(name, "_."):])
		}
		if err := renameExclusive(v.path, filepath.Join(dst, name)); err != nil {
			return err
		}
	}
	os.Remove(filepath.Join(src, "path"))
	os.Remove(src)
	return nil
}

// Visit only metadata, never file contents or the project tree. Resolve
// old root hashes from the open folder, its ancestors and recent projects.
func visitTimelines(ctx context.Context, files, root, folder string, visit func(full, rel string) error) (bool, error) {
	legacy := false
	scope := timelineFull(root, folder)
	roots := map[string]bool{scope: true}
	if err := timelineParents(scope, func(parent string) error { roots[parent] = true; return nil }); err != nil {
		return false, err
	}
	recent, _ := readRecent(filepath.Dir(filepath.Dir(files)))
	for _, p := range recent {
		if timelineRelative(scope, p.root) != "" {
			roots[p.root] = true
		}
	}
	scan := func(dir, oldRoot string) error {
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return err
			}
			if !e.IsDir() || len(e.Name()) != sessionIDLength {
				continue
			}
			src := filepath.Join(dir, e.Name())
			data, err := os.ReadFile(filepath.Join(src, "path"))
			if os.IsNotExist(err) && (oldRoot == root || oldRoot == "") {
				legacy = true
			}
			if err != nil || sessionID(string(data)) != e.Name() {
				continue
			}
			full := string(data)
			if oldRoot != "" {
				if !recoveryPath(full) {
					continue
				}
				full = timelineFull(oldRoot, full)
			}
			rel := timelineRelative(root, full)
			if rel == "" || folder != "" && !withinEntry(rel, folder) {
				continue
			}
			if oldRoot != "" {
				if err := mergeTimeline(src, files, full); err != nil {
					return err
				}
			} else if err := visit(full, rel); err != nil {
				return err
			}
		}
		return nil
	}
	for old := range roots {
		if err := legacyTimelines(files, old, func(dir string) error { return scan(dir, old) }); err != nil {
			return false, err
		}
	}
	err := scan(files, "")
	return legacy, err
}
