package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Scan in fixed-size windows. Carry just enough bytes to catch a match
// spanning two windows, even if a line is as large as the entire file.
func scan(ctx context.Context, t *tree, q []byte, from, to int, hit func(int) bool) error {
	return scanStep(ctx, t, q, from, to, len(q), hit)
}
func scanStep(ctx context.Context, t *tree, q []byte, from, to, step int, hit func(int) bool) error {
	if len(q) == 0 || to-from < len(q) {
		return nil
	}
	const block = 128 * 1024
	buf := make([]byte, min(to-from, block+len(q)))
	at := from
	for at <= to-len(q) {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n := min(len(buf), to-at)
		if err := readWindow(t, at, buf[:n]); err != nil {
			return err
		}
		// In large source files the first letter often occurs thousands
		// of times per window. Try one rarer byte before the full search.
		if n >= 16384 && len(q) > 1 && missingByte(buf[:n], q) {
			at += n - len(q) + 1
			continue
		}
		i := 0
		for i+len(q) <= n {
			p := bytes.Index(buf[i:n], q)
			if p < 0 {
				break
			}
			i += p
			if !hit(at + i) {
				return nil
			}
			i += step
		}
		at += max(i, n-len(q)+1)
	}
	return nil
}
func missingByte(b, q []byte) bool {
	const sample = 256
	if bytes.IndexByte(b[:sample], q[0]) < 0 {
		return false
	}
	for _, c := range q[1:min(len(q), 16)] {
		if bytes.IndexByte(b[:sample], c) < 0 {
			return bytes.IndexByte(b[sample:], c) < 0
		}
	}
	return false
}

func readWindow(t *tree, at int, buf []byte) error {
	var err error
	t.walk(at, at+len(buf), func(s *source, i, j int) bool {
		if s.file != nil {
			_, err = s.readAt(buf[:j-i], i)
		} else {
			copy(buf, s.memory[i:j])
		}
		buf = buf[j-i:]
		return err == nil
	})
	return err
}

// Search backwards from the selection, then wrap to the end. Overlap
// windows so matches crossing a window boundary are still visible.
func findPrevious(t *tree, q []byte, start int) int {
	return previousMatch(context.Background(), t, q, start)
}
func previousMatch(ctx context.Context, t *tree, q []byte, start int) int {
	if len(q) == 0 || len(q) > t.len() {
		return -1
	}
	buf := make([]byte, min(t.len(), 128*1024+len(q)))
	for _, span := range [][2]int{{0, start}, {max(0, start-len(q)+1), t.len()}} {
		for end := span[1]; end-span[0] >= len(q); {
			if ctx.Err() != nil {
				return -1
			}
			at := max(span[0], end-len(buf))
			chunk := buf[:end-at]
			if readWindow(t, at, chunk) != nil {
				return -1
			}
			if i := bytes.LastIndex(chunk, q); i >= 0 {
				return at + i
			}
			end = at + len(q) - 1
		}
	}
	return -1
}
func findNext(t *tree, q []byte, start int) int {
	return nextFileMatch(context.Background(), t, q, start, nil)
}

func nextFileMatch(ctx context.Context, t *tree, q []byte, start int, skip []cursor) int {
	pos := -1
	cb := func(p int) bool {
		for _, c := range skip {
			if p < c.hi() && p+len(q) > c.lo() {
				return true
			}
		}
		pos = p
		return false
	}
	scan(ctx, t, q, start, t.len(), cb)
	if pos < 0 && start > 0 {
		scan(ctx, t, q, 0, min(t.len(), start+len(q)-1), cb)
	}
	return pos
}

type result struct {
	path, preview     string
	pos, length, line int
	group, clipped    bool
	problem           string
}

const maxResults = 3000
const rgLimit = 8 << 20

// Read past both edges of the preview so clipping preserves whole emoji.
const excerptBefore = 18
const excerptSize = 180
const excerptWindow = excerptSize + 2*maxEmojiBytes

