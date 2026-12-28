package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
)

// Like the two sidebar trees, the index covers the repository and the
// working tree covers only the open project. Use one patch for tracked
// files, including the two different sides of a partly staged file.
func (g gitStatus) changesOverview(ctx context.Context, root string, staged bool) ([]overviewFile, error) {
	args := []string{"diff", "--no-abbrev", "--no-ext-diff", "--ignore-submodules=none", "--diff-filter=u"}
	if staged {
		args = append(args, "--cached", "--no-relative", "--find-renames")
	} else {
		args = append(args, "--relative", "--no-renames")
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
	slices.SortFunc(files, func(a, b overviewFile) int { return strings.Compare(a.name, b.name) })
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

func (a *app) openChangesOverview(e entry) {
	g := a.git.gitStatus
	title, count := "Staging area → Working tree", g.workCount
	if e.staged {
		title, count = "HEAD → Staged", len(g.staged)
	}
	o := loadOverview(a.root, title, count, func(ctx context.Context, root string) ([]overviewFile, error) {
		return g.changesOverview(ctx, root, e.staged)
	})
	a.review = &gitReview{item: e, page: o, cancel: o.cancel, labelAt: gitProgressDeadline()}
	a.hold.wait(a.review.labelAt)
	a.stopScroll()
	if a.drag == "overviewSelect" || a.drag == "overviewScroll" {
		a.drag = ""
	}
	a.paint = true
}

// Take the same route as the sidebar, even when the file is folded away.
func (a *app) openChangeFromOverview(name string, line int) {
	a.selectGit(entry{name: name, staged: a.review.item.staged})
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
