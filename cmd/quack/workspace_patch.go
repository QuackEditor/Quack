package main

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/remotehost"
)

// Read a bounded patch where the repository lives, then reuse the normal
// overview parser, folding controls and syntax rendering on the desktop.
func (repo folderRepo) patch(ctx context.Context, op, name string) (*commitOverview, error) {
	title := repo.label() + " · "
	switch op {
	case "CommitPatch", "MergePatch":
		if len(name) != 40 && len(name) != 64 {
			return nil, errors.New("Invalid Git commit")
		}
		title += name[:7]
	case "RangePatch":
		base, tip, ok := strings.Cut(name, "..")
		if !ok || !validMergeID(base) || !validMergeID(tip) {
			return nil, errors.New("Invalid Git comparison")
		}
		title += shortRef(base) + " → " + shortRef(tip)
	case "WorkingPatch":
		title += filepath.Base(name) + " · Unstaged"
	case "StagedPatch":
		title += filepath.Base(name) + " · Staged"
	default:
		return nil, errors.New("Unknown preview")
	}
	q := remotehost.GitRequest{Operation: op, Name: filepath.ToSlash(name)}
	if op == "MergePatch" {
		q.Tip = name
		title += " · Incoming"
	}
	result, err := repo.gitRequest(ctx, q)
	if err != nil {
		return nil, err
	}
	files, err := readPatch(bytes.NewReader(result.Data))
	if err != nil {
		return nil, err
	}
	o := &commitOverview{title: title, count: len(files), files: files, external: true, kept: true, cancel: func() {}}
	if len(files) == 0 {
		o.note = noChangesLabel
	}
	for _, f := range files {
		o.added += f.added
		o.removed += f.removed
	}
	return o, nil
}
func (a *app) showWorkspacePatch(repo folderRepo, op, name string) {
	a.showReviewPatch(repo, op, name, nil)
}

func (a *app) showReviewPatch(repo folderRepo, op, name string, review func(*app)) {
	if !a.repoAvailable(repo) {
		a.message("Folder unavailable")
		return
	}
	a.asyncScan(func(ctx context.Context) func() {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		o, err := repo.patch(ctx, op, name)
		return func() {
			if err != nil {
				a.notify(iconWarning, err.Error())
				return
			}
			if !a.repoAvailable(repo) {
				return
			}
			o.reviewMerge = review
			_ = a.openReadOnlyDiff("\x00workspace-patch:"+sessionID(repo.root)+"\x00"+op+"\x00"+name, o, nil)
		}
	})
}
