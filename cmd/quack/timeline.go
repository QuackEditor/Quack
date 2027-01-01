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
type timelineEvent string

const (
	timelineRename  timelineEvent = ".rename"
	timelineDelete  timelineEvent = ".delete"
	timelineRestore timelineEvent = ".restore"
)

func timelineEventType(name string) timelineEvent {
	switch ext := timelineEvent(filepath.Ext(name)); ext {
	case timelineRename, timelineDelete, timelineRestore:
		return ext
	}
	return ""
}

type timelineWrite struct {
	eventDetail             string
	event                   timelineEvent
	dir, name               string
	move                    *timelineMove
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
	return timelineCapture{a.timelineWriter(), a.timelineJob(name, p)}
}

func (s *session) timelineJob(name string, p preferences) timelineWrite {
	return timelineWrite{
		dir: s.timelineDir(name), name: s.absolutePath(name),
		versions: max(1, p.TimelineVersions), budget: p.TimelineBudget, limit: clamp(p.TimelineSize, 1, 32) << 20,
	}
}

func (s *session) timelineWriter() *timelineWriter {
	if s.timeline == nil {
		w := &timelineWriter{queue: make(chan timelineWrite, 1), done: make(chan struct{})}
		s.timeline = w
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
	return s.timeline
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
	event                           timelineEvent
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
	return timelineEntries(dir, false)
}

func timelineEntries(dir string, events bool) ([]snapshot, error) {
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
		if !e.Type().IsRegular() {
			continue
		}
		v.path = filepath.Join(dir, e.Name())
		if !v.parse(e.Name()) {
			v.event = timelineEventType(e.Name())
			if !events || v.event == "" {
				continue
			}
			if _, err := fmt.Sscanf(e.Name(), "%d"+string(v.event), &v.when); err != nil {
				continue
			}
		}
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

// Copy a file only if it still matches the entry selected for Trash or rename.
func readTimelineFile(path string, info os.FileInfo, limit int) []byte {
	if !info.Mode().IsRegular() || info.Size() > int64(limit) {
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
	return data
}

func (j timelineWrite) store() error {
	if j.move != nil && j.move.info != nil {
		j.after = readTimelineFile(j.name, j.move.info, j.limit)
	}
	files := filepath.Dir(j.dir)
	lock, err := lockTimeline(files)
	if err != nil {
		return err
	}
	defer lock.Close()
	if j.move != nil {
		err = j.rename()
	} else {
		if j.event != timelineDelete {
			err = j.saveSnapshot(files)
		}
		if err == nil && j.event != "" {
			err = j.recordEvent(j.dir, j.event, j.eventDetail)
		}
	}
	if err == nil && j.budget > 0 {
		err = trimTimeline(filepath.Dir(files), int64(j.budget)<<20)
	}
	return err
}

func (j timelineWrite) saveSnapshot(files string) error {
	if j.name != "" {
		if err := importTimeline(files, j.name); err != nil {
			return err
		}
		if err := writeTimelinePath(j.dir, j.name); err != nil {
			return err
		}
	} else if err := os.MkdirAll(j.dir, 0700); err != nil {
		return err
	}
	return j.append()
}

func (j timelineWrite) append() error {
	list, err := timelineEntries(j.dir, true)
	if err != nil {
		return err
	}
	var prev []byte
	hasPrevious := false
	if len(list) > 0 {
		j.when = max(j.when, list[len(list)-1].when+2)
		for _, last := range slices.Backward(list) {
			if last.event != "" {
				continue
			}
			prev, err = readSnapshot(last.path)
			if err != nil {
				return err
			}
			hasPrevious = true
			break
		}
	}
	add := func(data []byte, when int64, original int) error {
		if hasPrevious && bytes.Equal(prev, data) {
			return nil
		}
		body := data[bomSize(data):]
		lines := bytes.Count(body, []byte{'\n'})
		if len(body) > 0 && body[len(body)-1] != '\n' {
			lines++
		}
		plus, minus := lines, 0
		if hasPrevious {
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
			prev, hasPrevious = data, true
		}
		return err
	}
	if !hasPrevious && j.original {
		if err := add(j.before, j.when-1, 1); err != nil {
			return err
		}
	}
	if err := add(j.after, j.when, 0); err != nil {
		return err
	}
	return j.prune(list)
}

// Events share the preceding snapshot. Bound each kind separately so
// even a single retained version can show both deletion and recovery.
func (j timelineWrite) prune(list []snapshot) error {
	saves := 0
	events := make(map[timelineEvent]int)
	for _, v := range slices.Backward(list) {
		if v.event != "" {
			events[v.event]++
			if events[v.event] <= j.versions && saves < j.versions {
				continue
			}
		} else {
			saves++
			if saves <= j.versions {
				continue
			}
		}
		if err := os.Remove(v.path); err != nil && !os.IsNotExist(err) {
			return err
		}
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
		if d.Type().IsRegular() && (v.parse(d.Name()) || timelineEventType(d.Name()) != "") {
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

func (j timelineWrite) recordEvent(dir string, event timelineEvent, label string) error {
	list, err := timelineEntries(dir, true)
	if err != nil || len(list) == 0 {
		return err
	}
	when := max(j.when, list[len(list)-1].when+1)
	path := filepath.Join(dir, fmt.Sprintf("%019d%s", when, event))
	if err := atomicWrite(path, 0600, func(w io.Writer) error {
		_, err := io.WriteString(w, label)
		return err
	}, nil); err != nil {
		return err
	}
	return j.prune(append(list, snapshot{path: path, event: event}))
}
