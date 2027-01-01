package main

import (
	"context"
	"encoding/gob"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const shareHandshake = "\x01share-documents"

type windowFolders struct {
	Path  string
	Roots []string
}

func (s *session) sharedRoots() []string {
	if s.workspace == nil {
		return []string{s.root}
	}
	var roots []string
	for _, f := range s.workspace.folders {
		if f.ssh == nil || s.WorkspaceSSH[f.Path] {
			roots = append(roots, f.Path)
		}
	}
	return roots
}
func sharedWithin(name, root string) bool {
	if strings.HasPrefix(root, "ssh:") {
		return name == root || strings.HasPrefix(name, strings.TrimSuffix(root, "/")+"/")
	}
	rel, err := filepath.Rel(root, name)
	return err == nil && filepath.IsLocal(rel)
}
func overlaps(a, b []string) bool {
	for _, first := range a {
		for _, second := range b {
			if sharedWithin(first, second) || sharedWithin(second, first) {
				return true
			}
		}
	}
	return false
}

// Only the newly registered window performs discovery. Ordinary one-window
// use has no daemon, watcher, network activity or periodic polling.
func (s *session) announceFolders(path string) func() {
	dir, err := hubDirectory()
	if err != nil {
		return func() {}
	}
	filename := filepath.Join(dir, strconv.Itoa(os.Getpid())+".json")
	own := windowFolders{path, s.sharedRoots()}
	data, err := json.Marshal(own)
	if err != nil || os.WriteFile(filename, data, 0600) != nil {
		return func() {}
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		files, _ := os.ReadDir(dir)
		for _, item := range files {
			if ctx.Err() != nil {
				return
			}
			if !strings.HasSuffix(item.Name(), ".json") || item.Name() == filepath.Base(filename) {
				continue
			}
			other := filepath.Join(dir, item.Name())
			b, err := os.ReadFile(other)
			var v windowFolders
			if err != nil || json.Unmarshal(b, &v) != nil || !overlaps(v.Roots, own.Roots) {
				continue
			}
			if projectInUse(v.Path).raise(ctx, shareHandshake) == nil {
				s.signalShare()
			}
		}
	}()
	return func() { cancel(); <-done; os.Remove(filename) }
}
func (s *session) signalShare() {
	select {
	case s.shareStart <- struct{}{}:
		postWake()
	default:
	}
}

type sharedView struct {
	tab              *tab
	root, saved      *tree
	rev              uint64
	base             string
	bom              bool
	pending, blocked bool
}
type sharedSession struct {
	cancel context.CancelFunc
	done   chan struct{}
	tx, rx chan sharedMessage
	views  map[string]*sharedView
}

func newSharedSession(connect func(context.Context) (net.Conn, error)) *sharedSession {
	ctx, cancel := context.WithCancel(context.Background())
	c := &sharedSession{cancel: cancel, done: make(chan struct{}), tx: make(chan sharedMessage, 128), rx: make(chan sharedMessage, 128), views: map[string]*sharedView{}}
	go func() {
		defer close(c.done)
		defer postWake()
		conn, err := connect(ctx)
		if err != nil {
			return
		}
		defer conn.Close()
		stop := context.AfterFunc(ctx, func() { conn.Close() })
		defer stop()
		var wg sync.WaitGroup
		wg.Go(func() {
			encode := gob.NewEncoder(conn)
			for {
				select {
				case m := <-c.tx:
					conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
					if encode.Encode(m) != nil {
						conn.Close()
						return
					}
				case <-ctx.Done():
					return
				}
			}
		})
		defer wg.Wait()
		defer cancel()
		decode := gob.NewDecoder(conn)
		for {
			var m sharedMessage
			if decode.Decode(&m) != nil {
				return
			}
			select {
			case c.rx <- m:
				postWake()
			case <-ctx.Done():
				return
			}
		}
	}()
	return c
}
func (c *sharedSession) stop() { c.cancel(); <-c.done }
func (c *sharedSession) send(m sharedMessage) bool {
	select {
	case c.tx <- m:
		return true
	default:
		return false
	}
}
func sharedBase(d *document) string {
	if f, ok := d.disk.(*sshFile); ok {
		return f.rev
	}
	return fmt.Sprintf("%d:%d", d.disk.Size(), d.disk.ModTime().UnixNano())
}

func (a *app) pollShared() {
	if a.shared == nil {
		select {
		case <-a.shareStart:
			a.shared = newSharedSession(dialDocumentHub)
		default:
			return
		}
	}
	c := a.shared
	select {
	case <-c.done:
		a.shared = nil
		a.notify(iconWarning, "Shared session disconnected · local drafts kept")
		return
	default:
	}
	for len(c.rx) > 0 {
		a.receiveShared(<-c.rx)
	}
	for path, v := range c.views {
		if v.tab.doc == nil || v.tab.doc.sharedPath != path || !slices.Contains(a.Tabs, v.tab) {
			if c.send(sharedMessage{Op: "close", Path: path}) {
				delete(c.views, path)
			}
		}
	}
	for _, t := range a.Tabs {
		d := t.doc
		if d == nil || d.readOnly || d.binary() || t.diff != nil || t.Untitled || d.src != nil && d.src.ready != nil || len(d.conflict) > 0 {
			continue
		}
		if d.sharedPath == "" {
			d.sharedPath = a.absolutePath(t.Name)
		}
		path := d.sharedPath
		if path == "" {
			continue
		}
		v := c.views[path]
		op := "edit"
		if v == nil {
			op = "open"
			v = &sharedView{tab: t}
		} else {
			if v.blocked || v.pending || v.tab != t {
				continue
			}
			if v.saved != d.saved {
				op = "saved"
			} else if v.root == d.root && v.bom == d.bom {
				continue
			}
		}
		base := sharedBase(d)
		if !c.send(sharedMessage{Op: op, Path: path, Base: base, Revision: v.rev, Edits: diff(d.saved, d.root), BOM: d.bom, Group: len(d.undo), History: d.sharedHistory}) {
			return
		}
		v.root, v.saved, v.base, v.bom, v.pending = d.root, d.saved, base, d.bom, true
		c.views[path] = v
	}
}

func (a *app) receiveShared(m sharedMessage) {
	v := a.shared.views[m.Path]
	if v == nil || v.tab.doc == nil || !slices.Contains(a.Tabs, v.tab) {
		return
	}
	t := v.tab
	d := t.doc
	if m.Op == "save" {
		if v.rev == m.Revision && !v.pending && !v.blocked && t.dirty() && !a.busy(t) {
			a.queueSave(t, nil, true)
		}
		return
	}
	if m.Op == "ack" {
		v.rev, v.pending = m.Revision, false
		return
	}
	if v.blocked {
		return
	}
	conflict := func() {
		v.blocked = true
		a.notify(iconWarning, "Divergent drafts · both kept · "+t.Name)
	}
	if m.Op == "conflict" {
		conflict()
		return
	}
	if m.Revision <= v.rev {
		return
	}
	if m.Op == "saved" && v.base != m.Base {
		if a.busy(t) || v.root != d.root || v.pending {
			conflict()
			return
		}
		next := &tab{Name: t.Name}
		if a.loadTab(next) != nil {
			conflict()
			return
		}
		if sharedBase(next.doc) != m.Base {
			next.doc.close()
			conflict()
			return
		}
		next.doc.carets = slices.Clone(d.carets)
		next.doc.row, next.doc.col = d.row, d.col
		next.doc.parked = d.parked
		next.doc.sharedPath = m.Path
		t.doc = next.doc
		d.close()
		d = t.doc
	} else if v.base != m.Base {
		conflict()
		return
	}
	merged := d.root != v.root || d.saved != v.saved
	if merged {
		edits, ok := combineDrafts(m.Edits, diff(d.saved, d.root))
		if !ok {
			conflict()
			return
		}
		m.Edits = edits
		v.root = nil
	}
	if !d.acceptShared(m) {
		conflict()
		return
	}

	v.pending = false
	v.rev, v.base, v.bom, v.saved, v.root = m.Revision, m.Base, d.bom, d.saved, d.root
	if merged {
		v.root, v.bom = nil, !d.bom
	}
	if t == a.current() {
		a.bindEditor()
	}
	a.checkpointSoon()
	a.paint = true
}
func (d *document) acceptShared(m sharedMessage) bool {
	next := d.saved
	end := next.len()
	for i := len(m.Edits) - 1; i >= 0; i-- {
		e := m.Edits[i]
		if e.At < 0 || e.Remove < 0 || e.At > end || e.Remove > end-e.At || !e.matches(d.saved, e.At) {
			return false
		}
		next = next.replace(e.At, e.At+e.Remove, string(e.Add))
		end = e.At
	}
	if m.History != 0 {
		steps := d.undo
		if m.History > 0 {
			steps = d.redo
		}
		if len(steps) > 0 && len(diff(steps[len(steps)-1].root, next)) == 0 {
			carets := slices.Clone(d.carets)
			d.history(m.History > 0)
			d.carets = carets
			next = d.root
		}
	}
	if len(diff(d.root, next)) > 0 {
		if !m.Continue || len(d.undo) == 0 {
			d.undo = append(d.undo, d.snapshot())
		}
		d.redo = nil
		var edits []viewEdit
		compare(d.root, next, func(a, x, b, y int, _ []byte) bool { edits = append(edits, viewEdit{a, x, y}); return true })
		d.shiftViews(d.root, next, edits)
		d.root = next
		d.changed()
	}
	d.bom = m.BOM
	d.lastType = time.Time{}
	for i, c := range d.carets {
		d.carets[i] = cursor{d.boundary(clamp(c.Anchor, 0, d.root.len())), d.boundary(clamp(c.Head, 0, d.root.len()))}
	}
	return true
}
