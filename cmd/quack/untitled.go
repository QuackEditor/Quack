package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// An unnamed tab has no file. Its whole text is a draft over an empty
// base, so the session log restores it like any other unsaved edit.
type blankFile struct{}

func (blankFile) Name() string       { return "" }
func (blankFile) Size() int64        { return 0 }
func (blankFile) Mode() os.FileMode  { return 0666 }
func (blankFile) ModTime() time.Time { return time.Unix(0, 0) }
func (blankFile) IsDir() bool        { return false }
func (blankFile) Sys() any           { return nil }

func blankDocument(name string) *document {
	return sourceDocument(inserted([]byte{}), name, blankFile{})
}

// The label doubles as the tab's name. Keep it apart from other tabs and
// from files at the project root.
func (a *app) untitledName() string {
	for i := 1; ; i++ {
		name := "Untitled-" + strconv.Itoa(i)
		if slices.ContainsFunc(a.Tabs, func(t *tab) bool { return t.Name == name }) {
			continue
		}
		if a.remote == nil {
			if _, err := os.Lstat(filepath.Join(a.root, name)); err == nil {
				continue
			}
		}
		return name
	}
}

// What to call the tab on screen. An unnamed tab goes by its first line
// with any text. Its Name stays put, since other state refers to it.
func (t *tab) label() string {
	if !t.Untitled || t.diff != nil {
		return t.Name
	}
	if t.doc != nil && (t.doc.root == nil || t.titled != t.doc.root) {
		t.Title, t.titled = firstLine(t.doc.root), t.doc.root
	}
	if t.Title == "" {
		return t.Name
	}
	return t.Title
}

// Read only the start of the text, since this runs after every edit.
func firstLine(t *tree) string {
	const scan, limit = 4096, 100
	text := strings.ToValidUTF8(string(t.read(0, scan)), "")
	blank := func(r rune) bool { return unicode.IsSpace(r) || !unicode.IsGraphic(r) }
	text = strings.TrimLeftFunc(text, blank)
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		text = text[:i]
	}
	line := []rune(strings.Join(strings.FieldsFunc(text, blank), " "))
	return strings.TrimSpace(string(line[:min(len(line), limit)]))
}

func (a *app) newUntitled() { a.openUntitled(nil) }

func (a *app) openUntitled(d *document) {
	defer a.remember(a.location())
	name := a.untitledName()
	if d != nil {
		d.path = name
	}
	a.Tabs = append(a.Tabs, &tab{Name: name, Untitled: true, doc: d})
	a.showTab(len(a.Tabs) - 1)
	a.checkpointSoon()
}

// A file created later can take an unnamed tab's label. The file keeps it.
func (a *app) yieldName(t *tab) bool {
	if !t.Untitled || t.diff != nil {
		return false
	}
	if _, err := a.stat(t.Name); err != nil {
		return false
	}
	a.renameUntitled(t, a.untitledName())
	return true
}

func (a *app) renameUntitled(t *tab, name string) {
	old := t.Name
	t.Name = name
	if t.doc != nil {
		t.doc.path = name
	}
	a.nav.rename(old, name)
	moveFileSetting(a.Wraps, old, name)
	moveFileSetting(a.Indents, old, name)
	moveFileSetting(a.Languages, old, name)
}

// There is no file to return to once an unnamed tab closes.
func (a *app) forgetUntitled(t *tab) {
	delete(a.Languages, t.Name)
	delete(a.Wraps, t.Name)
	delete(a.Indents, t.Name)
	gone := func(p location) bool { return p.name == t.Name }
	a.nav.back = slices.DeleteFunc(a.nav.back, gone)
	a.nav.forward = slices.DeleteFunc(a.nav.forward, gone)
	a.nav.closed = slices.DeleteFunc(a.nav.closed, gone)
	if gone(a.nav.lastEdit) {
		a.nav.lastEdit = location{}
	}
}

type saveAsRequest struct {
	tab           *tab
	close         bool // close the tab after saving it
	problem, text string
}

func (r *saveAsRequest) failed(text string) bool { return r.problem != "" && r.text == text }

func (a *app) promptSaveAs(closeAfter bool) {
	if a.page() != nil {
		a.message("Read-only page")
		return
	}
	if t := a.current(); t != nil && t.diff != nil {
		a.message("Read-only revision")
		return
	}
	if a.moving != nil {
		a.message(waitForRename)
		return
	}
	a.closeHunk()
	a.saveAs = saveAsRequest{tab: a.current(), close: closeAfter}
	initial := ""
	if a.workspace != nil {
		initial = a.activeFolder().key + string(filepath.Separator)
	}
	a.field.set(initial)
	a.dialog, a.focus = "saveAs", "dialog"
	a.paint = true
}

func (a *app) finishSaveAs() {
	r := a.saveAs
	if r.tab == nil || r.tab != a.current() || !r.tab.Untitled {
		a.dialog, a.focus = "", "code"
		return
	}
	name, err := a.newFilePath(a.field.text)
	if err == nil {
		err = a.nameTab(r.tab, name)
	}
	if err != nil {
		var path *os.PathError
		if errors.Is(err, os.ErrExist) {
			err = errors.New("That name is already in use")
		} else if errors.As(err, &path) {
			err = path.Err
		}
		a.saveAs.problem, a.saveAs.text = err.Error(), a.field.text
		return
	}
	a.saveAs = saveAsRequest{}
	a.dialog = ""
	a.git.requested = true
	a.revealEntry(name)
	a.focus = "code"
	a.indexGoTypes(true)
	a.scheduleSearch()
	if a.store() {
		a.notify(iconCheck, "Saved "+name)
	}
	if r.close {
		a.removeTab(a.Active, true)
	}
}

