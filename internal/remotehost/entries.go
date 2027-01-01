package remotehost

import (
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Duplicate and Trash operate on the server's saved files. Never follow a
// link, overwrite an existing destination, or turn a failed trash into unlink.
func Entry(root string, q Request) (string, error) {
	name, err := nativeName(q.Target)
	if err != nil {
		return "", err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", err
	}
	defer dir.Close()
	parent := filepath.Dir(filepath.Join(root, name))
	if actual, e := filepath.EvalSymlinks(parent); e != nil || actual != parent {
		return "", os.ErrInvalid
	}
	info, err := dir.Lstat(name)
	if err != nil {
		return "", err
	}
	if info.IsDir() != q.Directory || (!info.IsDir() && !info.Mode().IsRegular()) {
		return "", errors.New("File or folder changed")
	}
	switch q.Op {
	case "duplicate":
		to, e := nativeName(q.To)
		if e != nil || filepath.Dir(to) != filepath.Dir(name) || to == name {
			return "", os.ErrInvalid
		}
		return "", duplicateEntry(dir, name, to)
	case "trash-review", "trash":
		// Use the system Trash only. A headless host may not have one.
		var program string
		if runtime.GOOS == "darwin" {
			program = "/usr/bin/trash"
		} else if runtime.GOOS != "windows" {
			for _, bin := range []string{"/usr/bin/gio", "/usr/local/bin/gio"} {
				if f, e := os.Stat(bin); e == nil && f.Mode().IsRegular() {
					program = bin
					break
				}
			}
		}
		if program == "" {
			return "", errors.New("No supported system Trash on this host")
		}
		if _, e := os.Stat(program); e != nil {
			return "", e
		}
		rev := fmt.Sprintf("%s:%s:%v", program, metadataFor(info).Rev, info.Sys())
		if q.Op == "trash-review" {
			return rev, nil
		}
		if q.Revision == "" || q.Revision != rev {
			return "", errors.New("Remote item changed · review it again")
		}
		args := []string{filepath.Join(root, name)}
		if strings.HasSuffix(program, "gio") {
			args = append([]string{"trash", "--"}, args...)
		}
		if err := exec.Command(program, args...).Run(); err != nil {
			return "", errors.New("Could not move the item to the remote Trash")
		}
		return "", nil
	}
	return "", os.ErrInvalid
}

func duplicateEntry(root *os.Root, src, dst string) error {
	info, err := root.Lstat(src)
	if err != nil {
		return err
	}
	if info.IsDir() {
		children, err := fs.ReadDir(root.FS(), filepath.ToSlash(src))
		if err != nil {
			return err
		}
		if err = root.Mkdir(dst, 0700); err != nil {
			return err
		}
		for _, child := range children {
			if strings.EqualFold(child.Name(), ".git") {
				continue
			}
			if err = duplicateEntry(root, filepath.Join(src, child.Name()), filepath.Join(dst, child.Name())); err != nil {
				return fmt.Errorf("Incomplete copy in %s · %w", dst, err)
			}
		}
		return nil
	}
	if !info.Mode().IsRegular() {
		return errors.New("Only regular files and folders can be duplicated")
	}
	in, err := root.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := filepath.Join(filepath.Dir(dst), ".quack-copy-"+rand.Text())
	out, err := root.OpenFile(tmp, os.O_EXCL|os.O_CREATE|os.O_WRONLY, info.Mode().Perm()&0700)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	_, err = io.CopyN(out, in, info.Size())
	if err == nil {
		err = out.Sync()
	}
	if err = errors.Join(err, out.Close()); err != nil {
		return err
	}
	if after, e := in.Stat(); e != nil || !os.SameFile(info, after) || metadataFor(info).Rev != metadataFor(after).Rev {
		return errors.New("Source changed during copy")
	}
	return root.Link(tmp, dst)
}
