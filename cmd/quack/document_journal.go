package main

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// A checkpoint is a complete set of edits in saved-file coordinates. It
// never includes a save request, user file path or undo command.
// Both the file identity and a verified content hash must match to restore it.
type sharedCheckpoint struct {
	Content       string
	Revision      uint64
	Edits         []delta
	BOM, SavedBOM bool
}

type sharedJournal struct {
	dir              string
	mu               sync.Mutex
	pending          map[string]*sharedCheckpoint
	wake, stop, done chan struct{}
	failed           func()
}

func startJournal(dir string, failed func()) *sharedJournal {
	j := &sharedJournal{dir: dir, pending: map[string]*sharedCheckpoint{}, wake: make(chan struct{}, 1), stop: make(chan struct{}), done: make(chan struct{}), failed: failed}
	go j.run()
	return j
}

func (j *sharedJournal) close() { close(j.stop); <-j.done }
func (j *sharedJournal) run() {
	defer close(j.done)
	for {
		select {
		case <-j.wake:
			// Collapse a burst of keystrokes to the latest revision per file.
			select {
			case <-time.After(100 * time.Millisecond):
			case <-j.stop:
				j.flush()
				return
			}
			j.flush()
		case <-j.stop:
			j.flush()
			return
		}
	}
}

func (j *sharedJournal) flush() {
	j.mu.Lock()
	batch := maps.Clone(j.pending)
	j.mu.Unlock()
	for path, d := range batch {
		var err error
		if d == nil {
			err = os.Remove(path)
			if os.IsNotExist(err) {
				err = nil
			}
		} else if err = os.MkdirAll(j.dir, 0700); err == nil {
			err = atomicWrite(path, 0600, func(w io.Writer) error { return json.NewEncoder(w).Encode(d) }, nil)
		}
		j.mu.Lock()
		if j.pending[path] == d {
			delete(j.pending, path)
		}
		j.mu.Unlock()
		if err != nil && j.failed != nil {
			j.failed()
		}
	}
}

func (j *sharedJournal) path(m sharedMessage) string {
	return filepath.Join(j.dir, sessionID(m.Path)+"-"+sessionID(m.Content)+".json")
}
func (m sharedMessage) dirty() bool { return len(m.Edits) != 0 || m.BOM != m.SavedBOM }
func (j *sharedJournal) record(m sharedMessage, remove bool) {
	if j == nil || m.Content == "" {
		return
	}
	var d *sharedCheckpoint
	if !remove {
		d = &sharedCheckpoint{Content: m.Content, Revision: m.Revision, Edits: m.Edits, BOM: m.BOM, SavedBOM: m.SavedBOM}
	}
	path := j.path(m)
	j.mu.Lock()
	j.pending[path] = d
	j.mu.Unlock()
	select {
	case j.wake <- struct{}{}:
	default:
	}
}

// Pending entries take precedence over disk, including a deletion still in
// the writer queue. A surviving window may already be ahead of the journal.
func (j *sharedJournal) restore(m sharedMessage) (sharedMessage, error) {
	if j == nil || m.Content == "" {
		return sharedMessage{}, nil
	}
	path := j.path(m)
	j.mu.Lock()
	d, ok := j.pending[path]
	j.mu.Unlock()
	if !ok {
		data, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			return sharedMessage{}, nil
		}
		if err != nil {
			return sharedMessage{}, err
		}
		if err = json.Unmarshal(data, &d); err != nil {
			return sharedMessage{}, err
		}
	}
	if d == nil {
		return sharedMessage{}, nil
	}
	if d.Content != m.Content || d.SavedBOM != m.SavedBOM || d.Revision == 0 {
		return sharedMessage{}, os.ErrInvalid
	}
	if m.Resume >= d.Revision {
		if !m.dirty() {
			j.record(m, true)
		}
		return sharedMessage{}, nil
	}
	return sharedMessage{Op: "update", Path: m.Path, Base: m.Base, Content: m.Content, Revision: d.Revision, Edits: d.Edits, BOM: d.BOM, SavedBOM: d.SavedBOM}, nil
}

// Hash at attachment and after a save, never per keystroke. Large files
// keep the normal session log and edit context checks.
func sharedContent(d *document, base string) string {
	if d.saved.len() > 8<<20 {
		return ""
	}
	if _, remote := d.disk.(*sshFile); remote {
		return fmt.Sprintf("%t:%x", d.savedBOM, digest(d.saved, 0, d.saved.len()))
	}
	// The ordinary local version already has the saved content digest.
	return base
}
