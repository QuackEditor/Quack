package remotehost

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/QuackEditor/Quack/internal/localfile"
)

const MaxMergeFile = 8 << 20

type MergeFile struct {
	Mode string
	Data []byte
}
type MergeConflict struct {
	Revision                      string
	Base, Current, Incoming, Disk MergeFile
}

func mergeDisk(root, name string) (MergeFile, error) {
	dir, e := os.OpenRoot(root)
	if e != nil {
		return MergeFile{}, e
	}
	defer dir.Close()
	for p := filepath.Dir(name); p != "."; p = filepath.Dir(p) {
		st, e := dir.Lstat(p)
		if os.IsNotExist(e) {
			return MergeFile{}, nil
		}
		if e != nil || !st.IsDir() {
			return MergeFile{}, errors.New("Check the conflict path before resolving")
		}
	}
	st, e := dir.Lstat(name)
	if os.IsNotExist(e) {
		return MergeFile{}, nil
	}
	if e != nil {
		return MergeFile{}, e
	}
	if !st.Mode().IsRegular() {
		return MergeFile{}, errors.New("Resolve links and submodules with Git")
	}
	b, e := localfile.Read(dir, name, MaxMergeFile)
	if e != nil {
		return MergeFile{}, e
	}
	mode := "100644"
	if st.Mode()&0111 != 0 {
		mode = "100755"
	}
	return MergeFile{mode, b}, nil
}

func readMergeConflict(git gitRunner, root, name string) (*MergeConflict, error) {
	stages, e := git("", "--literal-pathspecs", "ls-files", "-u", "-z", "--", name)
	if e != nil || stages == "" {
		return nil, errors.New("Conflict changed · refresh the merge")
	}
	d := &MergeConflict{}
	for row := range strings.SplitSeq(stages, "\x00") {
		if row == "" {
			continue
		}
		header, path, _ := strings.Cut(row, "\t")
		f := strings.Fields(header)
		if len(f) != 3 || !objectID(f[1]) || path != filepath.ToSlash(name) {
			return nil, errors.New("Invalid conflict stage")
		}
		if f[0] != "100644" && f[0] != "100755" {
			return nil, errors.New("Resolve links and submodules with Git")
		}
		var file *MergeFile
		switch f[2] {
		case "1":
			file = &d.Base
		case "2":
			file = &d.Current
		case "3":
			file = &d.Incoming
		default:
			return nil, os.ErrInvalid
		}
		size, e := git("", "cat-file", "-s", f[1])
		var n int
		if e != nil {
			return nil, e
		}
		if _, e = fmt.Sscan(size, &n); e != nil || n < 0 || n > MaxMergeFile {
			return nil, localfile.ErrTooLarge
		}
		data, e := git("", "cat-file", "blob", f[1])
		if e != nil || len(data) != n {
			return nil, errors.New("Cannot read conflict version")
		}
		*file = MergeFile{f[0], []byte(data)}
	}
	if d.Current.Mode == "" && d.Incoming.Mode == "" {
		return nil, errors.New("Resolve the competing rename with Git")
	}
	d.Disk, e = mergeDisk(root, name)
	if e != nil {
		return nil, e
	}
	d.Revision = fmt.Sprintf("%x", sha256.Sum256([]byte(stages+d.Disk.Mode+string(d.Disk.Data))))
	return d, nil
}

func resolveMergeFile(git gitRunner, root, name string, d *MergeConflict, q GitRequest) error {
	if d.Revision != q.ConflictRevision {
		return errors.New("Conflict changed · review the file again")
	}
	next := d.Disk
	switch q.Mode {
	case "current":
		next = d.Current
	case "incoming":
		next = d.Incoming
	case "result":
		if len(q.Result) > MaxMergeFile {
			return localfile.ErrTooLarge
		}
		if next.Mode == "" {
			next.Mode = d.Current.Mode
			if next.Mode == "" {
				next.Mode = d.Incoming.Mode
			}
		}
		next.Data = q.Result
	default:
		return os.ErrInvalid
	}
	dir, e := os.OpenRoot(root)
	if e != nil {
		return e
	}
	defer dir.Close()
	// Never ask Git to restore a whole tree or remove untracked paths.
	// Publish the one reviewed result under its original file mode.
	check := func(want MergeFile) error {
		disk, err := mergeDisk(root, name)
		if err != nil {
			return err
		}
		if disk.Mode != want.Mode || !bytes.Equal(disk.Data, want.Data) {
			return errors.New("File changed during resolution")
		}
		return nil
	}
	if next.Mode == "" {
		if d.Disk.Mode != "" {
			if e = check(d.Disk); e != nil {
				return e
			}
			if e = dir.Remove(name); e != nil {
				return e
			}
		}
	} else if next.Mode != d.Disk.Mode || !bytes.Equal(next.Data, d.Disk.Data) {
		var id [12]byte
		if _, e = rand.Read(id[:]); e != nil {
			return e
		}
		tmp := filepath.Join(filepath.Dir(name), fmt.Sprintf(".quack-merge-%x", id))
		file, e := dir.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return e
		}
		defer dir.Remove(tmp)
		mode := os.FileMode(0644)
		if st, err := dir.Lstat(name); err == nil {
			mode = st.Mode().Perm()
		}
		if next.Mode == "100755" {
			mode |= 0100
		} else {
			mode &^= 0111
		}
		if _, e = file.Write(next.Data); e == nil {
			e = file.Chmod(mode)
		}
		if e == nil {
			e = file.Sync()
		}
		if e = errors.Join(e, file.Close()); e != nil {
			return e
		}
		if e = check(d.Disk); e != nil {
			return e
		}
		if d.Disk.Mode == "" {
			e = dir.Link(tmp, name)
		} else {
			e = dir.Rename(tmp, name)
		}
		if e != nil {
			return e
		}
	}
	if q.Operation == "ResolveConflict" {
		if e = check(next); e != nil {
			return e
		}
		if _, e = git("", "--literal-pathspecs", "add", "-A", "--", name); e != nil {
			return errors.New("File saved but staging failed · refresh the merge")
		}
	}
	return nil
}
