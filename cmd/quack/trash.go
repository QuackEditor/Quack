package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/remotehost"
)

type trashRequest struct {
	sftp     *sshProject
	captured []string
	remote   *remoteServer
	request  remotehost.Request
	name     string
	info     os.FileInfo
	done     chan error
}

func (a *app) trashing() bool { return a.trash != nil && a.trash.done != nil }

func withinEntry(name, parent string) bool {
	return name == parent || strings.HasPrefix(name, parent+string(filepath.Separator))
}

// Resolve only the parent. Deleting a symbolic link moves the link itself.
func trashTarget(root, name string) (string, os.FileInfo, error) {
	if !filepath.IsLocal(name) || name == "." || filepath.Clean(name) != name {
		return "", nil, os.ErrInvalid
	}
	path := filepath.Join(root, name)
	parent := filepath.Dir(path)
	if resolved, err := filepath.EvalSymlinks(parent); err != nil || resolved != parent {
		return "", nil, os.ErrInvalid
	}
	info, err := os.Lstat(path)
	return path, info, err
}

func (a *app) promptTrash(item entry) {
	root, rel, r, e := a.fileTarget(item.name)
	if e != nil || rel == "." {
		a.message("Choose an item inside a workspace folder")
		return
	}
	if r != nil && (r.server == nil && !r.sftp.Load() || a.restricted()) {
		a.message("Trash is unavailable on this host")
		return
	}
	if a.moving != nil {
		a.message(waitForRename)
		return
	}
	if a.saving != nil {
		a.message("Wait for the save to finish before deleting")
		return
	}
	if j := a.copying; j != nil && (withinEntry(j.source, item.name) || withinEntry(item.name, j.source)) {
		a.message("Wait for the copy to finish before deleting this item")
		return
	}
	if r != nil && r.sftp.Load() {
		name := filepath.ToSlash(rel)
		v, err := r.call(sshRequest{Op: "trashReview", Name: name}, nil, nil)
		if a.warnError(err) || v.Dir != item.dir {
			return
		}
		a.selectEntry(item.name)
		a.trash = &trashRequest{name: item.name, sftp: r, request: remotehost.Request{Target: name, Revision: v.Rev}}
		a.dialog, a.focus, a.closeFocus = "trash", "dialog", closeCancel
		a.dialogPressed = noPart
		a.paint = true
		return
	}
	if r != nil {
		server := r.server
		request := remotehost.Request{Op: "trash-review", Target: filepath.ToSlash(rel), Directory: item.dir}
		a.asyncScan(func(ctx context.Context) func() {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			reply, err := server.request(ctx, request)
			return func() {
				if a.warnError(err) {
					return
				}
				if a.remoteFor(item.name) != r || r.server != server || a.restricted() || a.saving != nil || a.moving != nil || a.trash != nil || a.dialog != "" {
					return
				}
				request.Op, request.Revision = "trash", reply.Revision
				a.selectEntry(item.name)
				a.trash = &trashRequest{name: item.name, remote: server, request: request}
				a.dialog, a.focus, a.closeFocus = "trash", "dialog", closeCancel
				a.dialogPressed = noPart
				a.paint = true
			}
		})
		return
	}
	_, info, err := trashTarget(root, rel)
	if err != nil || info.IsDir() != item.dir {
		a.rebuild()
		a.notify(iconWarning, "This item has changed or is no longer available")
		return
	}
	a.selectEntry(item.name)
	a.trash = &trashRequest{name: item.name, info: info}
	a.dialog, a.focus, a.closeFocus = "trash", "dialog", closeCancel
	a.dialogPressed = noPart
	a.paint = true
}

