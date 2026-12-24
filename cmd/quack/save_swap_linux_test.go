package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func requireSwap(t *testing.T, path string) {
	t.Helper()
	f, err := os.Open(path)
	must(t, err)
	defer f.Close()
	if !canSwap(f) {
		t.Skip("needs ext4")
	}
}

func swapAll(t *testing.T) {
	before := swapSize
	swapSize = 0
	t.Cleanup(func() { swapSize = before })
}

func onlyFile(t *testing.T, path, want string) {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	files, err := os.ReadDir(filepath.Dir(path))
	must(t, err)
	if string(b) != want || len(files) != 1 {
		t.Fatalf("%d bytes, files %v", len(b), files)
	}
	dir, _ := saveRecords()
	if records, _ := os.ReadDir(dir); len(records) != 0 {
		t.Fatal("left records", records)
	}
}

func onSaveSync(t *testing.T, f func(*os.File) error) {
	before := syncSaved
	syncSaved = f
	t.Cleanup(func() { syncSaved = before })
}

func TestSwapSave(t *testing.T) {
	swapAll(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := fixture(t, "main", "old\n")
	requireSwap(t, path)
	d, err := loadDoc(path)
	must(t, err)
	defer d.close()
	d.typeText("new ", false)
	synced := false
	onSaveSync(t, func(f *os.File) error {
		synced = true
		b, _ := os.ReadFile(path)
		old, _ := os.ReadFile(f.Name())
		if string(b) != "new old\n" || string(old) != "old\n" {
			t.Errorf("during sync: %q, original %q", b, old)
		}
		// Another window starting now must leave the running save alone.
		if notes := recoverSaves(); notes != nil {
			t.Error(notes)
		}
		return f.Sync()
	})
	must(t, d.save())
	if !synced {
		t.Fatal("did not swap")
	}
	onlyFile(t, path, "new old\n")
	info, err := os.Stat(path)
	must(t, err)
	if !sameFile(info, d.disk) || info.Mode().Perm() != 0640 {
		t.Fatal("wrong identity or mode", info.Mode())
	}
}

func TestSwapSaveFailedSync(t *testing.T) {
	swapAll(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := fixture(t, "main", "old\n")
	requireSwap(t, path)
	d, err := loadDoc(path)
	must(t, err)
	defer d.close()
	d.typeText("new ", false)
	onSaveSync(t, func(*os.File) error { return syscall.EIO })
	if err := d.save(); !errors.Is(err, syscall.EIO) || !d.dirty() {
		t.Fatal("failed sync", err)
	}
	onlyFile(t, path, "old\n")
	// An edit from another program during the sync is not ours to undo.
	onSaveSync(t, func(*os.File) error {
		must(t, os.WriteFile(path, []byte("external\n"), 0600))
		return syscall.EIO
	})
	var kept *originalKept
	if err := d.save(); !errors.As(err, &kept) {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	old, _ := os.ReadFile(kept.path)
	if string(b) != "external\n" || string(old) != "old\n" {
		t.Fatalf("%q, original %q", b, old)
	}
}

func TestSwapSaveExternalEdit(t *testing.T) {
	swapAll(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := fixture(t, "main", "old\n")
	requireSwap(t, path)
	d, err := loadDoc(path)
	must(t, err)
	defer d.close()
	d.typeText("new ", false)
	onSaveSync(t, func(f *os.File) error {
		must(t, os.WriteFile(path, []byte("external\n"), 0600))
		return f.Sync()
	})
	must(t, d.save())
	d.typeText("more ", false)
	if err := d.save(); !errors.Is(err, errFileChanged) {
		t.Fatal("overwrote an external edit", err)
	}
}

func TestSwapSaveWithoutState(t *testing.T) {
	swapAll(t)
	path := fixture(t, "main", "old\n")
	t.Setenv("XDG_STATE_HOME", path) // not a folder
	d, err := loadDoc(path)
	must(t, err)
	defer d.close()
	onSaveSync(t, func(*os.File) error { t.Error("swapped without a record"); return nil })
	d.typeText("new ", false)
	must(t, d.save())
	b, _ := os.ReadFile(path)
	if string(b) != "new old\n" {
		t.Fatalf("%q", b)
	}
}

const swapBody = "original line\n"

// Run in a child process that is killed between the exchange and the sync.
func TestSwapSaveChild(t *testing.T) {
	path := os.Getenv("QUACK_TEST_KILL_SAVE")
	if path == "" {
		t.Skip("run by TestRecoverSave")
	}
	swapAll(t)
	d, err := loadDoc(path)
	must(t, err)
	d.typeText("new ", false)
	syncSaved = func(*os.File) error {
		syscall.Kill(os.Getpid(), syscall.SIGKILL)
		select {}
	}
	d.save()
}

func TestRecoverSave(t *testing.T) {
	old := strings.Repeat(swapBody, 20000)
	probe := fixture(t, "probe", "")
	requireSwap(t, probe)
	for _, tc := range []struct {
		name, want, note string
		reboot           bool
		damage           func(t *testing.T, path, tmp string)
		files            int
	}{
		{name: "killed", want: "new " + old, files: 1},
		{name: "complete", want: "new " + old, files: 1, reboot: true},
		{name: "truncated", want: old, note: "Restored", files: 1, reboot: true, damage: func(t *testing.T, path, _ string) {
			info, err := os.Stat(path)
			must(t, err)
			must(t, os.Truncate(path, 100))
			must(t, os.Chtimes(path, time.Time{}, info.ModTime()))
		}},
		{name: "zeroed", want: old, note: "Restored", files: 1, reboot: true, damage: func(t *testing.T, path, _ string) {
			info, err := os.Stat(path)
			must(t, err)
			must(t, os.Truncate(path, 0))
			must(t, os.Truncate(path, info.Size()))
			must(t, os.Chtimes(path, time.Time{}, info.ModTime()))
		}},
		{name: "edited since", want: "later", note: "original kept", files: 2, reboot: true, damage: func(t *testing.T, path, _ string) {
			must(t, os.WriteFile(path, []byte("later"), 0600))
		}},
		{name: "replaced since", want: "later", note: "original kept", files: 2, reboot: true, damage: func(t *testing.T, path, _ string) {
			must(t, os.WriteFile(path+".new", []byte("later"), 0600))
			must(t, os.Rename(path+".new", path))
		}},
		{name: "never exchanged", want: old, files: 1, reboot: true, damage: func(t *testing.T, path, tmp string) {
			must(t, exchangeFiles(path, tmp))
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("XDG_STATE_HOME", t.TempDir())
			path := fixture(t, "main", old)
			child := exec.Command(os.Args[0], "-test.run=^TestSwapSaveChild$")
			child.Env = append(os.Environ(), "QUACK_TEST_KILL_SAVE="+path)
			if out, err := child.CombinedOutput(); err == nil {
				t.Fatalf("child survived: %s", out)
			}
			dir, err := saveRecords()
			must(t, err)
			records, err := filepath.Glob(filepath.Join(dir, "*"))
			must(t, err)
			if len(records) != 1 {
				t.Fatal("records", records)
			}
			data, err := os.ReadFile(records[0])
			must(t, err)
			var r saveRecord
			must(t, json.Unmarshal(data, &r))
			if b, _ := os.ReadFile(string(r.Temp)); string(b) != old {
				t.Fatal("original is not beside the save")
			}
			if tc.reboot {
				r.Boot = "earlier"
				data, err = json.Marshal(r)
				must(t, err)
				must(t, os.WriteFile(records[0], data, 0600))
			}
			if tc.damage != nil {
				tc.damage(t, path, string(r.Temp))
			}
			notes := recoverSaves()
			b, err := os.ReadFile(path)
			must(t, err)
			files, err := os.ReadDir(filepath.Dir(path))
			must(t, err)
			if string(b) != tc.want || len(files) != tc.files {
				t.Fatalf("%d bytes, files %v, notes %v", len(b), files, notes)
			}
			if (tc.note == "") != (len(notes) == 0) || len(notes) != 0 && !strings.Contains(notes[0], tc.note) {
				t.Fatal("notes", notes)
			}
			if records, _ := os.ReadDir(dir); len(records) != 0 {
				t.Fatal("left a record")
			}
		})
	}
}

// A folder on a drive that isn't mounted keeps its record for later.
func TestRecoverSaveMissingDrive(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	f, err := writeSaveRecord(saveRecord{Path: []byte("/missing/a"), Temp: []byte("/missing/.quack-1")})
	must(t, err)
	f.Close()
	recoverSaves()
	if _, err := os.Stat(f.Name()); err != nil {
		t.Fatal(err)
	}
}

func TestSwapSaveSize(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	path := fixture(t, "main", strings.Repeat("x", swapSize-2))
	requireSwap(t, path)
	d, err := loadDoc(path)
	must(t, err)
	defer d.close()
	swaps := 0
	onSaveSync(t, func(f *os.File) error { swaps++; return f.Sync() })
	for want := range [2]int{} {
		d.typeText("x", false) // the second one reaches the limit
		must(t, d.save())
		if swaps != want {
			t.Fatalf("%d bytes swapped %d times", d.root.len(), swaps)
		}
	}
}
