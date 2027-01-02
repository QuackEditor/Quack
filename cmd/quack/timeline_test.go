package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTimelineLocal(t *testing.T) {
	root := t.TempDir()
	name := "note.txt"
	path := filepath.Join(root, name)
	must(t, os.WriteFile(path, []byte("original\n"), 0600))
	a := historyApp(t, root)
	a.open(name)
	d := a.doc()
	d.set(point(0))
	a.typed("new ")
	a.saveFiles(false)
	if !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	wait := func() {
		deadline := time.Now().Add(5 * time.Second)
		for !a.timeline.changed.Load() {
			if time.Now().After(deadline) {
				t.Fatal("snapshot timeout")
			}
			time.Sleep(time.Millisecond)
		}
		if a.timeline.failed.Load() {
			t.Fatal("write failed")
		}
		a.timeline.changed.Store(false)
	}
	wait()
	a.loadHistory(name)
	waitHistory(t, a)
	h := a.history
	if len(h.rows) != 2 || h.rows[1].subject != "Original version" || h.rows[0].file.plus != 1 || h.rows[0].file.minus != 1 {
		t.Fatal(h.rows)
	}
	if h.rows[0].subject != "Current" {
		t.Fatal(h.rows[0])
	}
	a.chooseHistory(1, -1, false)
	p := waitRevision(t, a)
	a.historyMenu(event{button: 3}, 0, historyHit{})
	if a.treeMenu != nil || h.selected != 1 || a.revision != p {
		t.Fatal("right-clicking Current should leave the preview and selection unchanged")
	}
	a.chooseHistory(0, -1, false)
	if a.revision != nil || a.doc() != d || a.focus != "code" {
		t.Fatal("Current should open the live document")
	}
	a.chooseHistory(1, -1, false)
	p = waitRevision(t, a)
	if p.old.root.len() != 0 || len(p.hunks) != 1 {
		t.Fatal("missing empty baseline")
	}
	a.revisionMenu(event{}, 1)
	a.chooseTreeAction(1)
	p = waitRevision(t, a)
	if p.draft != d || len(p.hunks) != 1 {
		t.Fatal("expected current draft")
	}
	a.revisionMenu(event{}, 1)
	a.chooseTreeAction(0)
	waitRevision(t, a)
	press(a, "Return", 0)
	if a.saving == nil || !a.finishSave(true) {
		t.Fatal("restore", a.notice)
	}
	wait()
	data, err := os.ReadFile(path)
	must(t, err)
	if string(data) != "original\n" {
		t.Fatal(string(data))
	}
	rows, err := localTimeline(a.timelineDir(name), name)
	must(t, err)
	if len(rows) != 4 || rows[0].subject != "Restored" || rows[2].subject != "Saved" {
		t.Fatal(rows)
	}
	if f := rows[0].file; f.plus != 1 || f.minus != 1 || f.before != rows[2].file.blob {
		t.Fatal("Restore and Save should compare with the prior contents", f)
	}
	press(a, "Z", ctrl)
	if contents(d.root) != "new original\n" {
		t.Fatal("lost draft")
	}
}

func TestTimelineLimits(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "project", "file")
	for i := 1; i <= 3; i++ {
		must(t, (timelineWrite{dir: dir, versions: 2, when: int64(i) * 100, after: []byte("one\ntwo" + strings.Repeat("!", i) + "\n")}).store())
	}
	rows, err := localTimeline(dir, "file")
	must(t, err)
	if len(rows) != 2 || rows[1].file.before != "" || rows[1].file.plus != -1 || rows[0].file.plus != 1 {
		t.Fatal(rows)
	}
	must(t, trimTimeline(root, 1))
	list, err := snapshots(dir)
	must(t, err)
	if len(list) > 0 {
		t.Fatal(list)
	}
	p := defaults()
	if p.TimelineSize != 1 || p.TimelineVersions != 100 || p.TimelineBudget != 0 || p.timelineEligible("app/.env.dev", false) || p.timelineEligible("test.key", false) || p.timelineEligible("foo", true) {
		t.Fatal("defaults")
	}
	p.TimelineSSH = true
	if !p.timelineEligible("foo", true) {
		t.Fatal("ssh opt in")
	}
}

