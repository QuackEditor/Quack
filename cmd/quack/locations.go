package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// A positive line denotes a one-based text position. Otherwise at is a
// zero-based byte position, including in the hex editor.
type jumpTarget struct {
	line, column, at int
	symbol           *lspbridge.Position // found once its line is indexed
}

type pendingJump struct {
	doc    *document
	target jumpTarget
	from   location
}

func parsePosition(text string) (jumpTarget, bool) {
	line, column, hasColumn := strings.Cut(text, ":")
	n, err := strconv.Atoi(line)
	if err != nil || n < 1 {
		return jumpTarget{}, false
	}
	col := 1
	if hasColumn {
		col, err = strconv.Atoi(column)
		if err != nil || col < 1 {
			return jumpTarget{}, false
		}
	}
	return jumpTarget{line: n, column: col}, true
}

func (a *app) lineTarget() (jumpTarget, bool) {
	text := strings.TrimSpace(a.field.text)
	d := a.doc()
	if p, ok := strings.CutSuffix(text, "%"); ok {
		v, err := strconv.ParseUint(p, 10, 8)
		if err != nil || v > 100 {
			return jumpTarget{}, false
		}
		size := d.root.len()
		return jumpTarget{at: size/100*int(v) + size%100*int(v)/100}, true
	}
	if d.binary() {
		n, err := strconv.ParseUint(strings.TrimPrefix(strings.ToLower(text), "0x"), 16, 63)
		return jumpTarget{at: int(n)}, err == nil && n < uint64(d.root.len())
	}
	return parsePosition(text)
}

func (d *document) boundary(at int) int {
	at = clamp(at, 0, d.root.len())
	if !d.binary() && (d.root.insideCharacter(at) || d.root.at(at) == '\n' && d.root.at(at-1) == '\r') {
		return d.root.prev(at)
	}
	return at
}

func (a *app) gotoPosition(line, col int) {
	a.goTo(jumpTarget{line: line, column: col}, a.location())
}

// Edits can shift the original index boundary. Check piece metadata only,
// without reading any of the unindexed bytes.
func (d *document) indexedThrough(at int) bool {
	return d.root.walk(0, min(d.root.len(), at+1), func(src *source, _, end int) bool {
		return src != d.src || end <= initialPages*pageSize
	})
}

func (a *app) goTo(target jumpTarget, from location) {
	d := a.doc()
	if d == nil {
		return
	}
	a.closeHunk()
	a.target, d.pending = nil, -1
	if d.src != nil && d.src.ready != nil {
		at := target.at
		if target.line > 0 && target.line <= d.root.lines() {
			at = d.root.offset(target.line-1, target.column-1, d.indent.size())
		}
		if target.line > d.root.lines() || !d.indexedThrough(at) {
			if from.name != a.activeName() {
				a.remember(from)
				from = location{}
			}
			a.target = &pendingJump{d, target, from}
			a.notice = "" // Show the existing indexing indicator.
			return
		}
	}
	a.land(target)
	a.remember(from)
}

func (a *app) finishJump(d *document, err error) {
	if p := a.target; p != nil && p.doc == d {
		a.target = nil
		if err == nil && a.doc() == d {
			a.land(p.target)
			a.remember(p.from)
		}
	}
}

func (a *app) land(target jumpTarget) {
	d := a.doc()
	if d.binary() {
		a.editorList() // update the grid before converting bytes to rows
		d.set(point(clamp(target.at, 0, max(0, d.root.len()-1))))
		a.revealJump(d.hexOffset() / d.hexCols)
	} else {
		at := target.at
		if target.line > 0 {
			row := clamp(target.line-1, 0, d.root.lines()-1)
			at = d.root.offset(row, target.column-1, d.indent.size())
		}
		if target.symbol != nil {
			if pos, ok := lspOffset(d.root, *target.symbol); ok {
				at = pos
			}
		}
		if a.handlers == &wrappedEditor && a.deferWrap(at, &target, nil) {
			return
		}
		d.rememberSelection()
		d.set(point(d.boundary(at)))
		a.revealJump(d.root.prefix(d.main().Head).lines)
	}
}

// A leading @ searches the current draft. Keep @ in directory names and
// filenames such as icon@2x.png when there is no trailing symbol.
func quickSymbol(text string) (string, string, bool) {
	i := strings.LastIndexByte(text, '@')
	if i <= 0 || text[0] == '@' || strings.ContainsAny(text[i+1:], "/\\.:") {
		return "", "", false
	}
	return text[:i], strings.TrimSpace(text[i+1:]), true
}

