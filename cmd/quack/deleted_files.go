package main

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Trash is still the primary backup. Bound the extra work for large folders
// and never follow a link or descend into Git's private data.
func captureDeleted(s *session, p preferences, w *timelineWriter, name string) []string {
	var dirs []string
	remaining, files := 32<<20, 1000
	var last timelineWrite
	filepath.WalkDir(filepath.Join(s.root, name), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(s.root, path)
		if err != nil || !recoveryPath(rel) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() || !p.timelineEligible(rel, false) {
			return nil
		}
		j := s.timelineJob(rel, p)
		info, err := d.Info()
		if err != nil {
			return nil
		}
		data := readTimelineFile(path, info, min(remaining, j.limit))
		if data == nil {
			return nil
		}
		// Enforce the global budget once for the whole batch.
		if last.dir != "" {
			last.budget = 0
			w.queue <- last
		}
		j.after, j.when = data, time.Now().UnixNano()
		dirs = append(dirs, j.dir)
		last = j
		remaining -= len(data)
		files--
		if files == 0 || remaining == 0 {
			return fs.SkipAll
		}
		return nil
	})
	// The serial writer may still be finishing a recent save.
	if last.dir != "" {
		last.done = make(chan struct{})
		w.queue <- last
		<-last.done
	}
	return dirs
}

func recoveryPath(name string) bool {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." {
		return false
	}
	for part := range strings.SplitSeq(filepath.ToSlash(name), "/") {
		if strings.EqualFold(part, ".git") {
			return false
		}
	}
	return true
}

type deletedFile struct {
	name     string
	versions []snapshot
}

func missingHistory(root, dir, name, folder string, p preferences) deletedFile {
	if !recoveryPath(name) || !p.timelineEligible(name, false) || folder != "" && !withinEntry(name, folder) {
		return deletedFile{}
	}
	if _, err := os.Lstat(filepath.Join(root, name)); !os.IsNotExist(err) {
		return deletedFile{}
	}
	return historyVersions(root, dir, name)
}

// Older snapshots have only a hash. A supplied relative path lets us
// locate them under every possible project root and record their name.
func olderHistory(root, dir, name, folder string, p preferences) (deletedFile, error) {
	if !recoveryPath(name) || !p.timelineEligible(name, false) || folder != "" && !withinEntry(name, folder) {
		return deletedFile{}, nil
	}
	lock, err := lockTimeline(dir)
	if err != nil {
		return deletedFile{}, err
	}
	defer lock.Close()
	if err := importTimeline(dir, filepath.Join(root, name)); err != nil {
		return deletedFile{}, err
	}
	return missingHistory(root, dir, name, folder, p), nil
}

func historyVersions(root, dir, name string) deletedFile {
	versions, err := snapshots(filepath.Join(dir, sessionID(timelineFull(root, name))))
	if err != nil || len(versions) == 0 {
		return deletedFile{}
	}
	slices.Reverse(versions)
	return deletedFile{name, versions}
}

func deletedFiles(ctx context.Context, root, dir, folder string, p preferences) ([]deletedFile, bool, error) {
	return deletedHistory(ctx, root, dir, folder, p, nil)
}

func deletedHistory(ctx context.Context, root, dir, folder string, p preferences, r *sshProject) ([]deletedFile, bool, error) {
	var candidates []string
	var files []deletedFile
	lock, err := lockTimeline(dir)
	if err != nil {
		return nil, false, err
	}
	legacy, err := visitTimelines(ctx, dir, root, folder, func(full, name string) error {
		if p.timelineEligible(name, r != nil) {
			candidates = append(candidates, name)
		}
		return nil
	})
	lock.Close()
	if err != nil {
		return nil, false, err
	}
	if r == nil {
		for _, name := range candidates {
			if ctx.Err() != nil {
				return nil, false, ctx.Err()
			}
			if f := missingHistory(root, dir, name, folder, p); f.name != "" {
				files = append(files, f)
			}
		}
	}
	if r != nil {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		for batch := range slices.Chunk(candidates, 128) {
			names := make([]string, len(batch))
			for i, name := range batch {
				names[i] = filepath.ToSlash(name)
			}
			result, err := r.exchange(ctx, &r.checks, sshRequest{Op: "stats", Files: names}, nil, nil)
			if err != nil {
				return nil, false, err
			}
			for i, name := range names {
				if result.Files[name].Missing {
					if v := historyVersions(root, dir, batch[i]); v.name != "" {
						files = append(files, v)
					}
				}
			}
		}
		legacy = false
	}
	slices.SortStableFunc(files, func(a, b deletedFile) int { return cmp.Compare(b.versions[0].when, a.versions[0].when) })
	return files, legacy, nil
}

func savedAt(v snapshot) string { return time.Unix(0, v.when).Format("02 Jan 2006 15:04:05") }