func TestTimelineSSH(t *testing.T) {
	root, url := sshFixture(t)
	name := "remote.txt"
	path := filepath.Join(root, name)
	must(t, os.WriteFile(path, []byte("original\n"), 0600))
	a := scrollApp()
	a.session = sshOpen(t, url)
	a.rebuild()
	a.open(name)
	a.keepPreview()
	d := a.doc()
	d.typeText("one ", false)
	if !a.saveFiles(false) || !a.finishSave(true) || a.timeline != nil {
		t.Fatal("SSH should default off", a.notice)
	}
	a.prefs.TimelineSSH = true
	d.typeText("two ", false)
	if !a.saveFiles(false) || !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	for until := time.Now().Add(5 * time.Second); !a.timeline.changed.Load(); {
		if time.Now().After(until) {
			t.Fatal("no SSH snapshot")
		}
		time.Sleep(time.Millisecond)
	}
	a.loadHistory(name)
	defer a.closeHistory()
	waitHistory(t, a)
	if len(a.history.rows) != 2 {
		t.Fatal(a.history.rows)
	}
	a.revisionMenu(event{}, 1)
	a.chooseTreeAction(0)
	waitRevision(t, a)
	press(a, "Return", 0)
	if a.saving == nil || !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	data, err := os.ReadFile(path)
	must(t, err)
	if string(data) != "one original\n" {
		t.Fatal(string(data))
	}
}

func TestTimelineFilter(t *testing.T) {
	a := scrollApp()
	h := &gitHistory{file: "main.go", timelineRows: []historyCommit{{file: &fileVersion{}, when: 10, id: "1234567"}, {file: &fileVersion{local: true}, when: 20, id: "save-123"}}}
	a.history = h
	h.filterTimeline()
	if !h.rows[0].file.local {
		t.Fatal("order")
	}
	a.timelineMenu(event{})
	a.chooseTreeAction(0)
	if len(h.rows) != 1 || h.rows[0].file.local {
		t.Fatal("hide saves")
	}
	a.timelineMenu(event{})
	a.chooseTreeAction(1)
	if len(h.rows) != 1 || !h.rows[0].file.local {
		t.Fatal("hide git")
	}
}

func TestTimelineFailedSaveAndSize(t *testing.T) {
	root := t.TempDir()
	name := "note.txt"
	must(t, os.WriteFile(filepath.Join(root, name), []byte("a"), 0600))
	a := historyApp(t, root)
	a.open(name)
	d := a.doc()
	d.typeText("b", false)
	c := a.captureTimeline(name, d)
	if c.writer == nil {
		t.Fatal("missing capture")
	}
	if err := c.save(d, func() error { return os.ErrPermission }, true); err != os.ErrPermission {
		t.Fatal(err)
	}
	d.typeText(strings.Repeat("x", (1<<20)-2), false)
	if a.captureTimeline(name, d).writer == nil {
		t.Fatal("exact limit excluded")
	}
	d.bom = true
	if a.captureTimeline(name, d).writer != nil {
		t.Fatal("BOM exceeds limit")
	}
	close(a.timeline.queue)
	<-a.timeline.done
	a.timeline = nil
	rows, err := snapshots(a.timelineDir(name))
	must(t, err)
	if len(rows) != 0 {
		t.Fatal("recorded a failed save")
	}
}

func TestTimelineHeaderClose(t *testing.T) {
	a := historyApp(t, t.TempDir())
	a.loadHistory("note.txt")
	waitHistory(t, a)
	b := a.timelineCloseButton()
	filter := a.timelineFilterButton()
	if b.w == 0 || b != a.gitHeaderButton(a.commitPane().header) || filter.x+filter.w != b.x {
		t.Fatal(filter, b)
	}
	a.mouse(event{kind: evDown, button: 1, clicks: 1, x: b.x + b.w/2, y: b.y + b.h/2})
	if a.history != nil || a.treeMenu != nil {
		t.Fatal("close did not exit Timeline")
	}
}

