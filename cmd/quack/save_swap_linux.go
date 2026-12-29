package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"

	"github.com/QuackEditor/Quack/internal/localfile"
)

// Renaming over a file on ext4 waits until the new contents are written.
// Exchanging the two names does not, so readers see the save at once while
// the original stays beside it until the sync finishes. A record in the state
// directory, synced before the exchange, lets the next launch finish the save
// from the original and the edits if the power failed in between. Without the
// edits, it restores the original.
type saveRecord struct {
	Path, Temp []byte // JSON strings cannot hold every file name
	Boot       string
	New, Old   savedFile
	Sum        uint32
	Edits      []saveEdit `json:",omitempty"`
}
type savedFile struct {
	Inode       uint64
	Size, Mtime int64
}

func savedInfo(info os.FileInfo) savedFile {
	return savedFile{info.Sys().(*syscall.Stat_t).Ino, info.Size(), info.ModTime().UnixNano()}
}

var (
	syncSaved = (*os.File).Sync // tests interrupt it
	saveTable = crc32.MakeTable(crc32.Castagnoli)
)

func bootID() (string, error) {
	b, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	return strings.TrimSpace(string(b)), err
}

func saveRecords() (string, error) {
	base, err := localfile.StateHome()
	return filepath.Join(base, stateNames[0], "saves"), err
}

// Records of finished recoveries stay here until their file changes, because
// a session may still hold a draft based on the original.
func recoveredSaves() (string, error) {
	base, err := localfile.StateHome()
	return filepath.Join(base, stateNames[0], "recovered"), err
}

func canSwap(stage *os.File) bool {
	var fs unix.Statfs_t
	return unix.Fstatfs(int(stage.Fd()), &fs) == nil && fs.Type == unix.EXT4_SUPER_MAGIC
}

func exchangeFiles(a, b string) error {
	return unix.Renameat2(unix.AT_FDCWD, a, unix.AT_FDCWD, b, unix.RENAME_EXCHANGE)
}