func (a *app) recoverDeletedFiles(folder string) {
	if !a.commandAvailable(command{id: recoverDeleted}) {
		return
	}
	if a.workspace != nil && folder == "" {
		var choices []menuAction
		for _, f := range a.workspace.folders {
			if f.ssh == nil || a.WorkspaceSSH[f.Path] && a.prefs.TimelineSSH {
				choices = append(choices, choice(iconFolder, f.label(), func() { a.recoverDeletedFiles(f.key) }))
			}
		}
		if len(choices) == 0 {
			a.message("No folders with Timeline enabled")
			return
		}
		a.syncMenu(choice(iconTimeline, "Recover Deleted File", nil), choices...)
		return
	}
	root, rel, r, err := a.fileTarget(folder)
	if err != nil || r != nil && !a.prefs.TimelineSSH {
		a.message("Choose a connected folder with Timeline enabled")
		return
	}
	prefix := ""
	if f, _ := a.folderFor(folder); f != nil {
		prefix = f.key
	}
	if rel == "." {
		rel = ""
	}
	folder = rel
	dir, p := a.timelineFiles(), a.prefs
	a.asyncScan(func(ctx context.Context) func() {
		files, legacy, err := deletedHistory(ctx, root, dir, folder, p, r)
		return func() {
			if err != nil {
				a.notify(iconWarning, err.Error())
				return
			}
			if len(files) == 0 && !legacy {
				a.message("No deleted files with local history")
				return
			}
			var items []menuAction
			for _, file := range files {
				file.name = filepath.Join(prefix, file.name)
				items = append(items, choice(iconTimeline, file.name, func() { a.recoverVersion(file) }).noted(savedAt(file.versions[0])))
			}
			// Before recovery support, a Timeline directory only contained
			// the hash of its relative path. The original name can still locate it.
			if legacy {
				items = append(items, choice(iconSearch, "Find older history by path...", func() {
					a.askText("Original project-relative path", "", func(name string) {
						a.asyncScan(func(ctx context.Context) func() {
							file, err := olderHistory(root, dir, filepath.FromSlash(name), folder, p)
							return func() {
								if err != nil {
									a.notify(iconWarning, err.Error())
								} else if file.name == "" {
									a.message("No deleted file with local history at this path")
								} else {
									file.name = filepath.Join(prefix, file.name)
									a.recoverVersion(file)
								}
							}
						})
					})
				}))
			}
			a.syncMenu(choice(iconTimeline, "Recover Deleted File", nil), items...)
		}
	})
}

func (a *app) recoverVersion(file deletedFile) {
	var items []menuAction
	for i, v := range file.versions {
		label := "Restore · " + savedAt(v)
		item := choice(iconUndo, label, func() {
			if a.copying != nil || a.saving != nil || a.moving != nil || a.trash != nil || a.gitJob != nil {
				a.message("Wait for the file operation to finish")
				return
			}
			j := &copyJob{source: file.name, target: file.name, recovery: true, done: make(chan error, 1)}
			root, rel, r, err := a.fileTarget(file.name)
			if err != nil || r != nil && !a.prefs.timelineEligible(rel, true) {
				a.message("Folder unavailable")
				return
			}
			a.copying = j
			capture := timelineCapture{a.timelineWriter(), a.timelineJob(file.name, a.prefs)}
			go func() {
				j.done <- capture.recoverDeleted(root, rel, r, v.path)
			}()
		})
		if i == 0 {
			item = item.noted("Latest")
		} else if v.original != 0 {
			item = item.noted("Original")
		}
		items = append(items, item)
	}
	a.syncMenu(choice(iconTimeline, file.name, nil), items...)
}

// Read and verify the whole snapshot before creating anything. An exclusive
// create protects files recreated by another window while the picker was open.
func (c timelineCapture) recoverDeleted(root, name string, remote *sshProject, path string) error {
	if !recoveryPath(name) {
		return os.ErrInvalid
	}
	data, err := readSnapshot(path)
	if err != nil {
		return err
	}
	if remote != nil {
		err = remote.writeRecovered(name, data)
	} else {
		err = writeRecovered(root, name, data)
	}
	if err == nil && c.writer != nil {
		j := c.job
		j.after, j.when, j.event = data, time.Now().UnixNano(), timelineRestore
		j.eventDetail = "recovery"
		j.done = make(chan struct{})
		c.writer.queue <- j
		<-j.done
	}
	return err
}

func writeRecovered(root, name string, data []byte) error {
	project, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer project.Close()
	parent := ""
	parts := strings.Split(filepath.ToSlash(name), "/")
	for _, part := range parts[:len(parts)-1] {
		parent = filepath.Join(parent, part)
		if err := project.Mkdir(parent, 0755); err != nil && !errors.Is(err, os.ErrExist) {
			return err
		}
		info, err := project.Lstat(parent)
		if err != nil || !info.IsDir() {
			return errors.New("parent is not a regular folder")
		}
	}
	f, err := project.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	created, _ := f.Stat()
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil && created != nil {
		if now, e := project.Lstat(name); e == nil && os.SameFile(created, now) {
			project.Remove(name)
		}
	}
	return err
}

// The existing Save As protocol creates parent directories and installs
// the file exclusively, even if a different window recreated it meanwhile.
func (r *sshProject) writeRecovered(name string, data []byte) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	content := (*tree)(nil).replace(0, 0, string(data))
	_, err := r.exchange(ctx, &r.saves, sshRequest{Op: "newContent", Name: filepath.ToSlash(name), Size: len(data), Parents: true}, nil, content)
	return err
}
