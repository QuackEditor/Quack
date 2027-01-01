package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/localfile"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

// Compact the log against the last successful save. Shared pieces retain
// their original source offsets across insert, delete, undo and redo.
type delta struct {
	At, Remove              int
	Add, Before, Old, After []byte
	Digest                  []byte `json:",omitempty"`
}

// Bytes kept on each side of an edit, fewer only at the ends of the file.
const deltaContext = 24

func diff(base, now *tree) []delta {
	var edits []delta
	compare(base, now, func(a, x, b, y int, add []byte) bool {
		if add == nil {
			add = now.read(b, y)
		}
		d := delta{At: a, Remove: x - a, Add: add, Before: base.read(a-deltaContext, a), Old: base.read(a, min(x, a+64)), After: base.read(x, x+deltaContext)}
		if x-a > 64 {
			d.Digest = digest(base, a, x)
		}
		if !bytes.Equal(d.Old, d.Add) || d.Remove > 64 {
			edits = append(edits, d)
		}
		return true
	})
	return edits
}

// diffChanged is diff for a file that was written in place since it was opened.
// The old text at an edit can no longer be read, so take it from the last log.
// An edit that is not in there gets none and is not relocated later.
func diffChanged(base, now *tree, last []delta) []delta {
	var edits []delta
	compare(base, now, func(a, x, b, y int, add []byte) bool {
		for len(last) > 0 && last[0].At < a {
			last = last[1:]
		}
		d := delta{At: a, Remove: x - a}
		if len(last) > 0 && last[0].At == a && last[0].Remove == x-a {
			d = last[0]
		}
		if add == nil {
			add = now.read(b, y)
		}
		d.Add = add
		edits = append(edits, d)
		return true
	})
	return edits
}

// compare visits each range [a, x) of base replaced by [b, y) of now, and
// passes the new bytes when it has them at hand. Returning false stops it.
func compare(base, now *tree, visit func(a, x, b, y int, add []byte) bool) bool {
	if base == now {
		return true
	}
	type ref struct{ i, j, at int }
	old := map[*source][]ref{}
	pos := 0
	base.walk(0, base.len(), func(s *source, i, j int) bool {
		old[s] = append(old[s], ref{i, j, pos})
		pos += j - i
		return true
	})
	var prev []byte
	a, b := 0, 0
	gap := func(x, y int) bool {
		if a == x && b == y {
			return true
		}
		// If the gap is exactly the preceding memory piece, we already
		// have its immutable bytes. Avoid another walk from the root.
		add := prev
		if y != pos || len(add) != y-b {
			add = nil
		}
		return visit(a, x, b, y, add)
	}
	pos = 0
	return now.walk(0, now.len(), func(s *source, i, j int) bool {
		spans := old[s]
		for len(spans) > 0 && spans[0].j <= i {
			spans = spans[1:]
		}
		old[s] = spans
		for _, o := range spans {
			if o.i >= j {
				break
			}
			lo, hi := max(i, o.i), min(j, o.j)
			x, y := o.at+lo-o.i, pos+lo-i
			if !gap(x, y) {
				return false
			}
			a = x + hi - lo
			b = y + hi - lo
		}
		prev = nil
		if s.memory != nil {
			prev = s.memory[i:j]
		}
		pos += j - i
		return true
	}) && gap(base.len(), now.len())
}
func digest(t *tree, a, b int) []byte {
	h := sha256.New()
	for a < b {
		end := min(a+128*1024, b)
		h.Write(t.read(a, end))
		a = end
	}
	return h.Sum(nil)
}
func (d delta) matches(t *tree, p int) bool {
	if p < len(d.Before) || p > t.len() || d.Remove < 0 || d.Remove > t.len()-p {
		return false
	}
	end := p + d.Remove
	return bytes.Equal(t.read(p-len(d.Before), p), d.Before) && bytes.Equal(t.read(p, p+len(d.Old)), d.Old) &&
		bytes.Equal(t.read(end, end+len(d.After)), d.After) && (len(d.Digest) == 0 || bytes.Equal(digest(t, p, end), d.Digest))
}
func (d delta) locate(t *tree, same bool) int {
	if same && d.matches(t, d.At) {
		return d.At
	}
	pos := -1
	d.find(t, func(p int) bool {
		if pos >= 0 {
			pos = -1
			return false
		}
		pos = p
		return true
	})
	return pos
}

