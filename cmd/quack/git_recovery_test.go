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
