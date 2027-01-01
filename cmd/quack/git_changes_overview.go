package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
)

// Like the two sidebar trees, the index covers the repository and the
// working tree covers only the open project. Use one patch for tracked
// files, including the two different sides of a partly staged file.
func (g gitStatus) changesOverview(ctx context.Context, root string, staged bool) ([]overviewFile, error) {
	args := []string{"diff", "--no-abbrev", "--no-ext-diff", "--ignore-submodules=dirty", "--diff-filter=u"}
	if staged {
		args = append(args, "--cached", "--no-relative", "--find-renames")
	} else {
		args = append(args, "--relative", "--no-renames", "--full-index")
		if g.conflicts {
			// Combined diffs have multiple old sides. Compare against ours.
			args = append(args, "--ours")
		}
	}
	files, err := overviewPatch(ctx, root, args)
	if err != nil || staged {
		return files, err
	}
	total := 0
	conflicts := make(map[string]bool)
	for i := range files {
		f := &files[i]
		total += len(f.lines)
		if g.paths[f.name].work == gitConflict {
			f.kind = gitConflict
			conflicts[f.name] = true
		}
	}
	for name, m := range g.paths {
		switch m.work {
		case gitUntracked:
			files = append(files, overviewFile{name: name, stagedFile: stagedFile{kind: gitUntracked}})
		case gitConflict:
			// A conflict without our version may have no patch.
			if !conflicts[name] {
				files = append(files, overviewFile{name: name, stagedFile: stagedFile{kind: gitConflict}, info: "Merge conflict"})
			}
		}
	}
	// Spend the remaining preview budget in a stable order.
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	for i := range files {
		f := &files[i]
		if f.kind != gitUntracked {
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		f.info = f.readUntracked(root, total)
		total += len(f.lines)
	}
	return files, nil
}

// Git diff omits untracked files. Show them as additions without touching
// the index or running a separate Git command per file.
func (f *overviewFile) readUntracked(root string, total int) string {
	path, err := syncPath(root, f.name)
	if err != nil {
		return err.Error()
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err.Error()
	}
	var data []byte
	switch {
	case st.Mode()&os.ModeSymlink != 0:
		var link string
		link, err = os.Readlink(path)
		data = []byte(link)
	case !st.Mode().IsRegular():
		return "No text diff available"
	case st.Size() > maxDiffBytes || total >= overviewLines:
		return errPreviewLarge.Error()
	default:
		f.disk = st
		var file *os.File
		file, err = os.Open(path)
		if err == nil {
			data, err = readBounded(file)
			file.Close()
		}
	}
	if err != nil {
		return err.Error()
	}
	if len(data) == 0 {
		return "Empty file"
	}
	if (syncFile{Data: data}).hex() {
		return "Binary file"
	}
	f.lines = append(f.lines, overviewLine{sign: '@'})
	f.added = bytes.Count(data, []byte{'\n'})
	if data[len(data)-1] != '\n' {
		f.added++
	}
	for len(data) != 0 && len(f.lines) < overviewFileLines && total+len(f.lines) < overviewLines {
		var line []byte
		line, data, _ = bytes.Cut(data, []byte{'\n'})
		f.lines = append(f.lines, overviewLine{sign: '+', line: len(f.lines), text: overviewCut(line)})
	}
	f.left = f.added - (len(f.lines) - 1)
	f.lines[0].text = fmt.Sprintf("@@ -0,0 +1,%d @@", f.added)
	return ""
}

// Both sections share one replaceable preview. Keeping it frees the slot
// for the other section, without displacing a file or commit preview.
func (a *app) openChangesTab(e entry) {
	key, label := "", e.gitSection()
	if r := a.changesRepo(); r != nil {
		key, label = r.key, r.label()+" · "+label
	}
	slot := -1
	for i, t := range a.Tabs {
		if t.diff == nil || t.diff.changes == nil {
			continue
		}
		if t.diff.repoKey == key && t.diff.changes.staged == e.staged {
			a.switchTab(i)
			return
		}
		if t.Preview && !t.Pinned {
			slot = i
		}
	}
	d := &keptDiff{changes: &e, label: label, repoKey: key}
	t := &tab{Name: overviewTitle(d.label), Untitled: true, Preview: true, diff: d}
	if slot < 0 {
		slot = len(a.Tabs)
		a.Tabs = append(a.Tabs, t)
	} else {
		a.Tabs[slot] = t
		a.tabRow.swapPreview = true
	}
	a.activate(slot)
	a.checkpointSoon()
}

func (a *app) openChangesOverview(d *keptDiff) {
	e := *d.changes
	repo := folderRepo{root: a.root, status: a.git.gitStatus}
	if d.repoKey != "" {
		r := a.git.panel.byKey[d.repoKey]
		if r == nil || !a.repoAvailable(*r) {
			return
		}
		repo = *r
	}
	g := repo.status
	title, count := "Staging area → Working tree", g.workCount
	if e.staged {
		title, count = "HEAD → Staged", len(g.staged)
	}
	// A stage action refreshes the page. Other files should stay folded.
	var folded map[string]bool
	if r := a.review; r != nil && r.item == e && r.page != nil {
		folded = make(map[string]bool)
		for i := range r.page.files {
			if f := &r.page.files[i]; f.folded {
				folded[f.name] = true
			}
		}
	}
	o := loadOverview(repo.root, title, count, func(ctx context.Context, _ string) ([]overviewFile, error) {
		files, err := repo.changesOverview(ctx, e.staged)
		if len(folded) > 0 {
			for i := range files {
				files[i].folded = folded[files[i].name]
			}
		}
		return files, err
	})
	o.row, d.page = d.row, o
	a.review = &gitReview{item: e, owner: d, page: o, cancel: o.cancel, labelAt: gitProgressDeadline()}
	a.hold.wait(a.review.labelAt)
	a.stopScroll()
	if a.drag == "overviewSelect" || a.drag == "overviewScroll" {
		a.drag = ""
	}
	a.paint = true
}

// Take the same route as the sidebar, even when the file is folded away.
func (a *app) openChangeFromOverview(name string, line int) {
	if d := a.review.owner; d != nil && d.repoKey != "" && a.gitView == nil {
		r := a.git.panel.byKey[d.repoKey]
		if r == nil || !a.repoAvailable(*r) {
			return
		}
		a.ensureFolderChanges(*r)
	}
	if a.gitView == nil {
		a.toggleGitView()
		if a.gitView == nil {
			return
		}
	}
	a.selectGit(entry{name: name, staged: a.review.item.staged})
	if r := a.changesRepo(); r != nil {
		name = filepath.Join(r.key, name)
	}
	if a.treeSelect < 0 {
		return
	}
	a.openEntry(a.treeSelect)
	a.revealTreeRow(a.treeSelect, 1)
	if r := a.review; r != nil {
		if r.page == nil {
			r.line = line
			a.focus = a.reviewFocus()
		}
	} else if line > 0 && a.activeName() == name && a.doc() != nil {
		a.goTo(jumpTarget{line: line, column: 1}, location{})
	}
}

// File and @@ headings use the same right edge, including the pinned file.
// Commit overviews and merge conflicts are read-only here.
func (a *app) overviewStageButton(f *overviewFile, line, y, height int) (box, treeAction) {
	r := a.review
	if a.workspace != nil || r == nil || r.page == nil || f.kind == gitConflict {
		return box{}, treeAction{}
	}
	item := entry{name: f.name, staged: r.item.staged}
	if !item.staged && a.git.paths[item.name].kind == gitConflict {
		return box{}, treeAction{}
	}
	req := stageRequest{item: item}
	action := req.action("Hunk")
	w := a.width(&a.small, action.label) + 16
	if line == overviewHead {
		action = req.action("File")
	} else if (f.kind == gitUntracked && f.disk == nil) || f.mode == "160000" || f.oldMode == "160000" || f.mode == "120000" || f.oldMode == "120000" {
		// Symlinks and submodules can only be staged as a whole.
		return box{}, treeAction{}
	}
	if a.w-a.Width < w+220 {
		w = 24
	}
	h := min(toolHeight, height-2)
	return box{a.w - scrollW - 8 - w, y + (height-h)/2, w, h}, action
}

func (a *app) drawOverviewStage(b box, action treeAction, over bool) {
	over = over && b.has(a.mx, a.my)
	if b.w == 24 {
		a.fillBox(b, a.toolRest())
		a.toolIcon(b, action.icon, over, false)
	} else {
		a.toolButton(b, action.label, false, over)
	}
}

func (a *app) overviewStageAt(o *commitOverview, r overviewRow, x, y int) bool {
	if a.review == nil {
		return false
	}
	f := &o.files[r.file]
	if r.line != overviewHead && (r.line < 0 || r.line >= len(f.lines) || f.lines[r.line].sign != '@') {
		return false
	}
	s := a.overviewList()
	top, h := s.origin()+s.index(y)*s.stride, s.stride
	if r.line == overviewHead {
		top = s.origin() + o.heads[r.file]*s.stride - a.overviewRise()
		h += a.overviewRise()
		if file, pin := a.pinnedFile(s); file == r.file {
			top = pin
		}
	} else if i, pin := a.pinnedHunk(s); i >= 0 && o.rows[i] == r {
		top = pin
	}
	b, _ := a.overviewStageButton(f, r.line, top, h)
	return b.has(x, y)
}

func (a *app) stageOverview(f *overviewFile, line int) {
	item := entry{name: f.name, staged: a.review.item.staged}
	r := &stageRequest{item: item, status: a.git.gitStatus}
	if item.staged {
		if r.status.staged[f.name] != f.stagedFile {
			a.message(errChangeMoved.Error())
			return
		}
	} else if m := r.status.paths[f.name]; m.work <= gitIgnored || m.work == gitConflict || m.index != f.before {
		a.message(errChangeMoved.Error())
		return
	}
	if line != overviewHead {
		old, removed, next, added, ok := chunkRange(f.lines[line].text)
		if !ok {
			a.message(errChangeMoved.Error())
			return
		}
		if removed > 0 {
			old--
		}
		if added > 0 {
			next--
		}
		r.chunk = &gitHunk{old: old, removed: removed, line: next, added: added}
		if !item.staged {
			r.disk = f.disk
			if f.kind != gitDeleted && f.kind != gitUntracked {
				r.workID = f.after
			}
		}
	}
	a.startStage(r)
}