// Keep the same file results while entering :line:column or @symbol. In particular,
// do not restart a remote file listing on every digit.
func quickPattern(text string) string {
	if name, _, ok := quickSymbol(text); ok {
		return name
	}
	s := strings.TrimSuffix(text, ":")
	if name, p, ok := parseLocation(s); ok && p.line > 0 {
		return name
	}
	return s
}

func (a *app) searchChanged(before string) {
	if a.quick && !a.quickSymbols && before != "" && a.search.text != "" && quickPattern(before) == quickPattern(a.search.text) {
		a.paint = true
		return
	}
	a.scheduleSearch()
}

func parseLocation(text string) (string, jumpTarget, bool) {
	text = strings.TrimSpace(text)
	i := strings.LastIndexByte(text, ':')
	if i <= 0 {
		return "", jumpTarget{}, false
	}
	name, pos := text[:i], text[i+1:]
	if hex, ok := strings.CutPrefix(pos, "0x"); ok {
		n, err := strconv.ParseUint(hex, 16, 63)
		return name, jumpTarget{at: int(n)}, err == nil
	}
	if j := strings.LastIndexByte(name, ':'); j > 0 {
		if _, err := strconv.Atoi(name[j+1:]); err == nil {
			name, pos = name[:j], text[j+1:]
		}
	}
	target, ok := parsePosition(pos)
	return name, target, ok
}

// A project-relative name can still point outside the tree via a symlink.
func (a *app) resolveProjectPath(name string) (string, error) {
	root, rel, r, err := a.fileTarget(name)
	if err != nil {
		return "", err
	}
	if r != nil {
		return "", errors.New("Expected a local folder")
	}
	return resolveProjectPath(root, rel)
}
func checkRegular(path string) error {
	st, err := os.Stat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() {
		return errors.New("only regular files can be opened")
	}
	return nil
}

// Resolve absolute in-project links first, then confine the actual open
// in case a parent directory was replaced after resolution.
func openProjectFile(dir, name string) (*os.File, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	path, err := resolveInRoot(root, name)
	if err != nil {
		return nil, err
	}
	if err := checkRegular(path); err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return nil, err
	}
	f, err := os.OpenInRoot(root, rel)
	if err != nil {
		return nil, err
	}
	if runtime.GOOS != "windows" {
		return f, nil
	}
	// The long-lived reader must allow rename/delete on Windows.
	defer f.Close()
	shared, err := openShared(path)
	if err != nil {
		return nil, err
	}
	a, e1 := f.Stat()
	b, e2 := shared.Stat()
	if e1 != nil || e2 != nil || !os.SameFile(a, b) {
		shared.Close()
		return nil, errFileChanged
	}
	return shared, nil
}

func resolveProjectPath(dir, name string) (string, error) {
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", err
	}
	return resolveInRoot(root, name)
}

func resolveInRoot(root, name string) (string, error) {
	if !filepath.IsLocal(name) {
		return "", errors.New("path outside project")
	}
	path, err := filepath.EvalSymlinks(filepath.Join(root, name))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil {
		return "", err
	}
	if !filepath.IsLocal(rel) {
		return "", errors.New("path resolves outside project")
	}
	return path, nil
}

func (s *session) checkProjectFile(name string) error {
	if !filepath.IsLocal(name) {
		return errors.New("path outside project")
	}
	root, rel, r, err := s.fileTarget(name)
	if err != nil {
		return err
	}
	if r != nil {
		_, err := s.stat(name)
		return err
	}
	// A stale Git listing can contain many missing names. Only resolve
	// symlink components for the file we are about to open.
	info, err := os.Stat(filepath.Join(root, rel))
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("not a regular file")
	}
	_, err = resolveProjectPath(root, rel)
	return err
}

func (s *session) projectFile(name string) bool {
	return s.checkProjectFile(name) == nil
}

func (a *app) openLocation(text string) {
	name, target, ok := parseLocation(text)
	if !ok || !a.projectFile(name) {
		a.message("Expected a project file with line:column or 0x offset")
		return
	}
	name = filepath.Clean(name)
	from := a.location()
	if name != a.activeName() || a.doc() == nil || a.revision != nil {
		a.openMode(name, true)
	}
	d := a.doc()
	if d == nil || name != a.activeName() {
		return
	}
	if (target.line == 0) != d.binary() || d.binary() && target.at >= d.root.len() {
		a.remember(from)
		a.message("Invalid location for this file")
		return
	}
	a.goTo(target, from)
}