// find visits each place that still has the text from before the edit with its
// context, including overlapping ones. Returning false stops it.
func (d delta) find(t *tree, visit func(int) bool) error {
	needle := bytes.Join([][]byte{d.Before, d.Old}, nil)
	if d.Remove <= 64 {
		needle = append(needle, d.After...)
	}
	return scanStep(context.Background(), t, needle, 0, t.len(), 1, func(hit int) bool {
		p := hit + len(d.Before)
		return !d.matches(t, p) || visit(p)
	})
}

// Each search for the old text of an edit reads the file to its end. Thousands
// of edits in a large file would block the window for minutes.
const maxSearchedBytes = 2 << 30 // takes a few seconds

func searchable(log []delta, t *tree) bool {
	return int64(len(log))*int64(t.len()) <= maxSearchedBytes
}
func (d *document) recover(log []delta, same bool) {
	d.recoverFrom(log, same, d.root, 0)
}

// recoverFrom applies the edits it finds a place for, and returns them with
// that place.
func (d *document) recoverFrom(log []delta, same bool, base *tree, skip int) []delta {
	high := base.len()
	search := searchable(log, base)
	var ops []change
	var found []delta
	for i := len(log) - 1; i >= 0; i-- {
		entry := log[i]
		pos := -1
		if d.binary() {
			// Binary offsets are significant. Only replay a fixed-width
			// overwrite if the bytes and their context still match here.
			if entry.Remove == len(entry.Add) && (same || len(entry.Old) > 0) && entry.matches(d.root, entry.At) {
				pos = entry.At
			}
		} else if search || same && entry.matches(base, entry.At) {
			pos = entry.locate(base, same)
		}
		if pos < 0 || pos+entry.Remove > high {
			d.conflict = append(d.conflict, entry)
			continue
		}
		ops = append(ops, change{max(0, pos-skip), max(0, pos+entry.Remove-skip), string(entry.Add)})
		high = pos
		entry.At = max(0, pos-skip)
		found = append(found, entry)
	}
	d.apply(ops, false)
	slices.Reverse(found)
	return found
}
func sameFile(a, b os.FileInfo) bool {
	if before, ok := a.(*sshFile); ok {
		after, ok := b.(*sshFile)
		return ok && before.project == after.project && before.rev == after.rev
	}
	return a != nil && b != nil && os.SameFile(a, b) && a.Size() == b.Size() && a.ModTime() == b.ModTime()
}
func (d *document) save() error {
	if d.binary() && d.root.len() != d.src.size {
		return errors.New("binary edits must preserve file length")
	}
	if !d.dirty() {
		return nil
	}
	if len(d.conflict) > 0 {
		return errors.New("unresolved edits · save skipped")
	}
	if f, ok := d.disk.(*sshFile); ok {
		return f.save(d)
	}
	var path string
	var err error
	if d.projectRoot != "" {
		var name string
		name, err = filepath.Rel(d.projectRoot, d.path)
		if err == nil {
			path, err = resolveProjectPath(d.projectRoot, name)
		}
	} else {
		path, err = filepath.EvalSymlinks(d.path)
	}
	if err != nil {
		return err
	}
	saved, err := d.writeFile(path)
	if err != nil {
		return err
	}
	d.disk = saved
	d.saved, d.savedBOM = d.root, d.bom
	d.lastType = time.Time{}
	return nil
}
func atomicWrite(path string, mode os.FileMode, write func(io.Writer) error, beforeRename func() error) error {
	return stagedWrite(path, func(f *os.File) error {
		if err := write(f); err != nil {
			return err
		}
		return f.Chmod(mode)
	}, func(tmp string) error {
		if beforeRename != nil {
			if err := beforeRename(); err != nil {
				return err
			}
		}
		return replaceFile(tmp, path)
	})
}

