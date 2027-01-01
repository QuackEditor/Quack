package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"
)

// Queue the move behind any save already handed to the writer. Folder
// renames walk recorded paths, never the contents of the moved folder.
type timelineMove struct {
	root, old, next string
	folder          bool
	info            os.FileInfo
}

func (s *session) renameTimeline(old, next string, folder bool, info os.FileInfo, p preferences) {
	root, src, remote, err := s.fileTarget(old)
	if err != nil || s.state == "" || remote != nil && !p.TimelineSSH {
		return
	}
	_, dst, _, err := s.fileTarget(next)
	if err != nil || !recoveryPath(src) || !recoveryPath(dst) {
		return
	}
	j := s.timelineJob(next, p)
	j.when = time.Now().UnixNano()
	j.move = &timelineMove{root: root, old: src, next: dst, folder: folder}
	// Capture the on-disk version for a first rename, even if the file
	// has never been saved in Quack. Never copy a draft or follow a link.
	if !folder && info != nil && p.timelineEligible(src, false) && p.timelineEligible(dst, false) {
		j.move.info = info
	}
	s.timelineWriter().queue <- j
}

func (j timelineWrite) rename() error {
	files, m := filepath.Dir(j.dir), j.move
	if m.folder {
		_, err := visitTimelines(context.Background(), files, m.root, m.old, func(full, rel string) error {
			return j.moveFile(files, full, timelineFull(m.root, m.next+rel[len(m.old):]))
		})
		return err
	}
	old := timelineFull(m.root, m.old)
	if j.after != nil {
		capture := j
		capture.dir, capture.name = filepath.Join(files, sessionID(old)), old
		if err := capture.saveSnapshot(files); err != nil {
			return err
		}
	} else if err := importTimeline(files, old); err != nil {
		return err
	}
	return j.moveFile(files, old, j.name)
}

func (j timelineWrite) moveFile(files, old, next string) error {
	src := filepath.Join(files, sessionID(old))
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return nil
	}
	if err := importTimeline(files, next); err != nil {
		return err
	}
	if err := mergeTimeline(src, files, next); err != nil {
		return err
	}
	dir := filepath.Join(files, sessionID(next))
	list, err := timelineEntries(dir, true)
	if err != nil || len(list) == 0 {
		return err
	}
	when := max(j.when, list[len(list)-1].when+1)
	label := filepath.Base(j.move.old) + " → " + filepath.Base(j.move.next)
	path := filepath.Join(dir, fmt.Sprintf("%019d.rename", when))
	if err := atomicWrite(path, 0600, func(w io.Writer) error {
		_, err := io.WriteString(w, label)
		return err
	}, nil); err != nil {
		return err
	}
	return j.prune(append(list, snapshot{path: path, renamed: true}))
}