func excerpt(b []byte, off int) string {
	off = min(off, len(b))
	start := bytes.LastIndexByte(b[:off], 10) + 1
	end := bytes.IndexByte(b[off:], 10)
	if end < 0 {
		end = len(b) - off
	}
	data := b[start : off+end]
	off -= start
	if asciiOnly(data) {
		lo := max(0, off-excerptBefore)
		return strings.ReplaceAll(string(bytes.TrimSpace(data[lo:min(len(data), lo+excerptSize)])), "\t", " ")
	}
	line := string(data)
	lo, hi := max(0, off-excerptBefore), len(line)
	if lo > 0 || hi > excerptSize {
		i := 0
		for i < lo {
			n := nextUnit(line[i:])
			if i+n > off {
				break
			}
			i += n
		}
		lo = i
		if hi-lo > excerptSize {
			for i < hi {
				n := nextUnit(line[i:])
				if i+n-lo > excerptSize {
					break
				}
				i += n
			}
			hi = i
		}
	}
	return strings.TrimSpace(strings.ReplaceAll(strings.ToValidUTF8(line[lo:hi], "?"), "\t", " "))
}

// rg prefixes names with ./ or .\ depending on the host. Keep ordinary Unix
// paths as slices of the input, even when streaming millions of entries.
func rgName(s string) string {
	return strings.TrimPrefix(filepath.FromSlash(s), "."+string(filepath.Separator))
}

func rgFiles(ctx context.Context, root string, each func(string) bool) error {
	cmd := backgroundCommand(ctx, rgPath(), "--no-config", "--files", "-0", "--", ".")
	cmd.Dir = root
	rd, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err = cmd.Start(); err != nil {
		return err
	}
	r := bufio.NewReader(rd)
	for {
		s, e := r.ReadString(0)
		if e != nil {
			break
		}
		if !each(rgName(s[:len(s)-1])) {
			rd.Close()
			break
		}
	}
	return cmd.Wait()
}

// Git ignore rules only apply to untracked files, but rg applies them to
// every path. Ask the index for just the tracked exceptions, if available.
func ignoredTrackedFiles(ctx context.Context, folder string) map[string]bool {
	data, err := gitCommand(ctx, folder, "ls-files", "-z", "--cached", "--ignored", "--exclude-standard", "--", ".").Output()
	if err != nil || len(data) == 0 {
		return nil
	}
	files := make(map[string]bool)
	for rest := string(data); rest != ""; {
		var name string
		name, rest, _ = strings.Cut(rest, "\x00")
		if strings.HasPrefix(name, ".") || strings.Contains(name, "/.") {
			continue
		}
		if name = filepath.FromSlash(name); filepath.IsLocal(name) {
			files[name] = true
		}
	}
	return files
}

// An index entry can be missing, a submodule, or behind a symlink in the
// working tree. Only visit regular files that rg could have listed.
func visitTrackedFiles(ctx context.Context, folder string, files map[string]bool, each func(string) bool) {
	if len(files) == 0 {
		return
	}
	base, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return
	}
	for name := range files {
		if ctx.Err() != nil {
			return
		}
		path := filepath.Join(base, name)
		if resolved, err := filepath.EvalSymlinks(path); err != nil || resolved != path || regularSize(path) < 0 {
			continue
		}
		if !each(name) {
			return
		}
	}
}

func projectSearch(ctx context.Context, root, query string, dirty map[string]*tree, out chan<- result) {
	searchProject(ctx, root, query, dirty, out, nil)
}

// ripgrep reports UTF-8 match offsets after the signature.
func fileBOM(f *os.File) int {
	var b [len(utf8BOM)]byte
	n, _ := f.ReadAt(b[:], 0)
	return bomSize(b[:n])
}