func stagedWrite(path string, prepare func(*os.File) error, publish func(string) error) (err error) {
	f, err := os.CreateTemp(filepath.Dir(path), ".quack-*")
	if err != nil {
		return err
	}
	defer func() {
		var kept *originalKept
		if !errors.As(err, &kept) {
			os.Remove(f.Name())
		}
	}()
	err = prepare(f)
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return publish(f.Name())
}

type tab struct {
	offline          string
	owner            *editorGroup
	parked           map[*editorGroup]*editorView
	Pinned           bool `json:",omitempty"`
	Name             string
	RawName          []byte   `json:",omitempty"` // when JSON cannot hold the name
	Preview          bool     `json:",omitempty"`
	Untitled         bool     `json:",omitempty"` // never saved, Name is only a label
	Title            string   `json:",omitempty"` // first line of an unnamed tab
	BOM              bool     `json:",omitempty"`
	NewBOM           *bool    `json:",omitempty"` // unsaved encoding choice
	Binary           bool     `json:",omitempty"`
	ASCII            bool     `json:",omitempty"`
	Folds            *foldSet `json:",omitempty"`
	Row, Col         position
	Carets           []cursor
	CursorDeltas     []byte  `json:",omitempty"`
	Edits, Conflicts []delta `json:",omitempty"`
	Stamp, Size      int64
	SSHRevision      string `json:",omitempty"`
	Accepted         int64  `json:",omitempty"` // download size the user agreed to
	Used             int    `json:",omitempty"` // the tab selected last has the highest
	doc              *document
	problem          string
	missing          bool
	large            int64       // size of a remote file too large to load directly
	noticed          os.FileInfo // the open version, once its change on the server was announced
	download         *download
	fetched          *sshDownload // finished, ready for load
	logged           *tree
	titled           *tree          // the text Title was read from
	page             *extensionPage // read-only, scoped to this window
	diff             *keptDiff      // a comparison instead of a file
	Diff             *savedDiff     `json:",omitempty"`
}

const missingFileTitle = "File moved or deleted"

func (t *tab) setFileError(err error) {
	t.missing = errors.Is(err, os.ErrNotExist)
	var large largeDownload
	errors.As(err, &large)
	t.large = int64(large)
	switch {
	case t.missing:
		t.problem = missingFileTitle
	case err != nil:
		t.problem = err.Error()
	default:
		t.problem = ""
	}
}

func (t *tab) dirty() bool {
	if t.doc != nil {
		return t.doc.dirty()
	}
	return t.drafted()
}

// Report whether the captured session state holds unsaved work.
func (t *tab) drafted() bool { return len(t.Edits)+len(t.Conflicts) > 0 || t.NewBOM != nil }

func (t *tab) capture() {
	d := t.doc
	if d == nil {
		return
	}
	if d.root == d.saved {
		t.Edits = nil
	} else if t.logged != d.root || d.root == nil {
		last := t.Edits
		if t.logged == nil {
			last = nil // measured in another version of the file
		}
		t.Edits = diff(d.saved, d.root)
		if d.src.changed() {
			t.Edits = diffChanged(d.saved, d.root, last)
		}
	}
	t.logged = d.root
	t.label() // keep the title for a restart, before the text loads
	t.Conflicts = d.conflict
	t.Row = d.row
	t.Folds = d.folds
	t.BOM = d.savedBOM
	t.NewBOM = nil
	if d.bom != d.savedBOM {
		bom := d.bom
		t.NewBOM = &bom
	}
	t.Binary, t.ASCII = d.binary(), d.asciiColumn
	if d.binary() {
		// Store the viewport in 16-byte rows independently of window width.
		t.Row *= position(d.hexCols) / hexRowSize
	}
	t.Col = d.col
	t.CursorDeltas = nil
	if len(d.carets) >= 256 {
		t.Carets = []cursor{d.main()}
		t.CursorDeltas = packCursors(d.carets)
	} else {
		t.Carets = append([]cursor(nil), d.carets...)
	}
	t.Stamp = d.disk.ModTime().UnixNano()
	t.Size = d.disk.Size()
	if f, ok := d.disk.(*sshFile); ok {
		t.SSHRevision = f.rev
	}
}

