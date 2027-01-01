package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"

	"github.com/QuackEditor/Quack/internal/remotehost"
)

// Only the result and view state live on the desktop. Git supplies all
// three index versions again on resume. A changed conflict is never
// overwritten with a stale draft.
type workspaceResult struct {
	Signature                                   string
	Data                                        []byte
	Cursor, Anchor, Scroll, WrapSub, Horizontal int
}

func (w *workspaceMerge) draftPath(a *app, name string) string {
	if a.state == "" {
		return ""
	}
	r := w.repo
	return filepath.Join(filepath.Dir(a.state), "merges", sessionID(r.root+"\x00"+r.status.head+"\x00"+r.mergeHead), sessionID(name)+".json")
}
func (w *workspaceMerge) clearDraft(a *app, name string) {
	if path := w.draftPath(a, name); path != "" {
		os.Remove(path)
		os.Remove(filepath.Dir(path))
	}
}
func (w *workspaceMerge) clearDrafts(a *app) {
	for _, f := range a.syncUI.conflicts.files {
		w.clearDraft(a, f.name)
	}
}
func (c *mergeEditor) saveDraft() error {
	if c.workspace == nil {
		return c.record.save()
	}
	if c.draftPath == "" {
		return nil
	}
	d := c.record.Conflict
	v := workspaceResult{d.Signature, d.Result.Data, d.Cursor, d.Anchor, d.Scroll, d.WrapSub, d.Horizontal}
	if err := os.MkdirAll(filepath.Dir(c.draftPath), 0700); err != nil {
		return err
	}
	return atomicWrite(c.draftPath, 0600, func(w io.Writer) error { return json.NewEncoder(w).Encode(v) }, nil)
}
func (a *app) loadWorkspaceConflict(w *workspaceMerge, name string, wanted func() bool) {
	if !a.leaveMerge() {
		return
	}
	root, rel, _, err := a.fileTarget(name)
	if err != nil || root != w.repo.root || w.repo.status.paths[rel].kind != gitConflict {
		a.message("Refresh this merge before resolving")
		return
	}
	q := remotehost.GitRequest{Operation: "ReadConflict", Tip: w.repo.mergeHead, Name: filepath.ToSlash(rel)}
	a.workspaceGitRead(w.repo, q, false, func(r folderRepo, g remotehost.GitReply) {
		if a.syncUI.workspaceMerge != w || !wanted() {
			return
		}
		v := g.Conflict
		if v == nil || v.Revision == "" {
			a.message("The helper cannot load this conflict")
			return
		}
		toFile := func(f remotehost.MergeFile) syncFile { return syncFile{Mode: f.Mode, Data: f.Data} }
		d := &conflictDraft{Name: name, Stage: "merge", Signature: v.Revision, Base: toFile(v.Base), Before: toFile(v.Disk), Left: toFile(v.Current), Right: toFile(v.Incoming)}
		d.Result = d.Before
		if d.Result.Mode == "" {
			d.Result = d.Left
			if d.Result.Mode == "" {
				d.Result = d.Right
			}
		}
		if !(d.Left.text() && d.Right.text() || d.gone() >= 0) || !d.Result.text() {
			var items []menuAction
			for i, side := range []syncFile{d.Left, d.Right} {
				label := []string{"Use Current", "Use Incoming"}[i]
				use := choice(iconCheck, label, func() { d.Result = side; a.applyWorkspaceConflict(w, d, true, []string{"current", "incoming"}[i]) })
				if side.Mode == "" {
					use.label = "Accept Deletion"
					use = use.risky()
				}
				items = append(items, use)
			}
			a.syncMenu(choice(iconFile, name, nil), append([]menuAction{cancelChoice()}, items...)...)
			return
		}
		path := w.draftPath(a, name)
		if path != "" {
			data, err := os.ReadFile(path)
			var draft workspaceResult
			if err == nil && json.Unmarshal(data, &draft) == nil {
				if draft.Signature != d.Signature {
					a.syncMenu(choice(iconWarning, "File changed · earlier merge result kept", nil), cancelChoice(),
						choice(iconNewFile, "Open Earlier Result in New Tab", func() {
							doc := blankDocument(a.untitledName())
							doc.typeText(string(draft.Data), false)
							a.openUntitled(doc)
						}),
						choice(iconClose, "Discard Earlier Result and Reload", func() { w.clearDraft(a, name); a.openConflictFile(name) }).risky())
					return
				}
				d.Result.Data = draft.Data
				d.Cursor, d.Anchor, d.Scroll, d.WrapSub, d.Horizontal = draft.Cursor, draft.Anchor, draft.Scroll, draft.WrapSub, draft.Horizontal
			} else if !os.IsNotExist(err) {
				a.notify(iconWarning, "Could not read the previous result · "+name)
				return
			}
		}
		c := &mergeEditor{snap: r.snapshot, record: &syncRecord{Conflict: d}, workspace: w, incoming: w.incoming, draftPath: path}
		a.editConflict(c)
	})
}

func (a *app) applyWorkspaceConflict(w *workspaceMerge, d *conflictDraft, stage bool, mode string) {
	if w != a.syncUI.workspaceMerge || a.gitBusy() {
		a.message("Wait for the current Git operation")
		return
	}
	root, rel, _, err := a.fileTarget(d.Name)
	if err != nil || root != w.repo.root {
		return
	}
	q := remotehost.GitRequest{Operation: "SaveConflict", Name: filepath.ToSlash(rel), Tip: w.repo.mergeHead, ConflictRevision: d.Signature, Mode: mode}
	if stage {
		q.Operation = "ResolveConflict"
	}
	if mode == "result" {
		if d.Result.Mode == "" {
			if d.Left.Mode == "" {
				q.Mode = "current"
			} else {
				q.Mode = "incoming"
			}
		} else {
			if len(d.Result.Data) > remotehost.MaxMergeFile {
				a.message("Merge result is larger than 8 MiB")
				return
			}
			q.Result = d.Result.Data
		}
	}
	c := a.syncUI.editor
	a.closeMerge()
	a.submitMerge(w.repo, mergeJob{editor: c, request: q, name: d.Name, incoming: w.incoming})
}