func (t *trashRequest) move(s *session, p preferences, writer *timelineWriter) error {
	t.captured = nil
	if t.sftp != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_, err := t.sftp.exchange(ctx, &t.sftp.saves, sshRequest{Op: "trash", Name: t.request.Target, Rev: t.request.Revision}, nil, nil)
		return err
	}
	if t.remote != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		if writer != nil && p.TimelineSSH {
			if err := t.backupSSH(ctx, s.state, p, writer); err != nil {
				return err
			}
		}
		_, err := t.remote.request(ctx, t.request)
		if err == nil {
			t.recordDeleted(writer, p)
		}
		return err
	}
	root, rel, r, e := s.fileTarget(t.name)
	if e != nil || r != nil {
		return os.ErrInvalid
	}
	path, current, err := trashTarget(root, rel)
	if err != nil || !os.SameFile(t.info, current) {
		return errors.New("The item changed while the dialog was open")
	}
	if writer != nil {
		t.captured = captureDeleted(&session{root: root, state: s.state}, p, writer, rel)
		_, current, err = trashTarget(root, rel)
		if err != nil || !os.SameFile(t.info, current) {
			return errors.New("The item changed before it could be moved to Trash")
		}
	}
	// The desktop handles mount-specific Trash locations and restore metadata.
	// Never fall back to unlinking a file when trashing is unavailable.
	err = systemTrash(path)
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("Install gio to use the system Trash")
	}
	if err != nil {
		return errors.New("Could not move to Trash. Check drive permissions.")
	}
	t.recordDeleted(writer, p)
	return nil
}

// Backups precede Trash, but only a successful move is a deletion.
func (t *trashRequest) recordDeleted(w *timelineWriter, p preferences) {
	when := time.Now().UnixNano()
	for i, dir := range t.captured {
		j := timelineWrite{dir: dir, event: timelineDelete, when: when, versions: max(1, p.TimelineVersions)}
		if i == len(t.captured)-1 {
			j.budget = p.TimelineBudget
			j.done = make(chan struct{})
		}
		w.queue <- j
		if j.done != nil {
			<-j.done
		}
	}
}

func (a *app) finishTrash() {
	t := a.trash
	select {
	case err := <-t.done:
		a.trash, a.dialog, a.focus = nil, "", "tree"
		a.rebuild()
		if a.warnError(err) {
			return
		}
		// Keep open buffers and drafts available, including unloaded tabs.
		for _, tab := range a.Tabs {
			if withinEntry(tab.Name, t.name) {
				tab.setFileError(os.ErrNotExist)
			}
		}
		a.git.requested = true
		a.scheduleSearch()
		if t.sftp != nil {
			a.notify(iconCheck, "Moved to .quack-trash")
		} else {
			a.notify(iconCheck, "Moved to Trash")
		}
	default:
	}
}

// Bind all captured paths to the reviewed host and subtree. Never trust a
// helper-supplied path as a local filename or as a different project.
func (t *trashRequest) backupSSH(ctx context.Context, state string, p preferences, w *timelineWriter) error {
	if !p.TimelineSSH || state == "" {
		return nil
	}
	target, ok := sshName(t.request.Target)
	if !ok {
		return os.ErrInvalid
	}
	if !t.request.Directory && !p.timelineEligible(target, true) {
		return nil
	}
	q := t.request
	q.Op = "trash-backup"
	q.InputSize = clamp(p.TimelineSize, 1, 32) << 20
	for pattern := range strings.SplitSeq(p.TimelineExclude, ",") {
		if pat := strings.TrimSpace(pattern); pat != "" {
			q.Args = append(q.Args, filepath.ToSlash(pat))
		}
	}
	result, err := t.remote.request(ctx, q)
	if err != nil {
		return err
	}
	s := &session{root: t.remote.project.url, remote: t.remote.project, state: state}
	var last timelineWrite
	remaining := 32 << 20
	if len(result.Metadata) > 1000 {
		return os.ErrInvalid
	}
	for path, data := range result.Metadata {
		name, ok := sshName(path)
		if !ok || !withinEntry(name, target) || !t.request.Directory && name != target || len(data) > min(remaining, q.InputSize) {
			return os.ErrInvalid
		}
		remaining -= len(data)
		if !recoveryPath(name) || !p.timelineEligible(name, true) || binarySample(data, false) {
			continue
		}
		if last.dir != "" {
			last.budget = 0
			w.queue <- last
		}
		last = s.timelineJob(name, p)
		t.captured = append(t.captured, last.dir)
		last.after, last.when = data, time.Now().UnixNano()
	}
	if last.dir != "" {
		last.done = make(chan struct{})
		w.queue <- last
		<-last.done
	}
	return nil
}