// readsFrom reports whether a part of the tree is still read from the file
// that info describes. A program that writes this file in place changes such
// a part too.
func (t *tree) readsFrom(info os.FileInfo) bool {
	var seen *source
	found := false
	t.walk(0, t.len(), func(s *source, _, _ int) bool {
		if s.file != nil && s != seen {
			seen = s
			s.file.mu.RLock()
			now, err := s.file.Stat()
			s.file.mu.RUnlock()
			found = err != nil || os.SameFile(now, info)
		}
		return !found
	})
	return found
}

// landed reports whether the changed file already is the draft, as after a
// save whose result was lost.
func (t *tab) landed(d *document) bool {
	n := d.root.len()
	size := int(t.Size)
	if t.BOM {
		size -= len(utf8BOM)
	}
	// The cheap part first, as the file can be large: the new bytes of every
	// edit are in place, and the size fits.
	shift, around := 0, true
	for _, e := range t.Edits {
		at := e.At + shift
		if at < 0 || at > n-len(e.Add) || !bytes.Equal(d.root.read(at, at+len(e.Add)), e.Add) {
			return false
		}
		done := delta{Remove: len(e.Add), Before: e.Before, After: e.After}
		// Without any text from the old file there is nothing to compare.
		around = around && (size == 0 || len(e.Before)+len(e.Old)+len(e.After) > 0) && done.matches(d.root, at)
		shift += len(e.Add) - e.Remove
	}
	if size+shift != n {
		return false
	}
	if d.binary() {
		return true // bytes are overwritten at fixed offsets, and they are there
	}
	// With the tab open the draft is still in memory. Not if the file was
	// written in place: then the draft's unchanged parts read the new bytes.
	const step = 128 << 10
	same := t.logged != nil && t.logged.len() == n && !t.logged.readsFrom(d.disk)
	for at := 0; same && at < n; at += step {
		end := min(at+step, n)
		same = bytes.Equal(t.logged.read(at, end), d.root.read(at, end))
	}
	if same {
		return true
	}
	// Otherwise only the log is left, as after a restart. Each edit must be
	// in its place with the text around it.
	if !around || !searchable(t.Edits, d.root) {
		return false
	}
	// Repeated text can look the same without the edit. Only trust a file
	// that no longer has the old text anywhere.
	for _, e := range t.Edits {
		old := false
		err := e.find(d.root, func(p int) bool {
			old = (len(e.Before) == deltaContext || p == len(e.Before)) &&
				(len(e.After) == deltaContext || p+e.Remove+len(e.After) == n)
			return !old
		})
		if old || err != nil {
			return false
		}
	}
	return true
}
func (t *tab) load(root string) error {
	return t.loadFrom(root, nil)
}
func (t *tab) loadFrom(root string, remote *sshProject) error {
	return t.loadSource(root, remote, t.Name)
}
func (t *tab) loadSource(root string, remote *sshProject, name string) error {
	if t.doc != nil {
		return nil
	}
	if t.page != nil {
		return errors.New("This tab is a read-only page")
	}
	if t.diff != nil {
		return errors.New("This tab is a comparison")
	}
	if !filepath.IsLocal(t.Name) {
		return errors.New("invalid session path")
	}
	if t.download != nil {
		return errors.New("Still downloading")
	}
	// Overwriting the last nonprintable byte must not turn a binary
	// session (or its pending byte edits) into a text document.
	var d *document
	var e error
	if t.Untitled {
		d = blankDocument(t.Name)
	} else if f := t.fetched; f != nil {
		t.fetched = nil
		d, e = remote.loadDownload(f, name, t.Binary)
	} else if remote != nil && t.cached() {
		d, e = t.loadOffline(remote, name)
	} else if remote != nil {
		d, e = remote.load(name, t.Binary)
	} else {
		d, e = loadSourceDocument(root, name, filepath.Join(root, name), t.Binary)
	}
	t.setFileError(e)
	if e != nil {
		return e
	}
	if d.binary() != t.Binary && t.drafted() {
		// Never replay (or discard) a text draft over a binary replacement.
		d.close()
		t.problem = "File type changed · draft kept"
		return errors.New(t.problem)
	}
	same := t.Size == d.disk.Size() && t.Stamp == d.disk.ModTime().UnixNano()
	if f, ok := d.disk.(*sshFile); ok {
		same = f.rev == t.SSHRevision
	}
	// Older sessions measured offsets and recovery context including the BOM.
	skip := 0
	if !t.BOM && d.hasBOM() && same {
		skip = len(utf8BOM)
	}
	if !same && len(t.Edits) > 0 && t.landed(d) {
		t.Edits = nil
	}
	var saved []saveEdit
	if !same && len(t.Edits) > 0 && remote == nil && !t.Untitled {
		saved = recoveredSave(d.path, t.Size, t.Stamp, d.disk)
	}
	var found []delta
	if saved != nil && d.replaySaved(saved, t.Edits) {
		same = true // the draft's positions still hold
	} else {
		found = d.recoverFrom(t.Edits, same, d.root.fileTree(skip != 0), skip)
	}
	if t.NewBOM != nil && !d.binary() {
		d.bom = *t.NewBOM
	}
	if len(t.Edits) > 0 && !d.binary() {
		d.indent = d.detectIndent()
	}
	d.conflict = append(d.conflict, t.Conflicts...)
	if len(t.Carets) > 0 && (same || len(t.Edits) == 0) {
		d.carets = append([]cursor(nil), t.Carets...)
		if cs := unpackCursors(t.CursorDeltas); len(cs) > 0 {
			d.carets = cs
		}
	}
	restored := func(at int) int {
		at = clamp(at-skip, 0, d.root.len())
		// The file may have changed since the offset was saved, even if its
		// size and time match.
		if !same || at < d.root.len() && !utf8.RuneStart(d.root.at(at)) {
			return d.boundary(at)
		}
		return at
	}
	for i, c := range d.carets {
		d.carets[i] = cursor{restored(c.Anchor), restored(c.Head)}
	}
	d.row = max(0, t.Row)
	d.folds = t.Folds.restore(d, same)
	d.col = max(0, t.Col)
	if d.binary() {
		d.col = 0
		d.asciiColumn = t.ASCII
		d.set(d.main())
	}
	for _, v := range t.parked {
		v.Folds = v.Folds.restore(d, same)
		for i, c := range v.Carets {
			v.Carets[i] = cursor{restored(c.Anchor), restored(c.Head)}
		}
		v.index, v.wrap, v.movements = cursorIndex{}, nil, cursorHistory{}
		v.Row, v.Col = max(0, v.Row), max(0, v.Col)
	}
	d.parked = t.parked
	t.doc = d
	// Take the log while the file still is as it was read. If it is being
	// written right now, the places found above are the last log.
	t.Edits, t.logged = found, d.saved
	t.capture()
	return nil
}

