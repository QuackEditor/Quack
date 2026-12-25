package main

import (
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSyncRecovery(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	before, e := diskVersion(root, "a")
	must(t, e)
	after := syncFile{"100644", []byte("edited\n")}
	r := syncRecord{Root: root, Project: root, Head: s.Head, Pending: &syncIntent{"disk", "a", before, after}, Conflict: &conflictDraft{Name: "a", Result: after, Cursor: 3, Scroll: 5}}
	must(t, r.save())
	check := func(want bool) {
		rec, e := loadSyncRecord(root)
		must(t, e)
		v, e := diskVersion(root, "a")
		must(t, e)
		done, e := rec.Pending.check(v)
		must(t, e)
		if done != want || rec.Conflict.Cursor != 3 || rec.Conflict.Scroll != 5 || !rec.Conflict.Result.same(after) {
			t.Fatal(rec)
		}
	}
	check(false)
	must(t, putVersion(root, "a", before, after))
	check(true)
	run("checkout", "--", "a")
	check(false)
	must(t, os.WriteFile(filepath.Join(root, "a"), []byte("external"), 0644))
	if putVersion(root, "a", before, after) == nil {
		t.Fatal("overwrote external edit")
	}
	if _, err := syncPath(root, "../bad"); err == nil {
		t.Fatal("escaped project")
	}
	must(t, r.clear())
	ctx := context.Background()
	must(t, withRepo(ctx, s, "", func() error {
		if withRepo(ctx, s, "", func() error { return nil }) == nil {
			return errors.New("concurrent write")
		}
		return nil
	}))
}

// Latin-1 names that are not valid UTF-8 and look the same in JSON.
func TestSyncRecoveryRawNames(t *testing.T) {
	const first, second = "caf\xe8.txt", "caf\xe9.txt"
	fixture := func(t *testing.T) (string, syncSnapshot) {
		root, _ := syncFixture(t)
		path := filepath.Join(root, first)
		if os.WriteFile(path, nil, 0600) != nil {
			t.Skip("filesystem needs UTF-8 names")
		}
		if _, err := os.Stat(filepath.Join(root, "caf\ufffd.txt")); err == nil {
			t.Skip("filesystem changes the name")
		}
		must(t, os.Remove(path))
		return root, snapshotFor(t, root)
	}
	file := func(text string) syncFile { return syncFile{"100644", []byte(text)} }
	t.Run("restore", func(t *testing.T) {
		root, s := fixture(t)
		r := &syncRecord{Root: root, Project: root, Branch: s.Branch, Updated: s.Head, Pending: &syncIntent{"untracked", first, syncFile{}, file("1")},
			Items: []restoreItem{{Path: first, Untracked: true, Step: 1, Disk: file("1")}, {Path: "new", Destination: second, Untracked: true, Step: 1, Disk: file("2")}}}
		must(t, r.save())
		r, err := loadSyncRecord(root)
		must(t, err)
		must(t, r.restoreFiles(context.Background(), false))
		for name, want := range map[string]string{first: "1", second: "2"} {
			if v, err := diskVersion(root, name); err != nil || string(v.Data) != want {
				t.Fatalf("%q: got %q want %q (%v)", name, v.Data, want, err)
			}
		}
	})
	t.Run("conflicts", func(t *testing.T) {
		root, s := fixture(t)
		a := historyApp(t, root)
		open := func(name string) *mergeEditor {
			a.openConflict(s, &conflictDraft{Name: name, Stage: "merge", Left: file("left"), Right: file("right"), Result: file("left")})
			return a.syncUI.editor
		}
		for _, name := range []string{first, second} {
			c := open(name)
			c.field.set("merged " + name)
			if !c.save() {
				t.Fatal(c.problem)
			}
		}
		open("a") // moves the last result to the unfinished ones too
		for _, name := range []string{first, second} {
			if c := open(name); c.field.text != "merged "+name || c.record.Conflict.Name != name {
				t.Fatalf("%q: resumed %q with %q", name, c.record.Conflict.Name, c.field.text)
			}
		}
	})
	t.Run("folder", func(t *testing.T) {
		t.Setenv("XDG_STATE_HOME", t.TempDir())
		root := filepath.Join(t.TempDir(), first)
		must(t, (&syncRecord{Root: root, Project: root}).save())
		if r, err := loadSyncRecord(root); err != nil || r.Root != root || r.Project != root {
			t.Fatal(r, err)
		}
	})
}

func TestSyncWindowDraftGuard(t *testing.T) {
	a := &app{session: &session{peers: make(chan syncPeer, 1), Tabs: []*tab{{Name: "a", Edits: []delta{{Add: []byte("mine")}}}}}}
	p := syncPeer{make(chan bool, 1), make(chan struct{})}
	a.peers <- p
	a.pollPeer()
	if <-p.reply || a.syncUI.peer != nil || !a.Tabs[0].dirty() {
		t.Fatal("unprotected draft")
	}
	a.Tabs = nil
	a.peers <- p
	a.pollPeer()
	if !<-p.reply || a.syncUI.peer == nil {
		t.Fatal("did not hold window")
	}
}

func TestSyncHeldWindowCloses(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	s, err := openSession(t.TempDir())
	must(t, err)
	defer s.close()
	s.peers = make(chan syncPeer, 1)
	stop, err := s.listenForRaise(func(string) bool { return false })
	must(t, err)
	conn, err := net.Dial("unix", string(windowOwner(s.lock)))
	must(t, err)
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	_, err = io.WriteString(conn, syncHandshake+"\x00")
	must(t, err)
	a := &app{session: s}
	for a.syncUI.peer == nil {
		a.pollPeer()
		time.Sleep(time.Millisecond)
	}
	var held [1]byte
	_, err = io.ReadFull(conn, held[:])
	must(t, err)
	// The other window still holds this one.
	closed := make(chan struct{})
	go func() { stop(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(5 * time.Second):
		conn.Close()
		<-closed
		t.Fatal("closing waited for the other window")
	}
}