func flushDir(path string) error {
	dir, err := os.Open(path)
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// The lock tells other windows that this save is still running.
func writeSaveRecord(r saveRecord) (*os.File, error) {
	dir, err := saveRecords()
	if err != nil {
		return nil, err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	var fs unix.Statfs_t
	if err = unix.Statfs(dir, &fs); err != nil {
		return nil, err
	}
	if fs.Type == unix.TMPFS_MAGIC || fs.Type == unix.RAMFS_MAGIC {
		return nil, errors.New("state directory does not survive a restart")
	}
	f, err := os.CreateTemp(dir, "save-*")
	if err != nil {
		return nil, err
	}
	err = lockSession(f)
	if err == nil {
		// Another window may have discarded the empty record before the lock.
		_, err = os.Stat(f.Name())
	}
	if err == nil {
		err = json.NewEncoder(f).Encode(r)
	}
	if err == nil {
		err = f.Sync()
	}
	if err == nil {
		err = flushDir(dir)
	}
	if err != nil {
		os.Remove(f.Name())
		f.Close()
		return nil, err
	}
	return f, nil
}

// swapSave reports false when the caller should sync and rename instead. The
// returned info describes our own bytes, so a later external edit is noticed.
func swapSave(path string, stage *os.File, info os.FileInfo, sum uint32, edits []saveEdit, check func() error) (os.FileInfo, bool, error) {
	saved, err := stage.Stat()
	if err != nil {
		return nil, false, err
	}
	boot, err := bootID()
	if err != nil {
		return nil, false, nil
	}
	tmp := stage.Name()
	record, err := writeSaveRecord(saveRecord{[]byte(path), []byte(tmp), boot, savedInfo(saved), savedInfo(info), sum, edits})
	if err != nil {
		return nil, false, nil
	}
	finished := false
	defer func() {
		os.Remove(record.Name())
		if !finished {
			// A failed save must not come back after a crash.
			flushDir(filepath.Dir(record.Name()))
		}
		record.Close()
	}()
	if err = check(); err != nil {
		return nil, false, err
	}
	if exchangeFiles(tmp, path) != nil {
		return nil, false, nil
	}
	original, err := os.Lstat(tmp)
	if err == nil && !sameFile(original, info) {
		err = errFileChanged
	}
	if err == nil {
		err = syncSaved(stage)
	}
	if err == nil {
		finished = true
		os.Remove(tmp) // before its record
		return saved, true, nil
	}
	current, e := os.Lstat(path)
	if e == nil && !sameFile(current, saved) {
		e = errFileChanged
	}
	if e == nil {
		e = exchangeFiles(tmp, path)
	}
	if e != nil {
		return nil, true, &originalKept{tmp, err}
	}
	return nil, true, err
}

// recoverSaves finishes or undoes saves that a crash interrupted and returns
// a message for each one that needs the user's attention.
func recoverSaves() []string {
	pruneRecovered()
	dir, err := saveRecords()
	if err != nil {
		return nil
	}
	files, _ := os.ReadDir(dir)
	if len(files) == 0 {
		return nil
	}
	boot, err := bootID()
	if err != nil {
		return nil
	}
	var notes []string
	for _, file := range files {
		f, err := os.Open(filepath.Join(dir, file.Name()))
		if err != nil {
			continue
		}
		if lockSession(f) == nil {
			var r saveRecord
			// An incomplete record means the files were never exchanged.
			note := ""
			var recoverErr error
			if json.NewDecoder(f).Decode(&r) == nil {
				note, recoverErr = r.recover(boot)
			}
			if note != "" {
				notes = append(notes, note)
			}
			if recoverErr == nil {
				os.Remove(f.Name())
			}
		}
		f.Close()
	}
	return notes
}

func (r saveRecord) recover(boot string) (note string, err error) {
	path, tmp := string(r.Path), string(r.Temp)
	name := filepath.Base(path)
	now, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	found := err == nil
	old, err := os.Lstat(tmp)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		if !found {
			// Both are missing when the drive isn't mounted. Try again later.
			return "", err
		}
		switch savedInfo(now) {
		case r.New:
			r.remember(now)
		case r.Old:
			// The new file never reached the disk, but its edits did.
			return r.finish(path, name), nil
		}
		return "", nil
	}
	kept := fmt.Sprintf("Interrupted save of %s · original kept at %s", name, tmp)
	switch {
	case savedInfo(old).Inode == r.New.Inode:
		// Never exchanged, so the original is still in place.
		if found && savedInfo(now) == r.Old {
			note = r.finish(path, name)
			os.Remove(tmp)
		}
		return note, nil
	case savedInfo(old) != r.Old:
		return "", nil // not a file we know
	case !found || savedInfo(now).Inode != r.New.Inode:
		return kept, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if r.Boot != boot {
		if savedInfo(now).Mtime != r.New.Mtime {
			return kept, nil // edited since, so neither version is ours to drop
		}
		sum := crc32.New(saveTable)
		n, err := io.Copy(sum, f)
		if err != nil || n != r.New.Size || sum.Sum32() != r.Sum {
			if r.rebuild(tmp) == nil {
				os.Remove(tmp)
				return "Finished saving " + name + " after an interruption", nil
			}
			if err := exchangeFiles(tmp, path); err != nil {
				return "", err
			}
			if err := flushDir(filepath.Dir(path)); err != nil {
				return "", err
			}
			os.Remove(tmp)
			return "Restored " + name + " after an interrupted save", nil
		}
	}
	// Only Quack stopped, or everything reached the disk before the crash.
	if err := f.Sync(); err != nil {
		return "", err
	}
	if savedInfo(now) == r.New {
		r.remember(now)
	}
	os.Remove(tmp)
	return "", nil
}

// finish repeats a save that left the original in place.
func (r saveRecord) finish(path, name string) string {
	if len(r.Edits) == 0 {
		return ""
	}
	if err := r.rebuild(path); err != nil {
		return fmt.Sprintf("Could not finish the interrupted save of %s · %v", name, err)
	}
	return "Finished saving " + name + " after an interruption"
}

// rebuild applies the edits to the original and puts the result in place. It
// changes nothing unless the result is exactly what was being saved.
func (r saveRecord) rebuild(original string) error {
	if len(r.Edits) == 0 {
		return errors.New("save has no recorded edits")
	}
	old, err := os.Open(original)
	if err != nil {
		return err
	}
	defer old.Close()
	info, err := old.Stat()
	if err != nil {
		return err
	}
	var parts []io.Reader
	at := int64(0)
	for _, e := range r.Edits {
		if int64(e.At) < at || int64(e.At+len(e.Old)) > info.Size() {
			return errors.New("save record does not match the original")
		}
		parts = append(parts, io.NewSectionReader(old, at, int64(e.At)-at), bytes.NewReader(e.New))
		at = int64(e.At + len(e.Old))
	}
	parts = append(parts, io.NewSectionReader(old, at, info.Size()-at))
	path := string(r.Path)
	err = stagedWrite(path, func(stage *os.File) error {
		sum := crc32.New(saveTable)
		n, err := io.Copy(io.MultiWriter(stage, sum), io.MultiReader(parts...))
		if err != nil {
			return err
		}
		if n != r.New.Size || sum.Sum32() != r.Sum {
			return errors.New("save record does not match the original")
		}
		return copyMetadata(old, stage, info)
	}, func(tmp string) error { return replaceFile(tmp, path) })
	if err != nil {
		return err
	}
	if err = flushDir(filepath.Dir(path)); err != nil {
		return err
	}
	now, err := os.Lstat(path)
	if err == nil {
		r.remember(now)
	}
	return err
}

// remember lets recoveredSave find the edits that are now in the file. If it
// fails, the draft is relocated like after any other external change.
func (r saveRecord) remember(now os.FileInfo) {
	dir, err := recoveredSaves()
	if err != nil || len(r.Edits) == 0 || os.MkdirAll(dir, 0700) != nil {
		return
	}
	r.New = savedInfo(now)
	atomicWrite(filepath.Join(dir, sessionID(string(r.Path))), 0600, func(w io.Writer) error {
		return json.NewEncoder(w).Encode(r)
	}, nil)
}

func readRecovered(file string) (r saveRecord, err error) {
	data, err := os.ReadFile(file)
	if err == nil {
		err = json.Unmarshal(data, &r)
	}
	return r, err
}

// recoveredSave returns the edits that recovery left in the file at path, if
// a draft was based on its earlier size and time.
func recoveredSave(path string, size, mtime int64, disk os.FileInfo) []saveEdit {
	dir, err := recoveredSaves()
	if err != nil {
		return nil
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return nil
	}
	r, err := readRecovered(filepath.Join(dir, sessionID(path)))
	if err != nil || string(r.Path) != path || r.Old.Size != size || r.Old.Mtime != mtime || r.New != savedInfo(disk) {
		return nil
	}
	return r.Edits
}

func pruneRecovered() {
	dir, err := recoveredSaves()
	if err != nil {
		return
	}
	files, _ := os.ReadDir(dir)
	for _, file := range files {
		name := filepath.Join(dir, file.Name())
		r, err := readRecovered(name)
		if err != nil {
			continue
		}
		if now, err := os.Lstat(string(r.Path)); err == nil && savedInfo(now) != r.New {
			os.Remove(name)
		}
	}
}
