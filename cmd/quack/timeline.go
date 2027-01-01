package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Each project owns a serial writer. Only owned bytes cross the save
// boundary: the document's old backing file can be closed or overwritten.
type timelineWriter struct {
	queue           chan timelineWrite
	done            chan struct{}
	failed, changed atomic.Bool
}
type timelineWrite struct {
	dir, name               string
	done                    chan struct{}
	before, after           []byte
	original                bool
	when                    int64
	versions, budget, limit int
}
type timelineCapture struct {
	writer *timelineWriter
	job    timelineWrite
}

func (s *session) timelineDir(name string) string {
	if s.state == "" {
		return ""
	}
	root, rel, _, err := s.fileTarget(name)
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(filepath.Dir(s.state)), "timeline", sessionID(root), sessionID(rel))
}

func (p preferences) timelineEligible(name string, remote bool) bool {
	if remote && !p.TimelineSSH {
		return false
	}
	for pat := range strings.SplitSeq(p.TimelineExclude, ",") {
		pat = strings.TrimSpace(pat)
		if ok, _ := filepath.Match(pat, filepath.Base(name)); ok {
			return false
		}
		if ok, _ := filepath.Match(filepath.FromSlash(pat), name); ok {
			return false
		}
	}
	return true
}

func (a *app) captureTimeline(name string, d *document) timelineCapture {
	p := a.prefs
	_, rel, r, err := a.fileTarget(name)
	if err != nil {
		return timelineCapture{}
	}
	if a.state == "" || d.binary() || d.root.fileTree(d.hasBOM()).len() > clamp(p.TimelineSize, 1, 32)<<20 || !p.timelineEligible(rel, r != nil) {
		return timelineCapture{}
	}
	return timelineCapture{a.timelineWriter(), p.timelineJob(a.timelineDir(name), rel)}
}

func (p preferences) timelineJob(dir, name string) timelineWrite {
	return timelineWrite{dir: dir, name: name, versions: max(1, p.TimelineVersions), budget: p.TimelineBudget, limit: clamp(p.TimelineSize, 1, 32) << 20}
}

func (a *app) timelineWriter() *timelineWriter {
	if a.timeline == nil {
		w := &timelineWriter{queue: make(chan timelineWrite, 1), done: make(chan struct{})}
		a.timeline = w
		go func() {
			defer close(w.done)
			for job := range w.queue {
				if err := job.store(); err != nil {
					w.failed.Store(true)
				}
				if job.done != nil {
					close(job.done)
				}
				w.changed.Store(true)
				postWake()
			}
		}()
	}
	return a.timeline
}

func (c timelineCapture) save(d *document, write func() error, existing bool) error {
	if c.writer == nil || existing && !d.dirty() {
		return write()
	}
	j := c.job
	ctx := context.Background()
	var err error
	if existing && d.saved.fileTree(d.savedBOM).len() <= j.limit {
		j.before, err = treeBytes(ctx, d.saved.fileTree(d.savedBOM))
		j.original = err == nil
	}
	if err == nil {
		j.after, err = treeBytes(ctx, d.root.fileTree(d.hasBOM()))
	}
	if e := write(); e != nil {
		return e
	}
	if err != nil {
		c.writer.failed.Store(true)
		return nil
	}
	j.when = time.Now().UnixNano()
	c.writer.queue <- j
	return nil
}

type snapshot struct {
	path                            string
	when                            int64
	original, lines, added, removed int
}

// The filename holds the sortable save time and stats so listing versions
// never needs to decompress their contents.
func (v *snapshot) parse(name string) bool {
	if !strings.HasSuffix(name, ".gz") {
		return false
	}
	n, err := fmt.Sscanf(name, "%d_%d_%d_%d_%d.gz", &v.when, &v.original, &v.lines, &v.added, &v.removed)
	return n == 5 && err == nil
}

