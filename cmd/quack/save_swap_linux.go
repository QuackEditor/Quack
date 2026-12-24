package main

import (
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
)

// Renaming over a file on ext4 waits until the new contents are written.
// Exchanging the two names does not, so readers see the save at once while
// the original stays beside it until the sync finishes. A record in the state
// directory, synced before the exchange, lets the next launch undo it if the
// power failed in between.
type saveRecord struct {
	Path, Temp []byte // JSON strings cannot hold every file name
	Boot       string
	New, Old   savedFile
	Sum        uint32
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
	base, err := stateHome()
	return filepath.Join(base, stateNames[0], "saves"), err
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
func swapSave(path string, stage *os.File, info os.FileInfo, sum uint32, check func() error) (os.FileInfo, bool, error) {
	saved, err := stage.Stat()
	if err != nil {
		return nil, false, err
	}
	boot, err := bootID()
	if err != nil {
		return nil, false, nil
	}
	tmp := stage.Name()
	record, err := writeSaveRecord(saveRecord{[]byte(path), []byte(tmp), boot, savedInfo(saved), savedInfo(info), sum})
	if err != nil {
		return nil, false, nil
	}
	defer func() {
		os.Remove(record.Name())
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
			note, done := "", true
			if json.NewDecoder(f).Decode(&r) == nil {
				note, done = r.recover(boot)
			}
			if note != "" {
				notes = append(notes, note)
			}
			if done {
				os.Remove(f.Name())
			}
		}
		f.Close()
	}
	return notes
}

func (r saveRecord) recover(boot string) (note string, done bool) {
	path, tmp := string(r.Path), string(r.Temp)
	old, err := os.Lstat(tmp)
	if err != nil {
		// Both are missing when the drive isn't mounted. Try again later.
		_, e := os.Lstat(path)
		return "", errors.Is(err, os.ErrNotExist) && e == nil
	}
	now, err := os.Lstat(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", false
	}
	kept := fmt.Sprintf("Interrupted save of %s · original kept at %s", filepath.Base(path), tmp)
	switch {
	case savedInfo(old).Inode == r.New.Inode:
		// Never exchanged, so the original is still in place.
		if err == nil && savedInfo(now) == r.Old {
			os.Remove(tmp)
		}
		return "", true
	case savedInfo(old) != r.Old:
		return "", true // not a file we know
	case err != nil || savedInfo(now).Inode != r.New.Inode:
		return kept, true
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	if r.Boot != boot {
		if savedInfo(now).Mtime != r.New.Mtime {
			return kept, true // edited since, so neither version is ours to drop
		}
		sum := crc32.New(saveTable)
		n, err := io.Copy(sum, f)
		if err != nil || n != r.New.Size || sum.Sum32() != r.Sum {
			if exchangeFiles(tmp, path) != nil || flushDir(filepath.Dir(path)) != nil {
				return "", false
			}
			os.Remove(tmp)
			return "Restored " + filepath.Base(path) + " after an interrupted save", true
		}
	}
	// Only Quack stopped, or everything reached the disk before the crash.
	if f.Sync() != nil {
		return "", false
	}
	os.Remove(tmp)
	return "", true
}
