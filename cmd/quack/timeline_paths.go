package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func (s *session) timelineFiles() string {
	if s.state == "" {
		return ""
	}
	dir := filepath.Dir(filepath.Dir(s.state))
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

// Saves and renames can come from different windows.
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

// Preserve the timestamps used by saved selections. Never overwrite a
// snapshot when a rename combines two file histories.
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

// Visit only metadata, never file contents or the project tree.
func visitTimelines(ctx context.Context, files, root, folder string, visit func(full, rel string) error) error {
	entries, err := os.ReadDir(files)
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
		src := filepath.Join(files, e.Name())
		data, err := os.ReadFile(filepath.Join(src, "path"))
		if err != nil || sessionID(string(data)) != e.Name() {
			continue
		}
		full := string(data)
		rel := timelineRelative(root, full)
		if rel == "" || folder != "" && !withinEntry(rel, folder) {
			continue
		}
		if err := visit(full, rel); err != nil {
			return err
		}
	}
	return nil
}
