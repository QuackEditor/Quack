package main

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pkg/sftp"
)

var errNoPython = errors.New("python3 unavailable on the SSH server")
var errSFTPChanged = errors.New("Remote file changed · Ctrl+R to reload and recover edits")

// SFTP v3 timestamps only resolve seconds. Poll with metadata, but retain a
// content digest in downloaded bases (including offline drafts) for saves.
func sftpMeta(info os.FileInfo) sshReply {
	return sshReply{Size: info.Size(), Mtime: info.ModTime().UnixNano(), Rev: fmt.Sprintf("sftp:%d:%d:%d", info.Size(), info.ModTime().Unix(), info.Mode())}
}

func sameSSHRevision(a, b string) bool {
	if a == b {
		return true
	}
	if !strings.HasPrefix(a, "sftp:") {
		return false
	}
	x, _, ax := strings.Cut(a, "/")
	y, _, by := strings.Cut(b, "/")
	return x == y && ax != by
}

func sftpName(name string) bool {
	if _, ok := sshName(name); !ok || !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

// Unlike the Python helper, SFTP has no directory-relative open. Check each
// parent separately and never intentionally traverse links in the project.
func sftpTarget(c *sftp.Client, root, name string, parents bool) (string, error) {
	if !sftpName(name) {
		return "", os.ErrInvalid
	}
	dir := root
	for part := range strings.SplitSeq(path.Dir(name), "/") {
		if part == "." {
			break
		}
		dir = path.Join(dir, part)
		st, err := c.Lstat(dir)
		if parents && errors.Is(err, os.ErrNotExist) {
			if err = c.Mkdir(dir); err != nil {
				return "", err
			}
			st, err = c.Lstat(dir)
		}
		if err != nil {
			return "", err
		}
		if !st.IsDir() {
			return "", os.ErrInvalid
		}
	}
	return path.Join(root, name), nil
}

func sftpList(c *sftp.Client, q sshRequest) (v sshReply, err error) {
	expanded := map[string]bool{}
	for _, name := range q.Expanded {
		expanded[name] = true
	}
	left := sshReplyLimit
	var walk func(string) error
	walk = func(dir string) error {
		items, e := c.ReadDir(path.Join(q.Root, dir))
		if e != nil {
			return e
		}
		slices.SortFunc(items, func(a, b os.FileInfo) int { return strings.Compare(a.Name(), b.Name()) })
		for _, dirs := range []bool{true, false} {
			for _, item := range items {
				if item.IsDir() != dirs || !dirs && !item.Mode().IsRegular() || !sftpName(item.Name()) || strings.Contains(item.Name(), "/") {
					continue
				}
				name := path.Join(dir, item.Name())
				left -= len(name) + 48
				if left < 0 {
					return errSSHTooMuch
				}
				v.Rows = append(v.Rows, sshRow{Name: name, Dir: dirs})
				if dirs && expanded[name] {
					st, err := c.Lstat(path.Join(q.Root, name))
					if err != nil {
						return err
					}
					if !st.IsDir() {
						return os.ErrInvalid
					}
					if e = walk(name); e != nil {
						return e
					}
				}
			}
		}
		return nil
	}
	err = walk("")
	return
}

func sftpStat(c *sftp.Client, file string) (sshReply, error) {
	st, err := c.Lstat(file)
	if err != nil {
		return sshReply{}, err
	}
	if !st.Mode().IsRegular() || st.Size() < 0 {
		return sshReply{}, os.ErrInvalid
	}
	return sftpMeta(st), nil
}

func sftpRead(c *sftp.Client, file string, limit int64, dst io.Writer) (sshReply, error) {
	v, err := sftpStat(c, file)
	if err != nil {
		return v, err
	}
	if v.Size > limit {
		return v, largeDownload(v.Size)
	}
	f, err := c.Open(file)
	if err != nil {
		return v, err
	}
	h := sha256.New()
	_, err = io.CopyN(io.MultiWriter(dst, h), f, v.Size)
	if err = errors.Join(err, f.Close()); err != nil {
		return v, err
	}
	after, err := sftpStat(c, file)
	if err != nil {
		return v, err
	}
	if after.Rev != v.Rev {
		return v, errSFTPChanged
	}
	v.Rev += fmt.Sprintf("/%x", h.Sum(nil))
	return v, nil
}

func sftpSave(c *sftp.Client, file string, q sshRequest, src *tree) (v sshReply, err error) {
	create := q.Op != "save"
	old, e := c.Lstat(file)
	mode := os.FileMode(0600)
	if create {
		if e == nil {
			return v, os.ErrExist
		}
		if !errors.Is(e, os.ErrNotExist) {
			return v, e
		}
	} else {
		if e != nil {
			return v, e
		}
		if old.Mode()&(os.ModeSetuid|os.ModeSetgid) != 0 {
			return v, errors.New("Cannot preserve special permissions over SFTP")
		}
		if !old.Mode().IsRegular() || !sameSSHRevision(sftpMeta(old).Rev, q.Rev) {
			return v, errSFTPChanged
		}
		if _, ok := c.HasExtension("posix-rename@openssh.com"); !ok {
			return v, errors.New("This SFTP server cannot replace files atomically")
		}
		mode = old.Mode().Perm()
	}
	var id [12]byte
	if _, err = rand.Read(id[:]); err != nil {
		return v, err
	}
	tmp := path.Join(path.Dir(file), fmt.Sprintf(".quack-%x", id))
	f, err := c.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY)
	if err != nil {
		return v, err
	}
	defer func() {
		if tmp != "" {
			c.Remove(tmp)
		}
	}()
	h := sha256.New()
	err = f.Chmod(0600)
	if err == nil {
		err = src.stream(io.MultiWriter(f, h))
	}
	if err == nil && !create {
		var st os.FileInfo
		st, err = f.Stat()
		if err == nil {
			a, b := old.Sys().(*sftp.FileStat), st.Sys().(*sftp.FileStat)
			if a.UID != b.UID || a.GID != b.GID {
				err = f.Chown(int(a.UID), int(a.GID))
			}
		}
		if err == nil {
			err = f.Chmod(mode)
		}
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return v, err
	}
	v, err = sftpStat(c, tmp)
	if err != nil {
		return v, err
	}
	if v.Size != int64(q.Size) {
		return v, io.ErrShortWrite
	}
	if create {
		err = c.Rename(tmp, file)
	} else {
		current, e := sftpRead(c, file, old.Size(), io.Discard)
		if e != nil {
			return v, e
		}
		if current.Rev != q.Rev {
			return v, errSFTPChanged
		}
		err = c.PosixRename(tmp, file)
	}
	if err != nil {
		return v, err
	}
	tmp = ""
	v.Rev += fmt.Sprintf("/%x", h.Sum(nil))
	return v, nil
}