func TestTimelineSections(t *testing.T) {
	a := historyApp(t, t.TempDir())
	a.h = 600
	a.loadHistory("note.txt")
	waitHistory(t, a)
	h := a.history
	now := time.Now()
	for _, days := range []int{0, 0, 1, 2, 3, 7, 9, 30} {
		h.rows = append(h.rows, historyCommit{when: now.AddDate(0, 0, -days).Unix()})
	}
	h.layoutTimeline(now)
	s := a.commitPane()
	if s.count != 14 {
		t.Fatal(h.display)
	}
	for i, label := range []string{"Today", "Yesterday", "2 days ago", "3 days ago", "1 week ago", "1 month ago"} {
		row := []int{0, 3, 5, 7, 9, 12}[i]
		if h.display[row].heading != label || a.historyAt(40, s.origin()+row*s.stride+4) != -1 {
			t.Fatal(row, h.display)
		}
	}
	for i, row := range h.entryRows {
		if a.historyAt(40, s.origin()+row*s.stride+4) != i {
			t.Fatal(i, row)
		}
	}
}

func TestTimelineGraphColors(t *testing.T) {
	root, run := gitFixture(t)
	write := func(text string) {
		must(t, os.WriteFile(filepath.Join(root, "note.txt"), []byte(text), 0600))
		run("add", "note.txt")
		run("commit", "-qm", text)
	}
	write("root")
	run("branch", "topic")
	run("commit", "--allow-empty", "-qm", "main")
	run("switch", "-q", "topic")
	write("side")
	run("switch", "-q", "test/main")
	run("merge", "--no-ff", "-qm", "merge", "topic")
	a := historyApp(t, root)
	a.toggleHistory()
	waitHistory(t, a)
	lanes := map[string]int{}
	for _, c := range a.history.rows {
		lanes[c.id] = c.lane
	}
	a.loadHistory("note.txt")
	waitHistory(t, a)
	if len(a.history.rows) != 2 {
		t.Fatal(a.history.rows)
	}
	for _, c := range a.history.rows {
		if lane, ok := lanes[c.id]; !ok || c.lane != lane || c.subject == "side" && lane == 0 {
			t.Fatal(c.subject, c.lane, lane)
		}
	}
}

func TestTimelineOriginalAgainstCommit(t *testing.T) {
	root, run := gitFixture(t)
	name := "note.txt"
	path := filepath.Join(root, name)
	must(t, os.WriteFile(path, []byte("same\nold\n"), 0600))
	run("add", name)
	run("commit", "-qm", "base")
	a := historyApp(t, root)
	a.open(name)
	must(t, (timelineWrite{dir: a.timelineDir(name), versions: 100, when: time.Now().UnixNano(), original: true, before: []byte("same\nnew\n"), after: []byte("saved\n")}).store())
	a.loadHistory(name)
	waitHistory(t, a)
	h := a.history
	h.hideGit = true
	h.filterTimeline()
	if len(h.rows) != 2 {
		t.Fatal(h.rows)
	}
	f := h.rows[1].file
	if f.beforeCommit != a.git.head || f.plus != 1 || f.minus != 1 {
		t.Fatal(f)
	}
	// Simulate opening Original before the Git batch arrives.
	all := h.timelineRows
	local, err := localTimeline(a.timelineDir(name), name)
	must(t, err)
	h.timelineRows = local
	h.originalBase = nil
	h.filterTimeline()
	a.chooseHistory(1, -1, false)
	waitRevision(t, a)
	h.timelineRows = append(local, all[2:]...)
	a.linkOriginal(h)
	waitHistory(t, a)
	p := waitRevision(t, a)
	if contents(p.old.root) != "same\nold\n" || contents(p.draft.root) != "same\nnew\n" || !strings.HasPrefix(p.leftTitle, a.git.head[:7]) {
		t.Fatal(p.leftTitle)
	}
}

func TestTimelineCloseWithMenuOrWorkingPreview(t *testing.T) {
	for _, menu := range []bool{false, true} {
		a := historyApp(t, t.TempDir())
		a.h, a.w = 600, 900
		a.loadHistory("note.txt")
		waitHistory(t, a)
		click := func(b box) { a.mouse(event{kind: evDown, button: 1, clicks: 1, x: b.x + b.w/2, y: b.y + b.h/2}) }
		if menu {
			click(a.timelineFilterButton())
			if a.treeMenu == nil {
				t.Fatal("filter menu missing")
			}
		} else {
			a.revision = &revisionPreview{working: true}
		}
		click(a.timelineCloseButton())
		if a.history != nil || a.treeMenu != nil {
			t.Fatalf("Timeline still open (menu=%v)", menu)
		}
	}
}

