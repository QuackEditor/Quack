package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestSharedDocuments(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "note.txt"), []byte("hello"), 0600))
	hub := &documentHub{docs: map[string]*hubDocument{}}
	window := func() *app {
		a := historyApp(t, dir)
		a.open("note.txt")
		a.shared = newSharedSession(func(context.Context) (net.Conn, error) {
			server, client := net.Pipe()
			go hub.serve(server)
			return client, nil
		})
		t.Cleanup(a.shared.stop)
		return a
	}
	a, b := window(), window()
	settle := func(want string) {
		t.Helper()
		until := time.Now().Add(2 * time.Second)
		for time.Now().Before(until) {
			a.pollShared()
			b.pollShared()
			first, second := a.shared.views[a.doc().sharedPath], b.shared.views[b.doc().sharedPath]
			if first != nil && second != nil && !first.pending && !second.pending && first.rev > 0 && first.rev == second.rev && contents(a.doc().root) == want && contents(b.doc().root) == want {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("want %q got %q %q · %s %s", want, contents(a.doc().root), contents(b.doc().root), a.notice, b.notice)
	}
	settle("hello")
	b.doc().set(point(2))
	a.typed("x")
	settle("xhello")
	if b.doc().main().Head != 2 {
		t.Fatal("cursor copied from sibling")
	}
	b.typed("y")
	settle("xhyello")
	a.doc().history(false)
	settle("xhello")
	b.doc().history(true)
	settle("xhyello")
	a.saveFiles(false)
	if !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	settle("xhyello")
	if b.doc().dirty() {
		t.Fatal("sibling did not observe save")
	}
	b.doc().history(false)
	settle("xhello")
	if !b.doc().dirty() || !a.doc().dirty() {
		t.Fatal("Undo after save did not preserve the shared history")
	}
	a.doc().history(true)
	settle("xhyello")
	if a.doc().dirty() || b.doc().dirty() {
		t.Fatal("Redo to saved state remained dirty")
	}
	b.typed("keep")
	settle("xhykeepello")
	b.removeTab(0, false)
	if !b.sharedClose() {
		t.Fatal("no shared draft confirmation")
	}
	b.dialogAction(closeDiscard)
	b.pollShared()
	if len(b.Tabs) != 0 || !a.doc().dirty() || contents(a.doc().root) != "xhykeepello" {
		t.Fatal("discarded the other window's draft")
	}

}
func TestSharedDraftRecovery(t *testing.T) {
	a := []delta{{At: 2, Remove: 2, Add: []byte("a")}}
	b := []delta{{At: 5, Remove: 1, Add: []byte("b")}}
	if edits, ok := combineDrafts(b, a); !ok || len(edits) != 2 || edits[0].At != 2 {
		t.Fatal("non-overlapping changes")
	}
	b[0].At = 3
	if _, ok := combineDrafts(a, b); ok {
		t.Fatal("accepted overlapping edits")
	}
}

func TestSharedWorkspaceSaveAll(t *testing.T) {
	b := workspaceFixture(t)
	left, right := b.workspace.folders[0], b.workspace.folders[1]
	a := historyApp(t, left.Path)
	hub := &documentHub{docs: map[string]*hubDocument{}}
	for _, w := range []*app{a, b} {
		w.shared = newSharedSession(func(context.Context) (net.Conn, error) {
			server, client := net.Pipe()
			go hub.serve(server)
			return client, nil
		})
		t.Cleanup(w.shared.stop)
	}
	rel := filepath.Join("src", "config.go")
	for _, f := range []*workspaceFolder{left, right} {
		b.open(filepath.Join(f.key, rel))
		b.typed("// " + f.key + "\n")
	}
	wait := func(ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			a.pollShared()
			b.pollShared()
			if ready() {
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatalf("shared save timeout: %s %s", a.notice, b.notice)
	}
	wait(func() bool {
		for _, v := range b.shared.views {
			if v.pending {
				return false
			}
		}
		return len(b.shared.views) == 2
	})
	a.saveFiles(true)
	wait(func() bool { return b.saving != nil })
	if !b.finishSave(true) {
		t.Fatal(b.notice)
	}
	if b.Tabs[0].dirty() || !b.Tabs[1].dirty() {
		t.Fatal("Save All crossed workspace boundary")
	}
	waitTimelineWrite(t, b)
	a.loadHistory(rel)
	waitHistory(t, a)
	if rows := a.history.rows; len(rows) != 2 || !rows[0].file.current {
		t.Fatal("project missing the save performed by its workspace", rows)
	}
	for _, f := range []*workspaceFolder{left, right} {
		data, err := os.ReadFile(filepath.Join(f.Path, rel))
		must(t, err)
		if (data[0] == '/') != (f == left) {
			t.Fatalf("wrong file saved %s", data)
		}
	}
}

func TestSharedConflictingDrafts(t *testing.T) {
	dir := t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "note.txt"), []byte("base"), 0600))
	hub := &documentHub{docs: map[string]*hubDocument{}}
	open := func(text string) *app {
		a := historyApp(t, dir)
		a.open("note.txt")
		a.typed(text)
		a.shared = newSharedSession(func(context.Context) (net.Conn, error) {
			server, client := net.Pipe()
			go hub.serve(server)
			return client, nil
		})
		t.Cleanup(a.shared.stop)
		a.pollShared()
		return a
	}
	a := open("first ")
	ready := time.Now().Add(2 * time.Second)
	for a.shared.views[a.doc().sharedPath].pending && time.Now().Before(ready) {
		a.pollShared()
		time.Sleep(time.Millisecond)
	}
	b := open("second ")
	ready = time.Now().Add(2 * time.Second)
	for len(b.doc().conflict) == 0 && time.Now().Before(ready) {
		b.pollShared()
		time.Sleep(time.Millisecond)
	}
	if contents(b.doc().root) != "first base" || len(b.doc().conflict) == 0 {
		t.Fatal("missing recovery", b.notice)
	}
	b.doc().history(false)
	if contents(b.doc().root) != "second base" {
		t.Fatal("lost the original draft")
	}
	data, e := os.ReadFile(filepath.Join(dir, "note.txt"))
	must(t, e)
	if string(data) != "base" {
		t.Fatal("wrote an unresolved conflict")
	}
}