func (conn *sshConn) sftpRequest(q sshRequest, dst io.Writer, src *tree) (v sshReply, err error) {
	c := conn.ftp
	switch q.Op {
	case "list":
		return sftpList(c, q)
	case "stats":
		v.Files = map[string]sshReply{}
		for _, name := range q.Files {
			st, e := conn.sftpRequest(sshRequest{Op: "stat", Root: q.Root, Name: name}, nil, nil)
			if e != nil {
				if errors.Is(e, os.ErrNotExist) {
					st.Missing = true
				} else if errors.Is(e, os.ErrPermission) || errors.Is(e, os.ErrInvalid) {
					st.Error = e.Error()
				} else {
					return v, e
				}
			}
			v.Files[name] = st
		}
		return v, nil
	}
	file, err := sftpTarget(c, q.Root, q.Name, q.Parents && q.Op == "newContent")
	if err != nil {
		return v, err
	}
	switch q.Op {
	case "stat":
		return sftpStat(c, file)
	case "read":
		return sftpRead(c, file, q.Limit, dst)
	case "newFile", "newContent", "save":
		return sftpSave(c, file, q, src)
	case "newFolder":
		return v, c.Mkdir(file)
	case "trashReview", "trash":
		return sftpTrash(c, file, q)
	case "rename":
		if !sftpName(q.To) || path.Base(q.To) != q.To {
			return v, os.ErrInvalid
		}
		st, e := c.Lstat(file)
		if e != nil {
			return v, e
		}
		if st.Mode().IsRegular() {
			v = sftpMeta(st)
			v.OldRev = v.Rev
		} else if !st.IsDir() {
			return v, os.ErrInvalid
		}
		dest := path.Join(path.Dir(file), q.To)
		if _, e = c.Lstat(dest); !errors.Is(e, os.ErrNotExist) {
			if e != nil {
				return v, e
			}
			return v, os.ErrExist
		}
		return v, c.Rename(file, dest)
	}
	return v, os.ErrInvalid
}

// SFTP has no desktop Trash. Only move items after the user confirms the
// project-local destination. Never recursively remove a remote tree.
func sftpTrash(c *sftp.Client, file string, q sshRequest) (v sshReply, err error) {
	if q.Name == ".quack-trash" || strings.HasPrefix(q.Name, ".quack-trash/") {
		return v, os.ErrInvalid
	}
	st, err := c.Lstat(file)
	if err != nil {
		return v, err
	}
	if !st.IsDir() && !st.Mode().IsRegular() {
		return v, os.ErrInvalid
	}
	v = sftpMeta(st)
	v.Dir = st.IsDir()
	if q.Op == "trashReview" {
		return v, nil
	}
	if q.Rev != v.Rev {
		return v, errSFTPChanged
	}
	dir := path.Join(q.Root, ".quack-trash")
	info, err := c.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		if err = c.Mkdir(dir); err != nil {
			return v, err
		}
		if err = c.Chmod(dir, 0700); err != nil {
			return v, err
		}
		info, err = c.Lstat(dir)
	}
	if err != nil {
		return v, err
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return v, errors.New("Expected a private .quack-trash directory")
	}
	var id [12]byte
	if _, err = rand.Read(id[:]); err != nil {
		return v, err
	}
	dir = path.Join(dir, fmt.Sprintf("%x", id))
	if err = c.Mkdir(dir); err != nil {
		return v, err
	}
	if err = c.Rename(file, path.Join(dir, path.Base(q.Name))); err != nil {
		c.RemoveDirectory(dir)
	}
	return v, err
}