type session struct {
	HostTools          map[string]toolGrant `json:",omitempty"`
	updateAnnouncement func()
	shareStart         chan struct{}
	offlineWarning     atomic.Bool
	workspace          *workspace
	FolderKeys         map[string]string `json:",omitempty"`
	WorkspaceSSH       map[string]bool   `json:",omitempty"`
	WorkspaceLayout    *workspaceFile    `json:",omitempty"`
	timeline           *timelineWriter
	lastTaskKey        string
	lastTask           buildTask
	Groups             *savedGroup `json:",omitempty"`
	groups             *editorGroups
	peers              chan syncPeer
	Window             windowGeometry
	Wraps              map[string]bool        `json:",omitempty"`
	Indents            map[string]indentation `json:",omitempty"`
	Languages          map[string]string      `json:",omitempty"`
	QuickFiles         []string               `json:",omitempty"`
	Tabs               []*tab
	Active             int
	Expanded           map[string]bool
	TreeRow            position
	Width              int

	LeftSidebarHidden  bool `json:",omitempty"`
	EmptyRightSidebar  bool `json:",omitempty"`
	RightSidebarHidden bool `json:",omitempty"`
	LastOutput         bool `json:",omitempty"`
	// The sidebar keeps this part of the window when its size changes.
	SidebarShare  float64           `json:",omitempty"`
	GraphShare    float64           `json:",omitempty"` // of the sidebar below its search field
	GitFolder     string            `json:",omitempty"` // pinned workspace folder key, empty follows the active file
	GitControls   bool              `json:",omitempty"` // unfolded behind the gear
	StatusColor   *ink              `json:",omitempty"`
	ProblemsPanel bool              `json:",omitempty"`
	OutputPanel   *savedOutputPanel `json:",omitempty"`
	ProblemsShare float64           `json:",omitempty"` // of the editor above the status bar
	// Older releases can't open a session with a fractional size under the
	// previous names. Read those, but no longer write them.
	Font         float64         `json:"FontSize"`
	FontBase     float64         `json:"FontSizeBase"`
	OldFont      int             `json:"Font,omitempty"`
	OldFontBase  int             `json:"FontBase,omitempty"`
	askedServers map[string]bool // prompt once per built-in server per session

	PrivateStorage       bool `json:",omitempty"`
	inheritedRestriction bool
	Restricted           bool `json:",omitempty"`
	TerminalClipboard    bool `json:",omitempty"`

	ToolPaths    toolpath.Settings    `json:",omitempty"`
	ToolGrants   map[string]toolGrant `json:",omitempty"`
	Extensions   map[string]string    `json:",omitempty"` // approved permissions by ID
	HintProvider string               `json:",omitempty"`
	RunSaves     map[string]string    `json:",omitempty"`
	FormatOnSave map[string]string    `json:",omitempty"`
	Programs     map[string]string    `json:",omitempty"` // that the user typed in, by extension and name
	World        *world               `json:",omitempty"`
	associations *fileAssociations
	problems     projectProblems
	logs         outputPanel
	capture      func() *world
	root, state  string
	remote       *sshProject
	lock         *os.File
	writing      chan error
	recovered    []string // saves a crash interrupted
}

