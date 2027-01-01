package main

import (
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Keep only the bases of the remote documents referenced by the latest
// checkpoint. Draft edits already live in the session log. A revision change
// gets a new immutable blob, so a failed checkpoint can still reopen the old one.
type offlineFiles struct {
	dir   string
	files map[string]cachedBase
}

type cachedBase struct {
	data   *tree
	loaded bool
}

func (s *session) offlinePath(name, rev string) string {
	return filepath.Join(filepath.Dir(s.state), "offline", sessionID(name+"\x00"+rev))
}
func (s *session) offlineFiles() offlineFiles {
	var cache offlineFiles
	if s.remote == nil && s.workspace == nil || s.state == "" {
		return cache
	}
	cache.dir = filepath.Join(filepath.Dir(s.state), "offline")
	cache.files = map[string]cachedBase{}
	for _, t := range s.Tabs {
		if t.Untitled || t.SSHRevision == "" || s.remoteFor(t.Name) == nil {
			continue
		}
		path := s.offlinePath(t.Name, t.SSHRevision)
		cache.files[path] = cachedBase{}
		if t.doc != nil {
			if f, ok := t.doc.disk.(*sshFile); ok && f.rev == t.SSHRevision {
				cache.files[path] = cachedBase{t.doc.saved.fileTree(t.doc.savedBOM), true}
			}
		}
	}
	return cache
}
func (c offlineFiles) store() error {
	if len(c.files) == 0 {
		return nil
	}
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return err
	}
	for path, base := range c.files {
		if !base.loaded {
			continue
		}
		root := base.data
		if info, err := os.Stat(path); err == nil && info.Size() == int64(root.len()) {
			continue
		}
		if err := atomicWrite(path, 0600, root.stream, nil); err != nil {
			return err
		}
	}
	return nil
}
func (c offlineFiles) prune() {
	if c.dir == "" {
		return
	}
	items, _ := os.ReadDir(c.dir)
	for _, item := range items {
		if item.IsDir() || len(item.Name()) != sessionIDLength {
			continue
		}
		path := filepath.Join(c.dir, item.Name())
		if _, keep := c.files[path]; !keep {
			os.Remove(path)
		}
	}
}
func (s *session) restoreOffline() {
	for _, t := range s.Tabs {
		if !t.Untitled && t.SSHRevision != "" && s.remoteFor(t.Name) != nil {
			t.offline = s.offlinePath(t.Name, t.SSHRevision)
		}
	}
}
func (t *tab) cached() bool {
	if t == nil || t.offline == "" {
		return false
	}
	info, err := os.Stat(t.offline)
	return err == nil && info.Mode().IsRegular() && info.Size() == t.Size
}
func (t *tab) loadOffline(r *sshProject, rel string) (*document, error) {
	d, err := loadNamedDocument(t.offline, rel, t.Binary)
	if err != nil {
		return nil, err
	}
	if d.disk.Size() != t.Size {
		d.close()
		return nil, errors.New("Offline copy has changed")
	}
	d.disk = r.file(rel, sshReply{Rev: t.SSHRevision, Size: t.Size, Mtime: t.Stamp})
	t.offline = ""
	return d, nil
}

// A new workspace has its own checkpoint and tab names. Carry over the
// immutable saved base under the new key before publishing draft offsets.
// A later prune in the old window must not strand the new window offline.
func (s *session) copyOfflineTab(next *session, t, target *tab) error {
	if t.Untitled || t.SSHRevision == "" || s.remoteFor(t.Name) == nil {
		return nil
	}
	dest := next.offlinePath(target.Name, t.SSHRevision)
	if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
		return err
	}
	path := s.offlinePath(t.Name, t.SSHRevision)
	if info, err := os.Lstat(path); err == nil && info.Mode().IsRegular() && info.Size() == t.Size {
		if os.Link(path, dest) == nil {
			return nil
		}
		return atomicWrite(dest, 0600, func(w io.Writer) error {
			f, err := os.Open(path)
			if err != nil {
				return err
			}
			defer f.Close()
			_, err = io.CopyN(w, f, t.Size)
			return err
		}, nil)
	}
	if t.doc != nil {
		if f, ok := t.doc.disk.(*sshFile); ok && f.rev == t.SSHRevision {
			return atomicWrite(dest, 0600, t.doc.saved.fileTree(t.doc.savedBOM).stream, nil)
		}
	}
	if t.drafted() {
		return errors.New("Missing offline copy for " + t.Name)
	}
	return nil
}