func searchProject(ctx context.Context, root, query string, dirty map[string]*tree, out chan<- result, remote *sshProject, opts ...matchOptions) {
	o := matchOptions{}
	if len(opts) > 0 {
		o = opts[0]
	}
	defer close(out)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	send := func(r result) bool {
		select {
		case <-ctx.Done():
			return false
		case out <- r:
			return true
		}
	}
	count := 0
	emit := func(name string, pos, length, number int, line string, clipped bool) bool {
		count++
		if !send(result{path: name, pos: pos, length: length, line: number, preview: line, clipped: clipped}) {
			return false
		}
		if count >= maxResults {
			send(result{problem: "First 3,000 matches · refine search"})
			cancel()
			return false
		}
		return true
	}
	localHit := func(name string, pos, length, number int, b []byte, off int) bool {
		off = min(off, len(b))
		start := bytes.LastIndexByte(b[:off], '\n') + 1
		return emit(name, pos, length, number, excerpt(b, off), off-start > excerptBefore && len(bytes.TrimSpace(b[start:off-excerptBefore])) > 0)
	}
	m := o.compile(query)
	searchOne := func(name string, t *tree) {
		line := 1
		err := m.scanWindows(ctx, t, 0, t.len(), &line, func(i, j int) bool {
			start := max(0, i-excerptBefore-maxEmojiBytes)
			b := make([]byte, min(excerptWindow, t.len()-start))
			if readWindow(t, start, b) != nil {
				return false
			}
			return localHit(name, i, j-i, line, b, i-start)
		})
		if err != nil && ctx.Err() == nil {
			send(result{problem: name + ": " + err.Error()})
		}
	}
	// Snapshots are immutable. Never show a stale disk result for these paths,
	// even if the draft has no matches.
	for name, t := range dirty {
		if !o.scoped(name) {
			continue
		}
		searchOne(name, t)
		if ctx.Err() != nil {
			return
		}
	}
	if remote != nil {
		err := remote.search(ctx, query, func(v sshReply) bool {
			if _, ok := dirty[v.Name]; ok {
				return true
			}
			return emit(v.Name, v.Offset, v.Length, v.Line, v.Preview, v.Clipped)
		}, o)
		if err != nil && ctx.Err() == nil {
			send(result{problem: err.Error()})
		}
		return
	}
	folder := root
	if o.Folder != "" {
		if !filepath.IsLocal(o.Folder) {
			return
		}
		folder = filepath.Join(root, o.Folder)
	}
	args := []string{"--no-config", "--null", "--line-buffered", "-H", "-n", "-b", "-o", "-F", "--max-filesize", "8M"}
	if o.IgnoreCase {
		args = append(args, "-i")
	}
	// Let rg shortlist files. Apply precisely the same word boundaries as
	// Find, including combining marks and punctuation at either edge.
	if o.WholeWord {
		args = append(args, "-l")
	}
	cmd := backgroundCommand(ctx, rgPath(), append(args, "-e", query, "--", ".")...)
	cmd.Dir = folder
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	rd, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		send(result{problem: err.Error()})
		return
	}
	r := bufio.NewReaderSize(rd, 64*1024)
	var f *os.File
	var last string
	// Consecutive hits usually belong to the same page. Read it once,
	// keeping exactly the same preview boundaries as a per-hit read.
	var data [8192]byte
	var base, end, skip int
	for ctx.Err() == nil {
		s, e := r.ReadString(0)
		if e != nil {
			break
		}
		name := filepath.Join(o.Folder, rgName(s[:len(s)-1]))
		if o.WholeWord {
			if _, ok := dirty[name]; !ok {
				file, e := openShared(filepath.Join(root, name))
				if e == nil {
					if info, e := file.Stat(); e == nil {
						skip := fileBOM(file)
						src := &source{file: &diskReader{File: file}, size: int(info.Size()) - skip, skip: skip}
						searchOne(name, node(nil, &piece{src: src, hi: src.size}, nil, 0))
					}
					file.Close()
				}
			}
			continue
		}
		line, e := r.ReadString('\n')
		if e != nil {
			break
		}
		if _, ok := dirty[name]; ok {
			continue
		}
		num, rest, _ := strings.Cut(strings.TrimSuffix(line, "\n"), ":")
		number, err := strconv.Atoi(num)
		if err != nil {
			continue
		}
		off, matched, ok := strings.Cut(rest, ":")
		if !ok {
			continue
		}
		n, e := strconv.Atoi(off)
		if e != nil {
			continue
		}
		if name != last {
			if f != nil {
				f.Close()
			}
			last = name
			base, end = 0, 0
			f, _ = openShared(filepath.Join(root, name))
			if f != nil {
				skip = fileBOM(f)
			}
		}
		if f == nil {
			continue
		}
		a := max(0, n-excerptBefore-maxEmojiBytes)
		if a < base || a >= end || (a+excerptWindow > end && end-base == len(data)) {
			l, _ := f.ReadAt(data[:], int64(skip+a))
			base, end = a, a+l
		}
		if !localHit(last, n, len(matched), number, data[a-base:min(a+excerptWindow, end)-base], n-a) {
			break
		}
	}
	if f != nil {
		f.Close()
	}
	err = cmd.Wait()
	var exit *exec.ExitError
	if ctx.Err() != nil {
		return
	}
	if err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		send(result{problem: fmt.Sprintf("rg: %s", strings.TrimSpace(stderr.String()))})
	}
	scanDisk := func(name string, limit int64) bool {
		name = filepath.Join(o.Folder, name)
		if ctx.Err() != nil {
			return false
		}
		if _, skip := dirty[name]; skip {
			return true
		}
		path := root + string(filepath.Separator) + name
		size := regularSize(path)
		if size <= limit {
			return true
		}
		file, e := openShared(path)
		if e != nil {
			return true
		}
		defer file.Close()
		var header [8192]byte
		n, _ := file.ReadAt(header[:], 0)
		if bytes.IndexByte(header[:n], 0) < 0 {
			skip := bomSize(header[:n])
			s := &source{file: &diskReader{File: file}, size: int(size) - skip, skip: skip}
			searchOne(name, node(nil, &piece{src: s, hi: s.size}, nil, 0))
		}
		return true
	}
	// rg needs a whole line in memory. Keep oversized files out of that path.
	// Its listing also accounts for overrides that re-include tracked paths.
	extra := ignoredTrackedFiles(ctx, folder)
	rgFiles(ctx, folder, func(name string) bool {
		delete(extra, name)
		return scanDisk(name, rgLimit)
	})
	visitTrackedFiles(ctx, folder, extra, func(name string) bool { return scanDisk(name, 0) })
}