const sessionIDLength = 24

func sessionID(root string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(root)))[:sessionIDLength]
}

// Retain the same draft log and exclusive lock for projects opened before
// upgrading. New projects and new preferences use the Quack directories.
var stateNames = [...]string{"quack", "qe", "qc"}

func sessionDir(base, root string) string {
	id := sessionID(root)
	for _, name := range stateNames {
		dir := filepath.Join(base, name, id)
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			return dir
		}
	}
	return filepath.Join(base, stateNames[0], id)
}

func openSession(root string) (*session, error) {
	base, err := localfile.StateHome()
	if err != nil {
		return nil, err
	}
	recovered := recoverSaves() // before any tab reads its file
	dir := sessionDir(base, root)
	if e := os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	lock, e := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if lockSession(lock) != nil {
		owner := windowOwner(lock)
		lock.Close()
		return nil, owner
	}
	s := &session{root: root, state: filepath.Join(dir, "session.json"), lock: lock, Expanded: map[string]bool{}, Width: oldSidebarWidth, Font: 16, recovered: recovered}
	data, e := os.ReadFile(s.state)
	if e == nil {
		e = json.Unmarshal(data, s)
	}
	if e != nil && !os.IsNotExist(e) {
		lock.Close()
		return nil, fmt.Errorf("read session: %w", e)
	}
	if !s.Restricted {
		parent, err := restrictedParent(base, root)
		if err != nil {
			lock.Close()
			return nil, err
		}
		s.inheritedRestriction = parent != ""
		s.Restricted = s.inheritedRestriction
	}
	for _, t := range s.Tabs {
		if len(t.RawName) > 0 {
			t.Name = string(t.RawName)
		}
	}
	if s.Expanded == nil {
		s.Expanded = map[string]bool{}
	}
	// Restore the dock before diagnostics or extension channels arrive.
	if s.OutputPanel != nil {
		s.ProblemsPanel = false
		s.logs.visible = true
		if s.OutputPanel.Extension != "" {
			s.logs.pending = s.OutputPanel
		}
	}
	s.problems.keepEmpty = s.ProblemsPanel
	s.restoreDiffs()
	s.Active = clamp(s.Active, 0, max(0, len(s.Tabs)-1))
	if s.OldFont != 0 {
		s.Font, s.FontBase = float64(s.OldFont), float64(s.OldFontBase)
		s.OldFont, s.OldFontBase = 0, 0
	}
	s.restoreGroups()
	s.Font = fontSize(s.Font)
	return s, nil
}

