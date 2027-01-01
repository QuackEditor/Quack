package main

import (
	"context"
	"encoding/gob"
	"errors"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/QuackEditor/Quack/internal/localfile"
)

// The broker never opens a user's files. It orders changes to shared drafts
// and asks the owning window to perform saves through its normal save path.
type sharedMessage struct {
	Owners                    int
	Content                   string
	Resume                    uint64
	Stable                    bool
	Op, Path, Base            string
	Revision                  uint64
	Edits                     []delta
	BOM                       bool
	Roots                     []string
	Group, History            int
	Continue, Reply, SavedBOM bool
	Prior                     string
	Written                   []delta
	Size, Mtime               int64
}
type sharedPeer struct {
	queue chan sharedMessage
	conn  net.Conn
}
type hubDocument struct {
	current sharedMessage
	owners  map[*sharedPeer]bool
	author  *sharedPeer
	// During reattachment a surviving window can hold a newer acknowledged
	// revision than the first window to reconnect.
	resumed uint64
}
type documentHub struct {
	sync.Mutex
	docs    map[string]*hubDocument
	clients int
	journal *sharedJournal
	last    time.Time
}

func (p *sharedPeer) send(m sharedMessage) {
	select {
	case p.queue <- m:
	default:
		if p.conn != nil {
			p.conn.Close()
		}
	}
}

// Only combine edits in coordinates of the very same saved file. Ambiguous
// insertions at the same offset must stay available for manual review.
func combineDrafts(first, second []delta) ([]delta, bool) {
	edits := slices.Concat(first, second)
	sort.SliceStable(edits, func(i, j int) bool { return edits[i].At < edits[j].At })
	out := edits[:0]
	for _, e := range edits {
		if len(out) > 0 {
			prev := out[len(out)-1]
			if reflect.DeepEqual(prev, e) {
				continue
			}
			if prev.At == e.At || prev.At+prev.Remove > e.At {
				return nil, false
			}
		}
		out = append(out, e)
	}
	return out, true
}
func (h *documentHub) leave(p *sharedPeer, path string) {
	d := h.docs[path]
	if d == nil {
		return
	}
	delete(d.owners, p)
	if d.author == p {
		d.author = nil
	}
	if len(d.owners) == 0 {
		delete(h.docs, path)
	} else {
		d.announceOwners(path)
	}
}
func (d *hubDocument) announceOwners(path string) {
	for peer := range d.owners {
		peer.send(sharedMessage{Op: "owners", Path: path, Owners: len(d.owners)})
	}
}
func (h *documentHub) closeView(p *sharedPeer, path string) {
	if d := h.docs[path]; d != nil && d.owners[p] && len(d.owners) == 1 && d.current.dirty() {
		h.journal.record(d.current, true)
	}
	h.leave(p, path)
}