func TestTimelineIdenticalSaves(t *testing.T) {
	root, run := gitFixture(t)
	name := "note.txt"
	base := []byte("base\n")
	must(t, os.WriteFile(filepath.Join(root, name), base, 0600))
	run("add", name)
	run("commit", "-qm", "base")
	a := historyApp(t, root)
	j := timelineWrite{dir: a.timelineDir(name), versions: 100, when: time.Now().UnixNano(), original: true, before: base}
	for _, data := range []string{"base\n", "edit\n", "edit\n", "base\n", "base\n", "\ufeffbase\n"} {
		j.after = []byte(data)
		must(t, j.store())
	}
	list, err := snapshots(j.dir)
	must(t, err)
	if len(list) != 4 {
		t.Fatal(list)
	}
	a.loadHistory(name)
	waitHistory(t, a)
	h := a.history
	if len(h.rows) != 4 || h.rows[2].file.before != list[0].path || h.rows[3].file.local {
		t.Fatal(h.rows)
	}
	h.hideGit = true
	h.filterTimeline()
	if len(h.rows) != 3 {
		t.Fatal(h.rows)
	}
}

func TestTimelineCurrentAboveEvents(t *testing.T) {
	a := historyApp(t, t.TempDir())
	const name = "note.txt"
	data := []byte(strings.Repeat("line\n", 247))
	must(t, os.WriteFile(a.absolutePath(name), data, 0600))
	now := time.Date(2026, 12, 31, 14, 0, 0, 0, time.Local)
	j := a.timelineJob(name, a.prefs)
	j.after, j.when = data, now.AddDate(0, 0, -2).UnixNano()
	must(t, j.store())
	j.event, j.when = timelineDelete, now.Add(-time.Second).UnixNano()
	must(t, j.store())
	j.event, j.eventDetail, j.when = timelineRestore, "recovery", now.UnixNano()
	must(t, j.store())
	a.loadHistory(name)
	waitHistory(t, a)
	h := a.history
	h.layoutTimeline(now)
	if len(h.rows) != 3 || !h.rows[0].file.current || h.rows[0].file.plus >= 0 || h.rows[1].subject != "Restored" || h.rows[2].subject != "Deleted" {
		t.Fatal(h.rows)
	}
	if len(h.display) != 4 || h.display[0].entry != 0 || h.display[1].heading != "Today" || h.entryRows[1] != 2 {
		t.Fatal(h.display)
	}
	prepareStatusPainter(a)
	a.list = nil
	a.drawTimelineRow(&h.rows[0], 24, 500)
	if len(a.list) != 1+len("Current") {
		t.Fatal("expected only the file icon and Current label", a.list)
	}
	if h.rows[1].file.plus != 247 || h.rows[1].file.minus != 0 || h.rows[2].file.minus != 247 || h.rows[2].file.plus != 0 {
		t.Fatal("wrong recovery counts", h.rows[1].file, h.rows[2].file)
	}
	for i, want := range map[int][2]int{1: {247, 0}, 2: {0, 247}} {
		a.chooseHistory(i, -1, false)
		p := waitRevision(t, a)
		if len(p.hunks) != 1 || p.hunks[0].added != want[0] || p.hunks[0].removed != want[1] {
			t.Fatal("incorrect event diff", i, p.hunks)
		}
	}
	a.chooseHistory(0, -1, false)
	a.typed("draft ")
	a.revisionMenu(event{}, 1)
	if a.treeMenu == nil || len(a.treeMenu.actions) != 1 || a.treeMenu.actions[0].label != "Compare with Current" {
		t.Fatal("restoring Current must not overwrite edits", a.treeMenu)
	}
	a.chooseTreeAction(0)
	if p := waitRevision(t, a); p.restore || !p.draft.dirty() {
		t.Fatal("comparison lost the draft")
	}
	h.timelineRows = append(h.timelineRows, historyCommit{file: &fileVersion{}, id: "1234567", when: now.Unix() + 1})
	h.filterTimeline()
	if !h.rows[0].file.current || h.selected != 2 || h.rows[h.selected].subject != "Restored" {
		t.Fatal("late Git rows displaced Current or lost selection", h.rows)
	}
}
