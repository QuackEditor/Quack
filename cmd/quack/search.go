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
	"slices"
	"strconv"
	"strings"
	"unicode"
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
	previewAt         int
	groups            *replacementGroups
	excluded          bool
	group, clipped    bool
	continues         bool
	recent            uint8 // Quick Open only, higher means more recent
	problem           string
}

const maxResults = 3000
const rgLimit = 8 << 20

// Read past both edges of the preview so clipping preserves whole emoji.
const excerptBefore = 48
const excerptSize = 180
const excerptWindow = excerptSize + 2*maxEmojiBytes

func excerpt(b []byte, off int) string {
	return strings.TrimSpace(matchExcerpt(b, off, 0).preview)
}

// Preserve the exact hit inside the displayed line. Searching the excerpt
// again would highlight the first occurrence on every row of a repeated hit.
func matchExcerpt(b []byte, off, length int) result {
	off = clamp(off, 0, len(b))
	start := bytes.LastIndexByte(b[:off], 10) + 1
	end := bytes.IndexByte(b[off:], 10)
	if end < 0 {
		end = len(b) - off
	}
	data := b[start : off+end]
	off -= start
	lo, hi := max(0, off-excerptBefore), len(data)
	if asciiOnly(data) {
		hi = min(hi, lo+excerptSize)
	} else if lo > 0 || hi > excerptSize {
		line := string(data)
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
	// The preview can fit the entire buffer and still end mid-word.
	// Trim only the partial word after the hit, never the hit itself.
	more := len(bytes.TrimSpace(data[hi:])) > 0
	if more && length > 0 && hi > off+length && data[hi] != ' ' && data[hi] != '\t' {
		tail := data[off+length : hi]
		if space := bytes.LastIndexAny(tail, " \t"); space > len(tail)/2 {
			hi = off + length + space
		}
	}
	before := strings.TrimLeftFunc(strings.ToValidUTF8(string(data[lo:off]), "?"), unicode.IsSpace)
	rest := strings.ToValidUTF8(string(data[off:hi]), "?")
	trimmed := strings.TrimRightFunc(rest, unicode.IsSpace)
	rest = rest[:min(len(rest), max(len(trimmed), length))]
	return result{
		preview: strings.ReplaceAll(before+rest, "\t", " "), previewAt: len(before), length: length,
		clipped: len(bytes.TrimSpace(data[:lo])) > 0, continues: more,
	}
}

// rg prefixes names with ./ or .\ depending on the host. Keep ordinary Unix
// paths as slices of the input, even when streaming millions of entries.
func rgName(s string) string {
	return strings.TrimPrefix(filepath.FromSlash(s), "."+string(filepath.Separator))
}

func rgFiles(ctx context.Context, root string, each func(string) bool) error {
	cmd := backgroundCommand(ctx, rgPath(), "--no-config", "--files", "--sort=path", "-0", "--", ".")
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

func sortedPaths[T any](files map[string]T) []string {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.SortFunc(names, comparePaths)
	return names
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
	for _, name := range sortedPaths(files) {
		if ctx.Err() != nil {
			return
		}
		path := filepath.Join(base, name)
		if resolved, err := resolveProjectPath(base, name); err != nil || resolved != path || regularSize(path) < 0 {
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
	searchSources(ctx, root, query, dirty, out, remote, false, opts...)
}

func searchSources(ctx context.Context, root, query string, dirty map[string]*tree, out chan<- result, remote *sshProject, offline bool, opts ...matchOptions) {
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
	if remote == nil {
		cfg, _ := readProjectSettings(root)
		for _, pattern := range cfg.Exclude {
			if pattern != "" {
				o.Globs += ",!" + pattern
			}
		}
	}
	m := o.compile(query)
	if m.err != nil {
		send(result{problem: m.err.Error()})
		return
	}
	count := 0
	emit := func(name string, pos, length, number int, b []byte, off int) bool {
		// Bound excerpt work even when a regex matched a whole minified line.
		if !o.scoped(name) {
			return true
		}
		start := max(0, off-excerptBefore-maxEmojiBytes)
		r := matchExcerpt(b[start:min(len(b), start+excerptWindow)], off-start, length)
		if m.lines != nil && length <= 4096 {
			r.groups = m.lines.groups(bytes.TrimRight(b, "\r\n"), off, length)
		}
		r.path, r.pos, r.line = name, pos, number
		count++
		if !send(r) {
			return false
		}
		if count >= maxResults {
			send(result{problem: "First 3,000 matches · refine search"})
			cancel()
			return false
		}
		return true
	}
	searchOne := func(name string, t *tree) {
		line := 1
		hit := func(i, j int) bool {
			start := max(0, i-excerptBefore-maxEmojiBytes)
			b := make([]byte, min(excerptWindow, t.len()-start))
			if readWindow(t, start, b) != nil {
				return false
			}
			return emit(name, i, j-i, line, b, i-start)
		}
		var err error
		if o.Regexp && !m.multiline {
			err = m.scanLines(ctx, t, &line, func(pos int, row []byte, lo, hi int) bool {
				return emit(name, pos, hi-lo, line, row, lo)
			})
		} else {
			err = m.scanWindows(ctx, t, 0, t.len(), &line, hit)
		}
		if err != nil && ctx.Err() == nil {
			send(result{problem: name + ": " + err.Error()})
		}
	}
	// Snapshots are immutable. Never show a stale disk result for these paths,
	// even if the draft has no matches.
	for _, name := range sortedPaths(dirty) {
		if !o.scoped(name) {
			continue
		}
		searchOne(name, dirty[name])
		if ctx.Err() != nil {
			return
		}
	}
	if offline {
		return
	}
	if remote != nil {
		if m.multiline {
			send(result{problem: "Multiline search requires a local project"})
			return
		}
		pattern := query
		if o.Regexp {
			pattern = m.lines.python()
		}
		err := remote.search(ctx, pattern, func(v sshReply) bool {
			if _, ok := dirty[v.Name]; ok {
				return true
			}
			// These numbers come from the server. A real match fits the query.
			if v.Offset < 0 || v.Length <= 0 || v.Length > m.span() {
				return true
			}
			preview := v.Preview[:min(len(v.Preview), excerptWindow)]
			return emit(v.Name, v.Offset, v.Length, v.Line, preview, clamp(v.PreviewAt, 0, len(preview)))
		}, o)
		if err != nil && ctx.Err() == nil {
			send(result{problem: err.Error()})
		}
		return
	}
	folder := root
	if o.Folder != "" {
		resolved, err := resolveProjectPath(root, o.Folder)
		if err != nil {
			return
		}
		folder = resolved
	}
	// Sorting keeps the order the same each time. It also decides which files
	// fit within maxResults, so the rows can't just be sorted on arrival.
	args := []string{"--no-config", "--sort=path", "--null", "--line-buffered", "-H", "-n", "-b", "-o", "--max-filesize", "8M"}
	if o.IgnoreCase {
		args = append(args, "-i")
	}
	// Let rg shortlist files. Apply precisely the same word boundaries as
	// Find, including combining marks and punctuation at either edge.
	shortlist := o.WholeWord || o.Regexp
	if shortlist {
		args = append(args, "-l")
	}
	pattern := query
	if o.Regexp {
		pattern = m.lines.shortlist()
		if m.multiline {
			args = append(args, "-U")
			pattern = query
		}
	} else {
		args = append(args, "-F")
	}
	cmd := backgroundCommand(ctx, rgPath(), append(args, "-e", pattern, "--", ".")...)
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
	var last, printed string
	// Consecutive hits usually belong to the same page. Read it once,
	// keeping exactly the same preview boundaries as a per-hit read.
	var data [8192]byte
	var base, end, skip int
	for ctx.Err() == nil {
		s, e := r.ReadString(0)
		if e != nil {
			break
		}
		s = filepath.FromSlash(s[:len(s)-1])
		// When binary data follows a match, ripgrep ends that file with a
		// notice that names it but has no NUL. The next name is on a new line.
		if _, notice, ok := strings.Cut(s, printed); ok && printed != "" {
			if i := strings.Index(notice, "\n."+string(filepath.Separator)); i >= 0 {
				s = notice[i+1:]
			}
		}
		name := filepath.Join(o.Folder, rgName(s))
		if shortlist {
			if _, ok := dirty[name]; !ok && o.scoped(name) {
				file, e := openProjectFile(root, name)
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
		printed = s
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
			f, _ = openProjectFile(root, name)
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
		if !emit(last, n, len(matched), number, data[a-base:min(a+excerptWindow, end)-base], n-a) {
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
		if _, skip := dirty[name]; skip || !o.scoped(name) {
			return true
		}
		path := root + string(filepath.Separator) + name
		size := regularSize(path)
		if size <= limit {
			return true
		}
		file, e := openProjectFile(root, name)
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

// Exact names and paths first, then recent choices, then prefix,
// substring, path and subsequence matches.
func (v result) quickRank(query string) int {
	path := strings.ToLower(v.path)
	name := path[strings.LastIndexAny(path, `/\`)+1:]
	switch {
	case path == query || name == query:
		return -recentLimit - 1 - int(v.recent)
	case v.recent > 0:
		return -int(v.recent)
	case strings.HasPrefix(name, query):
		return 0
	case strings.Contains(name, query):
		return 1
	case strings.Contains(path, query):
		return 2
	}
	return 3
}

func quickSearch(ctx context.Context, root, query string, out chan<- result, remote *sshProject) {
	quickFileSearch(ctx, root, query, out, remote, nil)
}

func quickFileSearch(ctx context.Context, root, query string, out chan<- result, remote *sshProject, recent []string) {
	defer close(out)
	q := strings.ToLower(query)
	// Only promote files found by the normal listing, including tracked
	// exceptions to ignore rules. Keep looking for them past the result cap.
	pending := make(map[string]int, len(recent))
	for i, name := range recent {
		if subsequence(strings.ToLower(name), q) {
			pending[name] = len(recent) - i
		}
	}
	onlyRecent := q == "" && len(recent) > 0
	n := 0
	more := func() bool { return len(pending) > 0 || !onlyRecent && n < maxResults }
	matches := func(name string) bool {
		return pending[name] > 0 || !onlyRecent && n < maxResults && subsequence(strings.ToLower(name), q)
	}
	emit := func(name string) bool {
		select {
		case out <- result{path: name, pos: -1, recent: uint8(pending[name])}:
			delete(pending, name)
			n++
			return more()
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
		if err == nil && ctx.Err() == nil && more() {
			extra := ignoredTrackedFiles(ctx, root)
			for name := range extra {
				if seen[name] || !matches(name) {
					delete(extra, name)
				}
			}
			visitTrackedFiles(ctx, root, extra, func(name string) bool { return !matches(name) || emit(name) })
		}
	}
	if err != nil && n == 0 && ctx.Err() == nil && err != io.EOF {
		select {
		case out <- result{problem: err.Error()}:
		case <-ctx.Done():
		}
	}
}