func (h *documentHub) dispatch(p *sharedPeer, m sharedMessage) {
	h.Lock()
	defer h.Unlock()
	if m.Op == "save-all" {
		for name, d := range h.docs {
			if d.owners[p] || !d.current.dirty() {
				continue
			}
			for _, root := range m.Roots {
				if sharedWithin(name, root) {
					for owner := range d.owners {
						owner.send(sharedMessage{Op: "save", Path: name, Revision: d.current.Revision})
						break
					}
					break
				}
			}
		}
		return
	}
	if m.Op == "depart" {
		for path, d := range h.docs {
			if d.owners[p] {
				h.closeView(p, path)
			}
		}
		return
	}
	if m.Op == "close" {
		h.closeView(p, m.Path)
		return
	}
	d := h.docs[m.Path]
	if d == nil {
		if m.Op != "open" {
			return
		}
		cached, err := h.journal.restore(m)
		if err != nil {
			p.send(sharedMessage{Op: "journal-error", Path: m.Path})
		}
		d = &hubDocument{owners: map[*sharedPeer]bool{}, current: cached, resumed: cached.Revision}
		h.docs[m.Path] = d
	}
	if m.Op == "open" {
		d.owners[p] = true
		d.announceOwners(m.Path)
	}
	if !d.owners[p] {
		return
	}
	prev := d.current
	if m.Op == "open" && prev.Revision > 0 && prev.Content != "" && m.Content != prev.Content {
		p.send(sharedMessage{Op: "conflict", Path: m.Path})
		return
	}
	newer := m.Op == "open" && d.resumed != 0 && (m.Resume > d.resumed || m.Resume == d.resumed && !m.Stable)
	if m.Op == "open" && !newer && prev.Revision > 0 && m.Base == prev.Base && (!m.dirty() && m.Resume == 0 || m.Stable && m.Resume <= prev.Revision) {
		prev.Reply = true
		p.send(prev)
		return
	}
	if m.Op == "saved" && prev.Revision != 0 && (prev.Base != m.Prior || prev.Revision != m.Revision) {
		p.send(sharedMessage{Op: "conflict", Path: m.Path})
		return
	}
	merged := false
	if prev.Revision > 0 && m.Op != "saved" {
		if m.Base != prev.Base {
			p.send(sharedMessage{Op: "conflict", Path: m.Path, Edits: prev.Edits})
			return
		}
		if !newer && m.Revision != prev.Revision {
			joined, ok := combineDrafts(prev.Edits, m.Edits)
			if !ok || m.BOM != prev.BOM {
				prev.Op = "conflict"
				p.send(prev)
				return
			}
			m.Edits = joined
			merged = true
		}
	}
	m.Continue = d.author == p && m.Op == "edit" && prev.Group == m.Group && prev.History == 0 && m.History == 0
	if m.Op != "saved" {
		m.Op = "update"
	}
	if m.Op == "update" && m.Content == "" {
		m.Content = prev.Content
	}
	m.Revision = max(prev.Revision, m.Resume) + 1
	d.resumed = 0
	if m.Stable && !merged {
		d.resumed = m.Resume
	}
	m.Resume, m.Stable = 0, false
	if prev.dirty() && (!m.dirty() || prev.Content != m.Content) {
		h.journal.record(prev, true)
	}
	if m.dirty() {
		h.journal.record(m, false)
	}
	d.current = m
	d.current.Written = nil // The next opener already reads the new file.
	d.current.Prior = ""
	d.author = p
	for peer := range d.owners {
		if peer == p && !merged {
			peer.send(sharedMessage{Op: "ack", Path: m.Path, Revision: m.Revision})
		} else {
			reply := m
			reply.Reply = peer == p
			peer.send(reply)
		}
	}
}
func (h *documentHub) serve(conn net.Conn) {
	p := &sharedPeer{conn: conn, queue: make(chan sharedMessage, 64)}
	h.Lock()
	h.clients++
	h.Unlock()
	defer func() {
		h.Lock()
		for name := range h.docs {
			h.leave(p, name)
		}
		h.clients--
		h.last = time.Now()
		close(p.queue)
		h.Unlock()
		conn.Close()
	}()
	go func() {
		enc := gob.NewEncoder(conn)
		for m := range p.queue {
			conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if enc.Encode(m) != nil {
				conn.Close()
				return
			}
		}
	}()
	dec := gob.NewDecoder(conn)
	for {
		var m sharedMessage
		if dec.Decode(&m) != nil {
			return
		}
		h.dispatch(p, m)
	}
}

func hubDirectory() (string, error) {
	base, err := localfile.StateHome()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "quack", "shared")
	return dir, os.MkdirAll(dir, 0700)
}
func runDocumentHub() error {
	dir, err := hubDirectory()
	if err != nil {
		return err
	}
	file, err := os.OpenFile(filepath.Join(dir, "broker.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer file.Close()
	if lockSession(file) != nil {
		return nil
	}
	h := &documentHub{docs: map[string]*hubDocument{}, last: time.Now()}
	h.journal = startJournal(filepath.Join(dir, "drafts"), func() {
		h.Lock()
		defer h.Unlock()
		for path, d := range h.docs {
			for p := range d.owners {
				p.send(sharedMessage{Op: "journal-error", Path: path})
			}
		}
	})
	defer h.journal.close()
	endpoint := filepath.Join(dir, "endpoint")
	stop, err := listenLocal("quack-session-", func(path string) error {
		return os.WriteFile(endpoint, []byte(path), 0600)
	}, func() { os.Remove(endpoint) }, func(_ context.Context, conn net.Conn) { go h.serve(conn) })
	if err != nil {
		return err
	}
	defer stop()
	for {
		time.Sleep(time.Second)
		h.Lock()
		idle := h.clients == 0 && time.Since(h.last) > 5*time.Second
		h.Unlock()
		if idle {
			return nil
		}
	}
}
func dialDocumentHub(ctx context.Context) (net.Conn, error) {
	dir, err := hubDirectory()
	if err != nil {
		return nil, err
	}
	for i := 0; i < 60; i++ {
		if data, err := os.ReadFile(filepath.Join(dir, "endpoint")); err == nil {
			d := net.Dialer{Timeout: time.Second}
			if conn, e := d.DialContext(ctx, "unix", string(data)); e == nil {
				return conn, nil
			}
		}
		if i == 0 {
			exe, err := os.Executable()
			if err != nil {
				return nil, err
			}
			cmd := backgroundCommand(context.Background(), exe, "-document-hub")
			if err := cmd.Start(); err != nil {
				return nil, err
			}
			go cmd.Wait()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(50 * time.Millisecond):
		}
	}
	return nil, errors.New("Could not start shared document session")
}