func TestSharedJournalRecovery(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "note.txt")
	must(t, os.WriteFile(name, []byte("hello"), 0600))
	d := historyApp(t, dir)
	d.open("note.txt")
	base := sharedBase(d.doc())
	source := d.doc().root
	data := filepath.Join(dir, "shared", "drafts")
	incoming := sharedMessage{Op: "open", Path: name, Base: base, Content: sharedContent(d.doc(), base)}
	start := func() *documentHub {
		return &documentHub{docs: map[string]*hubDocument{}, journal: startJournal(data, func() { t.Error("could not write recovery data") })}
	}
	get := func(p *sharedPeer) sharedMessage {
		t.Helper()
		for len(p.queue) > 0 {
			if m := <-p.queue; m.Op != "owners" {
				return m
			}
		}
		t.Fatal("no reply")
		return sharedMessage{}
	}
	p := &sharedPeer{queue: make(chan sharedMessage, 30)}
	h := start()
	h.dispatch(p, incoming)
	m := get(p)
	for _, text := range []string{"old ", "latest "} {
		h.dispatch(p, sharedMessage{Op: "edit", Path: name, Base: base, Revision: m.Revision, Edits: diff(source, source.replace(0, 0, text))})
		m = get(p)
	}
	// Drop the transport without a clean departure. The old process's
	// checkpoint must be sufficient to recover with no in-memory state.
	h.leave(p, name)
	h.journal.close()
	checkpoint := h.journal.path(incoming)
	info, err := os.Stat(checkpoint)
	must(t, err)
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0600 {
		t.Fatal("draft mode", info.Mode())
	}
	h = start()
	other := incoming
	other.Content = "different saved file"
	if got, e := h.journal.restore(other); e != nil || got.Revision != 0 {
		t.Fatal("unverified restore", got, e)
	}
	h.dispatch(p, incoming)
	recovered := get(p)
	result, ok := applyShared(source, recovered.Edits)
	if !ok || !recovered.Reply || recovered.Revision != m.Revision || contents(result) != "latest hello" {
		t.Fatal("lost draft", recovered)
	}
	b := &sharedPeer{queue: make(chan sharedMessage, 12)}
	joint := incoming
	joint.Edits = diff(source, source.replace(5, 5, "!"))
	h.dispatch(b, joint)
	joined := get(b)
	result, ok = applyShared(source, joined.Edits)
	if !ok || contents(result) != "latest hello!" {
		t.Fatal("independent draft was lost", joined)
	}
	h.dispatch(b, sharedMessage{Op: "close", Path: name})
	if got, e := h.journal.restore(incoming); e != nil || got.Revision != joined.Revision {
		t.Fatal("first close dropped dirty draft", got, e)
	}
	h.dispatch(p, sharedMessage{Op: "saved", Path: name, Prior: base, Base: "new", Content: "new", Revision: joined.Revision, Written: joined.Edits})
	h.journal.close()
	if _, err := os.Stat(checkpoint); !os.IsNotExist(err) {
		t.Fatal("saved draft survived", err)
	}
	raw, err := os.ReadFile(name)
	must(t, err)
	if string(raw) != "hello" {
		t.Fatal("hub touched the source")
	}
}

func TestSharedJournalReconnect(t *testing.T) {
	dir := t.TempDir()
	msg := sharedMessage{Op: "open", Path: "file", Base: "version", Content: "hash", Revision: 3, Edits: []delta{{At: 0, Add: []byte("stale")}}}
	j := startJournal(dir, nil)
	j.record(msg, false)
	j.close()
	h := &documentHub{docs: map[string]*hubDocument{}, journal: startJournal(dir, nil)}
	p := &sharedPeer{queue: make(chan sharedMessage, 12)}
	msg.Resume = 4
	msg.Stable = true
	msg.Revision = 0
	msg.Edits = []delta{{At: 0, Add: []byte("newer")}}
	h.dispatch(p, msg)
	if got := h.docs[msg.Path].current; got.Revision <= 4 || string(got.Edits[0].Add) != "newer" {
		t.Fatal("old checkpoint won", got)
	}
	q := &sharedPeer{queue: make(chan sharedMessage, 12)}
	msg.Resume = 5
	msg.Edits = []delta{{At: 0, Add: []byte("newest")}}
	h.dispatch(q, msg)
	if got := h.docs[msg.Path].current; string(got.Edits[0].Add) != "newest" {
		t.Fatal("reconnect order changed result", got)
	}
	h.dispatch(q, sharedMessage{Op: "depart"})
	h.dispatch(p, sharedMessage{Op: "depart"})
	h.journal.close()
	if _, err := os.Stat(j.path(msg)); !os.IsNotExist(err) {
		t.Fatal("closed draft survived", err)
	}
}