// Rendered pages belong to a running extension. Save the last used
// document as a fallback. The world remembers WebViews separately so
// opening a session never has to wait for an extension.
func (s *session) checkpointTabs() ([]*tab, int) {
	temporary := func(t *tab) bool {
		return t.page != nil || t.diff.external() || t.diff != nil && t.diff.repoKey != ""
	}
	first := slices.IndexFunc(s.Tabs, temporary)
	if first < 0 {
		return s.Tabs, s.Active
	}
	tabs := slices.Clone(s.Tabs[:first])
	for _, t := range s.Tabs[first:] {
		if !temporary(t) {
			tabs = append(tabs, t)
		}
	}
	active := 0
	for i, t := range tabs {
		if t == s.current() {
			return tabs, i
		}
		if t.Used > tabs[active].Used {
			active = i
		}
	}
	return tabs, active
}

// Marshal on the owning thread, then flush the immutable bytes in the
// background. Serialize checkpoints so an older log cannot win a rename.
func (s *session) startCheckpoint() {
	s.OutputPanel = s.logs.save()
	if s.capture != nil {
		s.World = s.capture()
	}
	var draftRoot string
	for _, t := range s.Tabs {
		t.capture()
		if t.diff != nil {
			t.Diff = t.diff.save()
		}
		t.RawName = nil
		if !utf8.ValidString(t.Name) {
			t.RawName = []byte(t.Name)
		}
		if t.drafted() {
			draftRoot = s.root
		}
	}
	// Keep the first field cheap to read even for large drafts. The path
	// stays discoverable after the project drops out of recent.json.
	tabs, active := s.checkpointTabs()
	s.Groups = s.saveGroups(tabs)
	defer func() { s.Groups = nil }()
	// Inherited restrictions last only while an ancestor is restricted.
	data, e := json.Marshal(struct {
		DraftRoot  string
		Restricted bool `json:",omitempty"`
		Tabs       []*tab
		Active     int
		*session
	}{draftRoot, s.Restricted && !s.inheritedRestriction, tabs, active, s})
	done := make(chan error, 1)
	s.writing = done
	if e != nil {
		done <- e
		return
	}
	cache := s.offlineFiles()
	go func() {
		cacheErr := cache.store()
		err := atomicWrite(s.state, 0600, func(w io.Writer) error { _, err := w.Write(data); return err }, nil)
		if err == nil {
			cache.prune()
		}
		if cacheErr != nil {
			s.offlineWarning.Store(true)
		}
		done <- err
	}()
}
func (s *session) persist() error {
	if s.writing != nil {
		<-s.writing
	}
	s.startCheckpoint()
	err := <-s.writing
	s.writing = nil
	return err
}
func (s *session) close() {
	if s.timeline != nil {
		close(s.timeline.queue)
		<-s.timeline.done
		s.timeline = nil
	}
	if s.writing != nil {
		<-s.writing
	}
	for _, t := range s.Tabs {
		if t.download != nil {
			t.download.cancel()
		}
	}
	for _, t := range s.Tabs {
		if t.download != nil {
			t.download.discard()
			t.download = nil
		}
		if t.doc != nil {
			t.doc.close()
		}
	}
	if s.remote != nil {
		s.remote.close()
	}
	s.closeWorkspace()
	s.lock.Close()
}
func (s *session) current() *tab {
	if s.Active < 0 || s.Active >= len(s.Tabs) {
		return nil
	}
	return s.Tabs[s.Active]
}
func (s *session) doc() *document {
	if t := s.current(); t != nil {
		return t.doc
	}
	return nil
}

