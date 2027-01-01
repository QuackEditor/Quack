package remotehost

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Native implementation of the editor's streamed file protocol. In
// particular, no project path from the wire is ever passed to a shell.
type fileRequest struct {
	Settings                       bool
	Op, Root, Name, To, Rev, Query string
	Parents                        bool
	Size, Limit                    int64
	Before, Window                 int
	Files, Expanded                []string
	Options                        struct {
		Folder                        string
		WholeWord, IgnoreCase, Regexp bool
	}
}
type metadata struct {
	Rev, OldRev string
	Size, Mtime int64
	Error       string
	Missing     bool
}
type fileRow struct {
	Name string
	Dir  bool
}
type filePipe struct {
	reader *bufio.Reader
	writer io.Writer
	enc    *json.Encoder
	root   *os.Root
}

func metadataFor(info os.FileInfo) metadata {
	return metadata{Rev: fmt.Sprintf("%d-%d-%d", info.ModTime().UnixNano(), info.Size(), info.Mode()), Size: info.Size(), Mtime: info.ModTime().UnixNano()}
}
func errorReply(err error) metadata {
	return metadata{Error: err.Error(), Missing: errors.Is(err, os.ErrNotExist)}
}
func nativeName(name string) (string, error) {
	path := filepath.FromSlash(name)
	for part := range strings.SplitSeq(name, "/") {
		if strings.EqualFold(part, ".git") {
			return "", os.ErrInvalid
		}
	}
	if !filepath.IsLocal(path) || path == "." || filepath.ToSlash(filepath.Clean(path)) != name {
		return "", os.ErrInvalid
	}
	return path, nil
}
func (p *filePipe) stat(name string) (metadata, error) {
	path, err := nativeName(name)
	if err != nil {
		return metadata{}, err
	}
	info, err := p.root.Lstat(path)
	if err != nil {
		return metadata{}, err
	}
	if !info.Mode().IsRegular() {
		return metadata{}, errors.New("Expected regular file")
	}
	return metadataFor(info), nil
}
func (p *filePipe) list(dir string, expanded []string, rows *[]fileRow) error {
	items, err := fs.ReadDir(p.root.FS(), dir)
	if err != nil {
		return err
	}
	for _, dirs := range []bool{true, false} {
		for _, item := range items {
			if item.IsDir() != dirs || item.Name() == ".git" || item.Type()&os.ModeSymlink != 0 {
				continue
			}
			name := filepath.ToSlash(filepath.Join(dir, item.Name()))
			*rows = append(*rows, fileRow{name, dirs})
			if dirs && slices.Contains(expanded, name) {
				if err = p.list(name, expanded, rows); err != nil {
					return err
				}
			}
		}
	}
	return nil
}
func (p *filePipe) read(name string, q fileRequest) error {
	f, err := p.root.Open(name)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return os.ErrInvalid
	}
	meta := metadataFor(info)
	if err = p.enc.Encode(meta); err != nil || meta.Size > q.Limit {
		return err
	}
	if _, err = io.CopyN(p.writer, f, meta.Size); err != nil {
		return io.ErrUnexpectedEOF
	}
	after, err := p.stat(q.Name)
	if err != nil || after.Rev != meta.Rev {
		return errors.New("Remote file changed during download")
	}
	if q.Settings {
		return p.enc.Encode(struct {
			metadata
			Settings map[string][]byte
		}{after, p.settings(name)})
	}
	return p.enc.Encode(after)
}
func (p *filePipe) save(name string, q fileRequest) error {
	if q.Size < 0 {
		return os.ErrInvalid
	}
	create := q.Op == "newContent"
	if create && q.Parents {
		if err := p.root.MkdirAll(filepath.Dir(name), 0755); err != nil {
			return err
		}
	}
	check := func() error {
		info, err := p.stat(q.Name)
		if create {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return os.ErrExist
		}
		if err != nil {
			return err
		}
		if info.Rev != q.Rev {
			return errors.New("Remote file changed · refresh before saving")
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	var id [12]byte
	if _, err := rand.Read(id[:]); err != nil {
		return err
	}
	tmp := filepath.Join(filepath.Dir(name), fmt.Sprintf(".quack-%x", id))
	f, err := p.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer p.root.Remove(tmp)
	if err = p.enc.Encode(metadata{}); err != nil {
		f.Close()
		return err
	}
	n, err := io.CopyN(f, p.reader, q.Size)
	if n != q.Size {
		f.Close()
		return io.ErrUnexpectedEOF
	}
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err != nil {
		return err
	}
	if err = check(); err != nil {
		return err
	}
	if create {
		err = p.root.Link(tmp, name)
	} else {
		err = p.root.Rename(tmp, name)
	}
	if err != nil {
		return err
	}
	meta, err := p.stat(q.Name)
	if err != nil {
		return err
	}
	return p.enc.Encode(meta)
}
func (p *filePipe) request(q fileRequest) error {
	switch q.Op {
	case "list":
		var rows []fileRow
		if err := p.list(".", q.Expanded, &rows); err != nil {
			return err
		}
		return p.enc.Encode(struct{ Rows []fileRow }{rows})
	case "stats":
		files := map[string]metadata{}
		for _, name := range q.Files {
			m, err := p.stat(name)
			if err != nil {
				m = errorReply(err)
			}
			files[name] = m
		}
		return p.enc.Encode(struct{ Files map[string]metadata }{files})
	case "search":
		return p.search(q)
	case "watch":
		return p.watch(q)
	}
	name, err := nativeName(q.Name)
	if err != nil {
		return err
	}
	var m metadata
	switch q.Op {
	case "stat":
		m, err = p.stat(q.Name)
	case "read":
		return p.read(name, q)
	case "newContent", "save":
		return p.save(name, q)
	case "newFolder":
		err = p.root.Mkdir(name, 0755)
	case "newFile":
		var f *os.File
		f, err = p.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err == nil {
			err = f.Close()
		}
	case "rename":
		base, e := nativeName(q.To)
		if e != nil || filepath.Base(base) != base {
			return os.ErrInvalid
		}
		dest := filepath.Join(filepath.Dir(name), base)
		if _, e = p.root.Lstat(dest); !errors.Is(e, os.ErrNotExist) {
			return os.ErrExist
		}
		old, _ := p.stat(q.Name)
		if err = p.root.Rename(name, dest); err == nil {
			m, _ = p.stat(filepath.ToSlash(dest))
			m.OldRev = old.Rev
		}
	default:
		return os.ErrInvalid
	}
	if err != nil {
		return err
	}
	return p.enc.Encode(m)
}
func (p *filePipe) search(q fileRequest) error {
	expr := regexp.QuoteMeta(q.Query)
	if q.Options.Regexp {
		expr = q.Query
	}
	if q.Options.IgnoreCase {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return err
	}
	word := func(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	start := "."
	if q.Options.Folder != "" {
		if _, err = nativeName(q.Options.Folder); err != nil {
			return err
		}
		start = q.Options.Folder
	}
	err = fs.WalkDir(p.root.FS(), start, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if name != start && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		if q.Query == "" {
			return p.enc.Encode(struct {
				Name   string
				Offset int
			}{name, -1})
		}
		info, err := d.Info()
		if err != nil || info.Size() > 8<<20 {
			return nil
		}
		f, err := p.root.Open(filepath.FromSlash(name))
		if err != nil {
			return nil
		}
		b, err := io.ReadAll(io.LimitReader(f, 8<<20))
		f.Close()
		if err != nil || bytes.IndexByte(b, 0) >= 0 {
			return nil
		}
		b = bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf})
		offset, number := 0, 1
		for line := range bytes.SplitSeq(b, []byte{'\n'}) {
			line = bytes.TrimSuffix(line, []byte{'\r'})
			for _, at := range re.FindAllIndex(line, -1) {
				if at[0] == at[1] {
					continue
				}
				if q.Options.WholeWord {
					l, _ := utf8.DecodeLastRune(line[:at[0]])
					r, _ := utf8.DecodeRune(line[at[1]:])
					if word(l) || word(r) {
						continue
					}
				}
				start := max(0, at[0]-max(0, q.Before))
				end := min(len(line), start+min(max(q.Window, 0), 8192))
				if err := p.enc.Encode(struct {
					Name                            string
					Offset, Length, Line, PreviewAt int
					Preview                         []byte
				}{name, offset + at[0], at[1] - at[0], number, at[0] - start, line[start:end]}); err != nil {
					return err
				}
			}
			next := bytes.IndexByte(b[offset:], '\n')
			if next < 0 {
				break
			}
			offset += next + 1
			number++
		}
		return nil
	})
	if err != nil {
		return err
	}
	return p.enc.Encode(struct{ Done bool }{true})
}
func (p *filePipe) watch(q fileRequest) error {
	fingerprint := func(q fileRequest) string {
		h := sha256.New()
		for _, name := range append(slices.Clone(q.Files), append(slices.Clone(q.Expanded), ".")...) {
			if info, err := p.root.Stat(filepath.FromSlash(name)); err == nil {
				fmt.Fprintln(h, name, metadataFor(info).Rev)
			}
		}
		return string(h.Sum(nil))
	}
	changes := make(chan fileRequest)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(changes)
		dec := json.NewDecoder(p.reader)
		for {
			var v fileRequest
			if dec.Decode(&v) != nil {
				return
			}
			select {
			case changes <- v:
			case <-done:
				return
			}
		}
	}()
	last := fingerprint(q)
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		select {
		case next, ok := <-changes:
			if !ok {
				return io.EOF
			}
			q = next
			last = fingerprint(q)
		case <-tick.C:
			if v := fingerprint(q); v != last {
				last = v
				if err := p.enc.Encode(struct{ Changed bool }{true}); err != nil {
					return err
				}
			}
		}
	}
}
func Files(in io.Reader, out io.Writer) error {
	p := filePipe{reader: bufio.NewReaderSize(in, 4<<20), writer: out, enc: json.NewEncoder(out)}
	var root string
	defer func() {
		if p.root != nil {
			p.root.Close()
		}
	}()
	for {
		line, err := p.reader.ReadSlice('\n')
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		var q fileRequest
		if err = json.Unmarshal(line, &q); err != nil {
			return err
		}
		if p.root == nil {
			root = q.Root
			name := root
			if runtime.GOOS == "windows" && len(name) > 3 && name[0] == '/' && name[2] == ':' {
				name = name[1:]
			}
			name = filepath.FromSlash(name)
			if !filepath.IsAbs(name) {
				return os.ErrInvalid
			}
			p.root, err = os.OpenRoot(name)
			if err != nil {
				return p.enc.Encode(errorReply(err))
			}
		}
		if q.Root != root {
			return os.ErrInvalid
		}
		if err = p.request(q); err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) || errors.Is(err, io.EOF) {
				return err
			}
			if err = p.enc.Encode(errorReply(err)); err != nil {
				return err
			}
		}
	}
}

func (p *filePipe) settings(name string) map[string][]byte {
	names := []string{".quack/settings.json"}
	dir := filepath.Dir(name)
	for i := 0; i < 32; i++ {
		names = append(names, filepath.Join(dir, ".editorconfig"))
		if dir == "." {
			break
		}
		dir = filepath.Dir(dir)
	}
	settings := map[string][]byte{}
	remaining := int64(1 << 20)
	for _, path := range names {
		info, err := p.root.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Size() > remaining {
			continue
		}
		f, err := p.root.Open(path)
		if err != nil {
			continue
		}
		b, err := io.ReadAll(io.LimitReader(f, remaining+1))
		f.Close()
		if err == nil && int64(len(b)) <= remaining {
			settings[filepath.ToSlash(path)] = b
			remaining -= int64(len(b))
		}
	}
	return settings
}