// Both arguments are lowercased by the caller.
func subsequence(name, query string) bool {
	for _, r := range query {
		i := strings.IndexRune(name, r)
		if i < 0 {
			return false
		}
		_, size := utf8.DecodeRuneInString(name[i:])
		name = name[i+size:]
	}
	return true
}

func quickSearch(ctx context.Context, root, query string, out chan<- result, remote *sshProject) {
	defer close(out)
	q := strings.ToLower(query)
	n := 0
	matches := func(name string) bool { return subsequence(strings.ToLower(name), q) }
	emit := func(name string) bool {
		select {
		case out <- result{path: name, pos: -1}:
			n++
			return n < maxResults
		case <-ctx.Done():
			return false
		}
	}
	var err error
	if remote != nil {
		err = remote.search(ctx, "", func(v sshReply) bool { return !matches(v.Name) || emit(v.Name) })
	} else {
		// Stream ordinary results without waiting for Git. Remember only
		// matching paths, bounded by maxResults, to avoid duplicate rows.
		seen := make(map[string]bool)
		err = rgFiles(ctx, root, func(name string) bool {
			if !matches(name) {
				return true
			}
			seen[name] = true
			return emit(name)
		})
		if err == nil && ctx.Err() == nil && n < maxResults {
			extra := ignoredTrackedFiles(ctx, root)
			for name := range extra {
				if seen[name] || !matches(name) {
					delete(extra, name)
				}
			}
			visitTrackedFiles(ctx, root, extra, emit)
		}
	}
	if err != nil && n == 0 && ctx.Err() == nil && err != io.EOF {
		select {
		case out <- result{problem: err.Error()}:
		case <-ctx.Done():
		}
	}
}
