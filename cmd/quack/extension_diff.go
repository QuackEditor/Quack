package main

import (
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// The extension supplies data, never revision names to resolve or paths to open.
type extensionDiff struct {
	Run       uint64
	ID, Title string
	Files     []extensionDiffFile
}

type extensionDiffFile struct {
	Path, PreviousPath, Status, Patch, Info string
	Annotations                             []diffAnnotation
}

type diffAnnotation struct {
	Side, Author, Body string
	Line               *int
}

func (q *extensionDiff) overview() (*commitOverview, error) {
	title := extensionText(q.Title, 100)
	if title == "" || q.ID == "" || len(q.ID) > 512 || strings.ContainsRune(q.ID, 0) || len(q.Files) > 500 {
		return nil, extbridge.Errorf(extbridge.InvalidArgument, "Expected a diff ID, title and up to 500 files")
	}
	o := &commitOverview{title: title, count: len(q.Files), external: true, kept: true, cancel: func() {}}
	if o.count == 0 {
		o.note = noChangesLabel
	}
	total := 0
	for i := range q.Files {
		src := &q.Files[i]
		f := overviewFile{name: filepath.FromSlash(src.Path), info: extensionText(src.Info, 160)}
		f.from = filepath.FromSlash(src.PreviousPath)
		if !diffPath(f.name) || f.from != "" && !diffPath(f.from) {
			return nil, extbridge.Errorf(extbridge.InvalidArgument, "Expected relative file names in the diff")
		}
		switch src.Status {
		case "added":
			f.kind = gitAdded
		case "removed":
			f.kind = gitDeleted
		case "renamed":
			f.kind = gitRenamed
		case "copied":
			f.kind = gitCopied
		case "modified", "":
			f.kind = gitModified
		default:
			return nil, extbridge.Errorf(extbridge.InvalidArgument, "Unknown diff status")
		}
		if err := src.rows(&f); err != nil {
			return nil, err
		}
		total += len(f.lines)
		if total > overviewLines {
			return nil, extbridge.Errorf(extbridge.TooLarge, "Too many diff lines")
		}
		o.files = append(o.files, f)
		o.added += f.added
		o.removed += f.removed
	}
	return o, nil
}

func diffPath(path string) bool {
	return len(path) <= 4096 && extensionPath(path) && filepath.Clean(path) == path && path != "."
}

// Match notes to source coordinates before wrapping or folding. A comment
// outside the supplied context stays at file level with its original location.
func (src *extensionDiffFile) rows(f *overviewFile) error {
	invalid := func() error {
		return extbridge.Errorf(extbridge.InvalidArgument, "Invalid unified patch for "+extensionText(f.name, 100))
	}
	type anchor struct {
		old  bool
		line int
	}
	notes := map[anchor][]string{}
	var order []anchor
	for _, n := range src.Annotations {
		a := anchor{old: n.Side == "old"}
		if n.Side != "" && n.Side != "new" && n.Side != "old" || n.Line != nil && (*n.Line < 0 || *n.Line >= 1<<30) {
			return extbridge.Errorf(extbridge.InvalidArgument, "Invalid diff annotation side or line")
		}
		if n.Line != nil {
			a.line = *n.Line + 1
		}
		if _, ok := notes[a]; !ok {
			order = append(order, a)
		}
		body := strings.Join(strings.Fields(n.Body), " ")
		if author := extensionText(n.Author, 80); author != "" {
			body = author + " · " + body
		}
		notes[a] = append(notes[a], body)
	}
	addNotes := func(a anchor, where string) {
		for _, body := range notes[a] {
			if len(f.lines) >= overviewFileLines {
				f.info = "Partial patch · file exceeds the display limit"
				break
			}
			f.comments++
			f.lines = append(f.lines, overviewLine{sign: ':', text: extensionText(where+body, 4096)})
		}
		delete(notes, a)
	}
	old, line, oldLeft, left := 0, 0, 0, 0
	if src.Patch == "" && f.info == "" {
		f.info = "No text patch available"
	}
	for s := range strings.SplitSeq(strings.TrimSuffix(src.Patch, "\n"), "\n") {
		if src.Patch == "" {
			break
		}
		if len(f.lines) >= overviewFileLines {
			f.info = "Partial patch · file exceeds the display limit"
			break
		}
		if strings.HasPrefix(s, "\\ No newline") {
			continue
		}
		if strings.HasPrefix(s, "@@ ") {
			if oldLeft != 0 || left != 0 {
				return invalid()
			}
			var ok bool
			old, oldLeft, line, left, ok = chunkRange(s)
			if !ok || old == 0 && oldLeft > 0 || line == 0 && left > 0 || old > 1<<30 || line > 1<<30 || oldLeft > 1<<30 || left > 1<<30 {
				return invalid()
			}
			f.lines = append(f.lines, overviewLine{sign: '@', text: overviewCut([]byte(s))})
			continue
		}
		if s == "" {
			s = " "
		}
		row := overviewLine{sign: s[0], text: overviewCut([]byte(s[1:]))}
		if row.sign != '+' && row.sign != '-' && row.sign != ' ' {
			return invalid()
		}
		if row.sign != '+' {
			row.old = old
			old++
			oldLeft--
		}
		if row.sign != '-' {
			row.line = line
			line++
			left--
		}
		if oldLeft < 0 || left < 0 {
			return invalid()
		}
		f.add(row, false)
		if row.old > 0 {
			addNotes(anchor{true, row.old}, "")
		}
		if row.line > 0 {
			addNotes(anchor{false, row.line}, "")
		}
	}
	if (oldLeft > 0 || left > 0) && f.info == "" {
		f.info = "Partial patch · remaining lines unavailable"
	}
	for _, a := range order {
		where := ""
		if a.line != 0 {
			side := "new"
			if a.old {
				side = "old"
			}
			where = side + " line " + strconv.Itoa(a.line) + " · "
		}
		addNotes(a, where)
	}
	return nil
}

func (a *app) showExtensionDiff(r *extensionRun, id string, o *commitOverview) error {
	name := "\x00diff:" + r.ext.ID + ":" + id
	return a.openReadOnlyDiff(name, o, r)
}

func (a *app) openReadOnlyDiff(name string, o *commitOverview, r *extensionRun) error {
	i := slices.IndexFunc(a.Tabs, func(t *tab) bool { return t.Name == name })
	if i < 0 {
		if r != nil && r.openedPage {
			return extbridge.Errorf(extbridge.InvalidArgument, "Open only one new tab per command")
		}
		if r != nil {
			r.openedPage = true
		}
		i = len(a.Tabs)
		a.Tabs = append(a.Tabs, &tab{Name: name, Untitled: true})
	}
	a.Tabs[i].diff = &keptDiff{page: o, label: o.title}
	a.showTab(i)
	a.tabRow.follow = true
	return nil
}