// Resolve a typed path from the project root. Its folders may not exist yet.
func (a *app) newFilePath(text string) (string, error) {
	text = strings.TrimSpace(text)
	if text == "" || os.IsPathSeparator(text[len(text)-1]) || text[len(text)-1] == '/' {
		return "", errors.New("Enter a file name")
	}
	name := filepath.Clean(filepath.FromSlash(text))
	if name == "." || !filepath.IsLocal(name) || slices.Contains(strings.Split(name, string(filepath.Separator)), ".git") {
		return "", errors.New("Enter a path inside the project")
	}
	// A tab can outlive its file and still hold a draft.
	if slices.ContainsFunc(a.Tabs, func(t *tab) bool { return t.Name == name && !t.Untitled }) {
		return "", os.ErrExist
	}
	root, rel, r, err := a.fileTarget(name)
	if err != nil || rel == "." {
		return "", errors.New("Choose a workspace folder and file name")
	}
	if r != nil {
		if _, err := a.stat(name); err == nil {
			return "", os.ErrExist
		}
		return name, nil // the server checks the folders
	}
	for dir := filepath.Dir(rel); ; dir = filepath.Dir(dir) {
		// Follow no link out of the project before creating anything.
		if _, err := os.Lstat(filepath.Join(root, dir)); err != nil && dir != "." {
			continue
		}
		path, err := resolveProjectPath(root, dir)
		if err != nil {
			return "", errors.New("Enter a path inside the project")
		}
		if info, err := os.Stat(path); err != nil {
			return "", err
		} else if !info.IsDir() {
			return "", fmt.Errorf("%s is not a folder", filepath.Base(dir))
		}
		return name, nil
	}
}

// Create the file and turn the unnamed tab into an ordinary one. Undo
// history and cursors stay with the document.
func (a *app) nameTab(t *tab, name string) error {
	if err := a.loadTab(t); err != nil {
		return err
	}
	d := t.doc
	if len(d.conflict) > 0 {
		return errors.New("unresolved edits · save skipped")
	}
	data := d.root.fileTree(d.hasBOM())
	root, rel, r, err := a.fileTarget(name)
	if err != nil {
		return err
	}
	path, disk := rel, os.FileInfo(nil)
	write := func() error {
		if r != nil {
			v, err := r.call(sshRequest{Op: "newContent", Name: filepath.ToSlash(rel), Size: data.len(), Parents: true}, nil, data)
			if err != nil {
				return err
			}
			disk = r.file(rel, v)
		} else {
			path = filepath.Join(root, rel)
			var err error
			if disk, err = createFile(path, data); err != nil {
				return err
			}
		}
		return nil
	}
	if err := a.captureTimeline(name, d).save(d, write, false); err != nil {
		return err
	}
	a.renameUntitled(t, name)
	t.Untitled, t.logged = false, nil
	t.Title, t.titled = "", nil
	d.path, d.disk = path, disk
	if r == nil {
		d.projectRoot = root
	}
	d.saved, d.savedBOM = d.root, d.bom
	d.lastType = time.Time{}
	return nil
}

// Never replace an existing file, even one that appeared just now.
func createFile(path string, data *tree) (os.FileInfo, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0777); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666)
	if err != nil {
		return nil, err
	}
	if err = data.stream(f); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	return os.Stat(path)
}

func (a *app) saveAsLayout(field int) dialogLayout {
	w, h := 460, field+58
	if a.files.glyphs != nil {
		w = max(w, 132+a.width(&a.files, a.field.text))
	}
	if a.saveAs.failed(a.field.text) {
		w = max(w, 77+a.width(&a.ui, "Save as")+a.width(&a.small, a.saveAs.problem))
	}
	w = min(w, a.w-20)
	x := clamp(a.Width+(a.w-a.Width-w)/2, 10, a.w-w-10)
	y := a.barHeight() + 12
	var l dialogLayout
	l.panel = box{x, y, w, h}
	l.parts[dismissPanel] = box{x + w - 37, y + 7, 28, 28}
	l.parts[queryField] = box{x + 14, y + 44, w - 108, field}
	l.parts[jumpLine] = box{x + w - 84, y + 44 + (field-36)/2, 70, 36}
	return l
}

func (a *app) saveAsPanel(l dialogLayout) {
	p, close := l.panel, l.parts[dismissPanel]
	a.panel(p, 10)
	title := "Save as"
	hint, color := "Relative to the project folder", a.dim
	if a.saveAs.failed(a.field.text) {
		hint, color = a.saveAs.problem, a.red
	}
	hint = a.fitLabel(&a.small, hint, close.x-p.x-40-a.width(&a.ui, title), ellipsisEnd)
	a.panelHeading(p, close.x-8, title, hint, color)
	a.dialogIcon(dismissPanel, close, iconClose)
	a.dialogField(l, queryField, "folder/name.md")
	a.dialogButton(jumpLine, l.parts[jumpLine], "Save")
}
