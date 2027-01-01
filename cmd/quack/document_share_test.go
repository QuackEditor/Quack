package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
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
