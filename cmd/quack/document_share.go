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
	doc                       *document
	owners                    int
	tab                       *tab
	root, saved               *tree
	rev                       uint64
	base                      string
	bom                       bool
	pending, blocked, present bool
}
type sharedSession struct {
	cancel          context.CancelFunc
	done, connected chan struct{}
	tx, rx          chan sharedMessage
	views           map[string]*sharedView
	resume          map[string]*sharedView
	departed        chan struct{}
}

func newSharedSession(connect func(context.Context) (net.Conn, error)) *sharedSession {
	ctx, cancel := context.WithCancel(context.Background())
	c := &sharedSession{cancel: cancel, done: make(chan struct{}), departed: make(chan struct{}), connected: make(chan struct{}), tx: make(chan sharedMessage, 128), rx: make(chan sharedMessage, 128), views: map[string]*sharedView{}}
	go func() {
		defer close(c.done)
		defer postWake()
		conn, err := connect(ctx)
		if err != nil {
			return
		}
		close(c.connected)
		postWake()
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
					if m.Op == "depart" {
						close(c.departed)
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
func (c *sharedSession) stop() {
	if c.send(sharedMessage{Op: "depart"}) {
		select {
		case <-c.departed:
		case <-c.done:
		case <-time.After(150 * time.Millisecond):
		}
	}
	c.cancel()
	<-c.done
}
func (c *sharedSession) send(m sharedMessage) bool {
	select {
	case c.tx <- m:
		return true
	default:
		return false
	}
}

// The encoder runs after the UI may have closed a mapped source.
func sharedEdits(saved, root *tree) []delta {
	edits := diff(saved, root)
	for i := range edits {
		e := &edits[i]
		e.Before, e.Old, e.After = slices.Clone(e.Before), slices.Clone(e.Old), slices.Clone(e.After)
		e.Add = slices.Clone(e.Add)
	}
	return edits
}

func sharedBase(d *document) string {
	return sharedVersion(d.disk, d.saved, d.savedBOM)
}
func sharedVersion(disk os.FileInfo, saved *tree, bom bool) string {
	if f, ok := disk.(*sshFile); ok {
		return f.rev
	}
	v := fmt.Sprintf("%d:%d", disk.Size(), disk.ModTime().UnixNano())
	// Hash ordinary files once at attach or save. Never scan a giant mapped
	// file on the UI thread, or reread it on each edit.
	if saved.len() <= 8<<20 {
		v += fmt.Sprintf(":%t:%x", bom, digest(saved, 0, saved.len()))
	}
	return v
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
		a.shared = newSharedSession(func(ctx context.Context) (net.Conn, error) {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Second):
				return dialDocumentHub(ctx)
			}
		})
		a.shared.resume = c.views
		for path, v := range c.resume {
			a.shared.resume[path] = v
		}
		a.notify(iconWarning, "Shared session reconnecting · local drafts kept")
		return
	default:
	}
	if len(c.resume) > 0 {
		select {
		case <-c.connected:
		default:
			return
		}
		for path, v := range c.resume {
			if v.tab.doc != v.doc || !slices.Contains(a.Tabs, v.tab) {
				delete(c.resume, path)
			}
		}
	}
	for len(c.rx) > 0 {
		a.receiveShared(<-c.rx)
	}
	for _, v := range c.views {
		v.present = false
	}
	for _, t := range a.Tabs {
		if t.doc != nil {
			if v := c.views[t.doc.sharedPath]; v != nil && v.tab == t && v.doc == t.doc {
				v.present = true
			}
		}
	}
	for path, v := range c.views {
		if !v.present {
			if c.send(sharedMessage{Op: "close", Path: path}) {
				delete(c.views, path)
				delete(c.resume, path)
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
			v = &sharedView{tab: t, doc: d}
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
		base := v.base
		if op != "edit" {
			base = sharedBase(d)
		}
		m := sharedMessage{Op: op, Path: path, Base: base, Revision: v.rev, Edits: sharedEdits(d.saved, d.root), BOM: d.bom, SavedBOM: d.savedBOM, Group: len(d.undo), History: d.sharedHistory}
		if op != "edit" {
			m.Content = sharedContent(d, base)
		}
		if op == "open" {
			if last := c.resume[path]; last != nil && last.doc == d && last.base == base {
				m.Resume = last.rev
				m.Stable = !last.pending && last.root == d.root && last.bom == d.bom
			}
		}
		if op == "saved" {
			m.Prior, m.Written = v.base, sharedEdits(v.saved, d.saved)
			m.Size, m.Mtime = d.disk.Size(), d.disk.ModTime().UnixNano()
		}
		if !c.send(m) {
			return
		}
		v.root, v.saved, v.base, v.bom, v.pending = d.root, d.saved, base, d.bom, true
		c.views[path] = v
	}
}

func (a *app) receiveShared(m sharedMessage) {
	v := a.shared.views[m.Path]
	if v == nil || v.tab.doc == nil || v.doc != v.tab.doc || !slices.Contains(a.Tabs, v.tab) {
		return
	}
	t := v.tab
	d := t.doc
	if m.Op == "journal-error" {
		a.notify(iconWarning, "Could not checkpoint the shared draft · "+t.Name)
		return
	}
	if m.Op == "owners" {
		v.owners = m.Owners
		a.paint = true
		return
	}
	if m.Op == "save" {
		if v.rev == m.Revision && !v.pending && !v.blocked && t.dirty() && !a.busy(t) {
			a.queueSave(t, nil, saveNormal)
		}
		return
	}
	if m.Op == "ack" {
		delete(a.shared.resume, m.Path)
		v.rev, v.pending = m.Revision, false
		return
	}
	if v.blocked {
		return
	}
	conflict := func() {
		// Only interpret offsets when both peers verified the same base.
		// Keep our version in undo and its divergent edits in the existing
		// recovery panel. Never overwrite the shared draft during review.
		if m.Base != "" && m.Base == v.base && m.Revision >= v.rev && v.saved == d.saved && !a.busy(t) && len(d.conflict) == 0 {
			mine := d.root
			if d.acceptShared(m) {
				d.conflict = diff(d.root, mine)
				v.pending = false
				v.root, v.bom, v.rev = d.root, d.bom, m.Revision
				if t == a.current() {
					a.bindEditor()
				}
				a.checkpointSoon()
				a.paint = true
				if len(d.conflict) > 0 {
					a.notify(iconWarning, "Divergent draft · Ctrl+Shift+R to review · "+t.Name)
				}
				return
			}
		}
		v.blocked = true
		a.notify(iconWarning, "Divergent drafts · both kept · "+t.Name)
	}
	if m.Op == "conflict" {
		delete(a.shared.resume, m.Path)
		conflict()
		return
	}
	// An in-flight edit is based on the old revision. The hub will send
	// either a merged reply or a conflict once it sees that revision.
	if v.pending && !m.Reply {
		return
	}
	if m.Revision <= v.rev {
		return
	}
	merged := d.root != v.root || d.saved != v.saved
	if m.Op == "saved" && v.base != m.Base {
		if a.busy(t) || merged || v.base != m.Prior {
			conflict()
			return
		}
		// Keep the receiver's backing store and undo stack alive. A save
		// changes the disk baseline, not the identity of the editor.
		saved, ok := applyShared(d.saved, m.Written)
		if !ok {
			conflict()
			return
		}
		var disk os.FileInfo
		if f, ok := d.disk.(*sshFile); ok {
			disk = &sshFile{project: f.project, name: f.name, rev: m.Base, size: m.Size, mtime: m.Mtime}
		} else {
			var err error
			disk, err = os.Stat(d.path)
			if err != nil || sharedVersion(disk, saved, m.SavedBOM) != m.Base {
				conflict()
				return
			}
		}
		if len(diff(saved, d.root)) == 0 {
			saved = d.root
		}
		d.disk, d.saved, d.savedBOM = disk, saved, m.SavedBOM
		t.logged = nil
		if h := a.history; h != nil && h.file == t.Name {
			h.localRefresh = true
		}
	} else if v.base != m.Base {
		conflict()
		return
	}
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

	delete(a.shared.resume, m.Path)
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
func applyShared(saved *tree, edits []delta) (*tree, bool) {
	next := saved
	end := next.len()
	for i := len(edits) - 1; i >= 0; i-- {
		e := edits[i]
		if e.At < 0 || e.Remove < 0 || e.At > end || e.Remove > end-e.At || !e.matches(saved, e.At) {
			return nil, false
		}
		next = next.replace(e.At, e.At+e.Remove, string(e.Add))
		end = e.At
	}
	return next, true
}
func (d *document) acceptShared(m sharedMessage) bool {
	next, ok := applyShared(d.saved, m.Edits)
	if !ok {
		return false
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
	if len(m.Edits) == 0 {
		d.root = d.saved
	}
	d.bom = m.BOM
	d.lastType = time.Time{}
	for i, c := range d.carets {
		d.carets[i] = cursor{d.boundary(clamp(c.Anchor, 0, d.root.len())), d.boundary(clamp(c.Head, 0, d.root.len()))}
	}
	return true
}

// A process lock covers the full compare, publish and Timeline update even
// if two windows request Save at the same time or the broker restarts.
func (item *saveItem) writeShared() error {
	if path := item.snapshot.sharedPath; path != "" {
		dir, err := hubDirectory()
		if err != nil {
			return err
		}
		lock, err := os.OpenFile(filepath.Join(dir, sessionID(path)+".write"), os.O_CREATE|os.O_RDWR, 0600)
		if err != nil {
			return err
		}
		defer lock.Close()
		if lockSession(lock) != nil {
			return fmt.Errorf("Another window is saving this document")
		}
	}
	return item.capture.save(&item.snapshot, item.snapshot.save, true)
}

func (a *app) sharedClose() bool {
	if a.dialog != "close" || a.shared == nil || a.current() == nil || a.current().doc == nil {
		return false
	}
	v := a.shared.views[a.current().doc.sharedPath]
	return v != nil && !v.blocked && v.owners > 1 && len(a.current().doc.conflict) == 0
}
