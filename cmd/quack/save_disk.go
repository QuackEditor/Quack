package main

import (
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sync"
)

// Linked names may be open in separate tabs. Before changing an inode in
// place, redirect all of its readers (including undo roots) to the backup.
var openReaders sync.Map // *diskReader -> os.FileInfo at open

type diskReader struct {
	*os.File
	mu sync.RWMutex
}

// Preserve the first failure and always release the file before publication.
func syncAndClose(f *os.File, err error) error {
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func (f *diskReader) close() {
	f.mu.Lock()
	defer f.mu.Unlock()
	openReaders.Delete(f)
	f.File.Close()
}

func freezeReaders(info os.FileInfo, backup string) error {
	var err error
	openReaders.Range(func(key, value any) bool {
		if !os.SameFile(info, value.(os.FileInfo)) {
			return true
		}
		f := key.(*diskReader)
		f.mu.Lock()
		defer f.mu.Unlock()
		if _, open := openReaders.Load(f); open {
			var frozen *os.File
			frozen, err = openShared(backup)
			if err == nil {
				openReaders.Delete(f)
				f.File.Close()
				f.File = frozen
			}
		}
		return err == nil
	})
	return err
}

func (f *diskReader) ReadAt(buf []byte, at int64) (int, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.File.ReadAt(buf, at)
}

// The staged name holds the original file, so it must not be removed.
type originalKept struct {
	path string
	err  error
}

func (e *originalKept) Error() string { return fmt.Sprintf("%v · original kept at %s", e.err, e.path) }
func (e *originalKept) Unwrap() error { return e.err }

// Swapping first syncs a recovery record, which takes as long as syncing a
// small file. On a SATA SSD the two methods tied at 1 MiB. At 4 MiB a swapped
// file appeared in 37 ms instead of 144.
var swapSize = 4 << 20

var errFileChanged = errors.New("file changed on disk · reload to recover edits")

func (d *document) writeFile(path string) (saved os.FileInfo, err error) {
	old, err := openShared(path)
	if err != nil {
		return nil, err
	}
	defer old.Close()
	info, err := old.Stat()
	if err != nil {
		return nil, err
	}
	if !sameFile(d.disk, info) {
		return nil, errFileChanged
	}
	linked, err := multipleLinks(old, info)
	if err != nil {
		return nil, err
	}
	check := func() error {
		current, err := os.Stat(d.path)
		if err != nil {
			return err
		}
		multi, err := multipleLinks(old, current)
		if err != nil {
			return err
		}
		if !sameFile(info, current) || current.Mode() != info.Mode() || multi != linked {
			return errFileChanged
		}
		return d.src.err()
	}
	if err = check(); err != nil {
		return nil, err
	}
	inPlace, swapped := linked, false
	err = stagedWrite(path, func(stage *os.File) error {
		text := d.root.fileTree(d.hasBOM())
		swap := !inPlace && text.len() >= swapSize && canSwap(stage)
		sum, out := crc32.New(saveTable), io.Writer(stage)
		if swap {
			out = io.MultiWriter(stage, sum)
		}
		if err := text.stream(out); err != nil || inPlace {
			return err
		}
		err := copyMetadata(old, stage, info)
		// Only the owner or root can recreate the file with its metadata.
		// Anyone else allowed to write to it can still keep the file itself.
		if errors.Is(err, os.ErrPermission) {
			inPlace, err = true, nil
		}
		if err == nil && swap && !inPlace {
			var edits []saveEdit
			if !d.bom && !d.savedBOM { // offsets exclude the mark
				edits = saveEdits(d.saved, d.root)
			}
			saved, swapped, err = swapSave(path, stage, info, sum.Sum32(), edits, check)
		}
		return err
	}, func(tmp string) error {
		if swapped {
			return nil
		}
		if inPlace {
			return writeLinked(path, old, info, tmp, check)
		}
		if err := check(); err != nil {
			return err
		}
		return replaceDocument(tmp, path)
	})
	if err == nil && saved == nil {
		saved, err = os.Stat(path)
	}
	return saved, err
}

// Renaming would detach this name from its siblings. Finish and sync the
// new contents and a rollback copy before touching the original bytes.
func writeLinked(path string, old *os.File, info os.FileInfo, stage string, check func() error) error {
	next, err := os.Open(stage)
	if err != nil {
		return err
	}
	defer next.Close()
	dst, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer dst.Close()
	current, err := dst.Stat()
	if err != nil {
		return err
	}
	if !sameFile(current, info) {
		return errFileChanged
	}
	backup, err := os.CreateTemp(filepath.Dir(path), ".quack-original-*")
	if err != nil {
		return err
	}
	name := backup.Name()
	defer func() {
		if name != "" {
			os.Remove(name)
		}
	}()
	_, err = io.CopyN(backup, old, info.Size())
	err = syncAndClose(backup, err)
	if err != nil {
		return err
	}
	original, err := openShared(name)
	if err != nil {
		return err
	}
	defer original.Close()
	if err = check(); err != nil {
		return err
	}
	if err = freezeReaders(info, name); err != nil {
		return err
	}
	overwrite := func(src *os.File) error {
		if _, err := dst.Seek(0, io.SeekStart); err != nil {
			return err
		}
		n, err := io.Copy(dst, src)
		if err != nil {
			return err
		}
		if err = dst.Truncate(n); err != nil {
			return err
		}
		if info.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
			if err = dst.Chmod(info.Mode()); err != nil {
				return err
			}
		}
		return dst.Sync()
	}
	if err = overwrite(next); err != nil {
		if rollback := overwrite(original); rollback != nil {
			name = ""
			return fmt.Errorf("%w · rollback failed (%v) · original kept at %s", err, rollback, original.Name())
		}
		return err
	}
	return nil
}