// Keep file preferences by project-relative path so replacing a preview
// does not lose them or transfer them to another file.
func (s *session) loadTab(t *tab) error {
	if t.doc != nil {
		if t.doc.associations != s.associations {
			t.doc.setAssociations(s.associations)
		}
		return nil
	}
	root, rel, r, err := s.fileTarget(t.Name)
	if t.Untitled {
		root, rel, r, err = s.root, t.Name, nil, nil
	}
	if err != nil {
		t.setFileError(err)
		return err
	}
	if err := t.loadSource(root, r, rel); err != nil {
		return err
	}
	if s.associations != nil {
		t.doc.setAssociations(s.associations)
	}
	if label, ok := s.Languages[t.Name]; ok {
		// Store profile names so changing the order of the lexers is safe.
		if kind, found := fences[strings.ToLower(label)]; found {
			t.doc.languageOverride = &kind
		} else {
			delete(s.Languages, t.Name)
		}
	}
	if root != "" && !t.Untitled && !t.doc.binary() {
		var cfg projectSettings
		if r == nil {
			cfg, _ = readProjectSettings(root)
		}
		s.configureFile(t, cfg)
	}
	if value, ok := s.Indents[t.Name]; ok {
		if value.Size >= 1 && value.Size <= maxTabSize {
			t.doc.indent = value
		} else {
			delete(s.Indents, t.Name)
		}
	}
	return nil
}

func (s *session) rename(old, name string, p preferences) error {
	if name == "" || name == "." || name == ".." || filepath.Base(name) != name || !filepath.IsLocal(old) {
		return errors.New("invalid name")
	}
	next := filepath.Join(filepath.Dir(old), name)
	if old == next {
		return nil
	}
	root, rel, r, err := s.fileTarget(old)
	if err != nil {
		return err
	}
	if rel == "." {
		return errors.New("Cannot rename a workspace root")
	}
	dest := filepath.Join(filepath.Dir(rel), name)
	var folder bool
	var info os.FileInfo
	if r != nil {
		v, err := r.call(sshRequest{Op: "rename", Name: filepath.ToSlash(rel), To: name}, nil, nil)
		if err != nil {
			return err
		}
		folder = v.OldRev == ""
		// Renaming changes ctime. Only advance a matching base revision.
		for _, t := range s.Tabs {
			if t.Untitled || t.Name != old || v.OldRev == "" {
				continue
			}
			if t.doc == nil && t.SSHRevision == v.OldRev {
				t.SSHRevision = v.Rev
			} else if t.doc != nil && t.doc.disk.(*sshFile).rev == v.OldRev {
				t.doc.disk = r.file(dest, v)
			}
		}
	} else {
		info, err = os.Lstat(filepath.Join(root, rel))
		if err != nil {
			return err
		}
		folder = info.IsDir()
		if e := renameExclusive(filepath.Join(root, rel), filepath.Join(root, dest)); e != nil {
			return e
		}
	}
	s.renameTimeline(old, next, folder, info, p)
	return s.renamed(old, next)
}

func (s *session) renamed(old, next string) error {
	changePath := func(p string) string {
		if p == old || strings.HasPrefix(p, old+string(os.PathSeparator)) {
			return next + p[len(old):]
		}
		return p
	}
	for _, t := range s.Tabs {
		if t.Untitled {
			continue
		}
		t.Name = changePath(t.Name)
		if t.doc != nil {
			t.doc.sharedPath = ""
			root, rel, r, err := s.fileTarget(t.Name)
			if err != nil {
				continue
			}
			if r != nil {
				t.doc.path = rel
			} else {
				t.doc.path = filepath.Join(root, rel)
			}
		}
	}
	dirs := map[string]bool{}
	for k, v := range s.Expanded {
		dirs[changePath(k)] = v
	}
	s.Expanded = dirs
	for i, name := range s.QuickFiles {
		s.QuickFiles[i] = changePath(name)
	}
	renameFileSettings(s.Wraps, changePath)
	renameFileSettings(s.Indents, changePath)
	renameFileSettings(s.Languages, changePath)
	return s.persist()
}

func renameFileSettings[T any](settings map[string]T, changePath func(string) string) {
	for name := range settings {
		if next := changePath(name); next != name {
			moveFileSetting(settings, name, next)
		}
	}
}

func moveFileSetting[T any](settings map[string]T, old, name string) {
	if v, ok := settings[old]; ok {
		delete(settings, old)
		settings[name] = v
	}
}

func clamp(v, a, b int) int { return max(a, min(b, v)) }