func snapshots(dir string) ([]snapshot, error) {
	if dir == "" {
		return nil, nil
	}
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	var list []snapshot
	for _, e := range entries {
		var v snapshot
		if !e.Type().IsRegular() || !v.parse(e.Name()) {
			continue
		}
		v.path = filepath.Join(dir, e.Name())
		list = append(list, v)
	}
	return list, err
}

func readSnapshot(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	z, err := gzip.NewReader(f)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	return readBounded(z)
}

func (j timelineWrite) store() error {
	if err := os.MkdirAll(j.dir, 0700); err != nil {
		return err
	}
	// Snapshot directories are hashed. Keep the relative path alongside the
	// versions so missing files can be discovered without scanning the project.
	if j.name != "" {
		path := filepath.Join(j.dir, "path")
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			if err := atomicWrite(path, 0600, func(w io.Writer) error { _, err := io.WriteString(w, j.name); return err }, nil); err != nil {
				return err
			}
		}
	}
	list, err := snapshots(j.dir)
	if err != nil {
		return err
	}
	var prev []byte
	if len(list) > 0 {
		last := list[len(list)-1]
		j.when = max(j.when, last.when+2)
		prev, err = readSnapshot(last.path)
		if err != nil {
			return err
		}
	}
	add := func(data []byte, when int64, original int) error {
		if len(list) > 0 && bytes.Equal(prev, data) {
			return nil
		}
		body := data[bomSize(data):]
		lines := bytes.Count(body, []byte{'\n'})
		if len(body) > 0 && body[len(body)-1] != '\n' {
			lines++
		}
		plus, minus := lines, 0
		if len(list) > 0 {
			plus = 0
			diff, e := compareLines(context.Background(), prev[bomSize(prev):], leaf(region(inserted(body), 0, len(body))))
			if e != nil {
				plus, minus = -1, -1
			} else {
				for _, h := range diff.hunks {
					plus += h.added
					minus += h.removed
				}
			}
		}
		path := filepath.Join(j.dir, fmt.Sprintf("%019d_%d_%d_%d_%d.gz", when, original, lines, plus, minus))
		err := writeSnapshot(path, data)
		if err == nil {
			list = append(list, snapshot{path: path})
			prev = data
		}
		return err
	}
	if len(list) == 0 && j.original {
		if err := add(j.before, j.when-1, 1); err != nil {
			return err
		}
	}
	if err := add(j.after, j.when, 0); err != nil {
		return err
	}
	for _, v := range list[:max(0, len(list)-j.versions)] {
		if err := os.Remove(v.path); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if j.budget > 0 {
		return trimTimeline(filepath.Dir(filepath.Dir(j.dir)), int64(j.budget)<<20)
	}
	return nil
}

func trimTimeline(root string, limit int64) error {
	type item struct {
		path string
		size int64
	}
	var files []item
	var total int64
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		var v snapshot
		if d.Type().IsRegular() && v.parse(d.Name()) {
			info, e := d.Info()
			if e != nil {
				return e
			}
			files = append(files, item{path, info.Size()})
			total += info.Size()
		}
		return nil
	})
	if err != nil {
		return err
	}
	slices.SortFunc(files, func(x, y item) int { return strings.Compare(filepath.Base(x.path), filepath.Base(y.path)) })
	for _, v := range files {
		if total <= limit {
			break
		}
		if err := os.Remove(v.path); err != nil && !os.IsNotExist(err) {
			return err
		}
		total -= v.size
	}
	return nil
}

// Publish complete files only. Unlike the document itself, a snapshot can
// wait for the OS to flush it with other writes.
var timelineCompressors = sync.Pool{New: func() any {
	z, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return z
}}

func writeSnapshot(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".saving-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	z := timelineCompressors.Get().(*gzip.Writer)
	z.Reset(f)
	_, err = z.Write(data)
	if e := z.Close(); err == nil {
		err = e
	}
	z.Reset(nil)
	timelineCompressors.Put(z)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
