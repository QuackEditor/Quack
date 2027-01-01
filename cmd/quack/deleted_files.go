package main

import (
	"cmp"
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// Trash is still the primary backup. Bound the extra work for large folders
// and never follow a link or descend into Git's private data.
func captureDeleted(s *session, p preferences, w *timelineWriter, name string) {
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
		j := p.timelineJob(s.timelineDir(rel), rel)
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > int64(min(remaining, j.limit)) {
			return nil
		}
		f, err := openCopySource(path, false)
		if err != nil {
			return nil
		}
		defer f.Close()
		current, err := f.Stat()
		if err != nil || !os.SameFile(info, current) {
			return nil
		}
		data, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
		if err != nil || int64(len(data)) != info.Size() || binarySample(data, false) {
			return nil
		}
		// Enforce the global budget once for the whole batch.
		if last.dir != "" {
			last.budget = 0
			w.queue <- last
		}
		j.after, j.when = data, time.Now().UnixNano()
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
	versions, err := snapshots(filepath.Join(dir, sessionID(name)))
	if err != nil || len(versions) == 0 {
		return deletedFile{}
	}
	slices.Reverse(versions)
	return deletedFile{name, versions}
}

func deletedFiles(ctx context.Context, root, dir, folder string, p preferences) ([]deletedFile, bool, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	var files []deletedFile
	legacy := false
	for _, entry := range entries {
		if ctx.Err() != nil {
			return nil, false, ctx.Err()
		}
		if !entry.IsDir() {
			continue
		}
		history := filepath.Join(dir, entry.Name())
		raw, err := os.ReadFile(filepath.Join(history, "path"))
		if os.IsNotExist(err) && len(entry.Name()) == sessionIDLength {
			legacy = true
		}
		if err == nil && sessionID(string(raw)) == entry.Name() {
			if f := missingHistory(root, dir, string(raw), folder, p); f.name != "" {
				files = append(files, f)
			}
		}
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
			if f.ssh == nil {
				choices = append(choices, choice(iconFolder, f.label(), func() { a.recoverDeletedFiles(f.key) }))
			}
		}
		if len(choices) == 0 {
			a.message("No local folders")
			return
		}
		a.syncMenu(choice(iconTimeline, "Recover Deleted File", nil), choices...)
		return
	}
	root, rel, r, err := a.fileTarget(folder)
	if err != nil || r != nil {
		a.message("Choose a local folder")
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
	dir, p := filepath.Dir(a.timelineDir(prefix)), a.prefs
	a.asyncScan(func(ctx context.Context) func() {
		files, legacy, err := deletedFiles(ctx, root, dir, folder, p)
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
						file := missingHistory(root, dir, filepath.FromSlash(name), folder, p)
						if file.name == "" {
							a.message("No deleted file with local history at this path")
							return
						}
						file.name = filepath.Join(prefix, file.name)
						a.recoverVersion(file)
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
		item := choice(iconRestore, label, func() {
			if a.copying != nil || a.saving != nil || a.moving != nil || a.trash != nil || a.gitJob != nil {
				a.message("Wait for the file operation to finish")
				return
			}
			j := &copyJob{source: file.name, target: file.name, recovery: true, done: make(chan error, 1)}
			root, rel, r, err := a.fileTarget(file.name)
			if err != nil || r != nil {
				a.message("Folder unavailable")
				return
			}
			a.copying = j
			go func() { j.done <- restoreDeleted(root, rel, v.path) }()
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
func restoreDeleted(root, name, path string) error {
	if !recoveryPath(name) {
		return os.ErrInvalid
	}
	data, err := readSnapshot(path)
	if err != nil {
		return err
	}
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
