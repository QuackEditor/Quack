package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// Run against either build. Set QUACK_EDITOR_BENCH to plain, wrapped,
// toggled, folding, scopes, timeline or timeline-large. Avoid the user's clipboard, preferences, sessions and repositories.
func TestEditorPerformance(t *testing.T) {
	mode := os.Getenv("QUACK_EDITOR_BENCH")
	if mode == "" {
		t.Skip("set QUACK_EDITOR_BENCH")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	root := t.TempDir()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	line := "\treturn renderDocument(source, options, selection, " + strings.Repeat("parameter, ", 9) + "last) // Καλημέρα 🌍 שלום\n"
	if mode == "folding" {
		line = "func example() {\n" + line + "}\n"
	}
	name := func(i int) string { return fmt.Sprintf("sample%02d.ts", i) }
	lines := 240
	if mode == "scopes" {
		line = "export class Painter {\n  render() {\n    if (ready) {\n" + strings.Repeat("      paint(canvas, frame)\n", 80) + "    }\n  }\n}\n"
		lines = 120
	}
	if mode == "timeline-large" {
		lines = ((1 << 20) - 256) / len(line)
	}
	for i := 0; i < 50; i++ {
		must(t, os.WriteFile(filepath.Join(root, name(i)), []byte(strings.Repeat(line, lines)), 0600))
	}
	startApp := time.Now()
	s, err := openSession(root)
	must(t, err)
	defer s.close()
	a, err := newApp(s, name(0), false, true)
	must(t, err)
	defer a.win.close()
	defer a.textRuns.close()
	defer a.minimap.stop()
	defer a.changes.stop()
	defer a.git.stop()
	a.render()
	if mode == "scopes" || mode == "timeline" || mode == "timeline-large" {
		t.Logf("startup %v", time.Since(startApp))
	}
	a.keepPreview()
	pump := func() {
		for {
			if _, ok := a.win.next(0); !ok {
				break
			}
		}
	}
	measure := func(label string, n int, act func(int)) {
		var v timings
		for i := 0; i < n; i++ {
			pump()
			start := time.Now()
			act(i)
			a.render()
			v = append(v, time.Since(start))
		}
		t.Logf("case=%s n=%d median=%.3f p95=%.3f max=%.3f slow=%d fps=%.2f", label, n, v.percentile(50), v.percentile(95), v.percentile(100), v.slow(), v.fps())
	}
	if mode == "scopes" {
		measure("open", 32, func(i int) { a.openMode(name(i+1), false) })
		a.switchTab(0)
		a.focus = "code"
		a.doc().set(point(a.doc().root.start(8600+55) + 8))
		a.editorList().moveTo(8620 * a.lh)
		measure("typing", 80, func(i int) { a.typed("x"); a.tick() })
		measure("scroll", 120, func(i int) { a.editorList().moveTo((8600 + i) * a.lh) })
		measure("jump", 40, func(i int) { a.editorList().moveTo((i * 237) * a.lh) })
		// Isolate CPU work from the graphics driver. Alternate which
		// configuration sees each position first.
		var frames [2]timings
		for i := range 400 {
			for j := range 2 {
				k := (i + j) % 2
				a.prefs.StickyScroll, a.prefs.Breadcrumbs = k == 1, k == 1
				start := time.Now()
				a.editorList().moveTo((8000 + i) * a.lh)
				a.drawScene()
				a.list = a.list[:0]
				frames[k] = append(frames[k], time.Since(start))
			}
		}
		for i, v := range frames {
			t.Logf("case=draw scopes=%t median=%.3f p95=%.3f", i == 1, v.percentile(50), v.percentile(95))
		}
		return
	}
	if mode == "timeline" || mode == "timeline-large" {
		measure("open", 48, func(i int) { a.openMode(name(i+1), false) })
		a.switchTab(0)
		a.focus = "code"
		a.doc().set(point(52))
		for _, prefix := range []string{"", "sidebar-"} {
			if prefix != "" {
				if os.Getenv("QUACK_BENCH_SIDEBAR") == "" {
					break
				}
				a.loadHistory(name(0))
				waitHistory(t, a)
				a.focus = "code"
				a.editorList().moveTo(0)
			}
			measure(prefix+"typing", 100, func(i int) { a.typed("x"); a.tick() })
			measure(prefix+"scroll", 120, func(i int) { a.editorList().moveTo(i * a.lh) })
			measure(prefix+"save", 30, func(i int) {
				a.typed("x")
				a.saveFiles(false)
				a.finishSave(true)
				if prefix != "" {
					a.pollHistory()
				}
			})
		}
		return
	}
	if mode == "folding" {
		measure("open", 48, func(i int) { a.openMode(name(i+1), false) })
		a.switchTab(0)
		a.focus = "code"
		for _, phase := range []string{"plain", "collapsed"} {
			a.stopScroll()
			a.editorList().moveTo(0)
			a.doc().set(point(4))
			a.reveal()
			if phase == "collapsed" {
				a.foldCommand(foldAll, 0)
				if a.doc().folds == nil {
					t.Fatal("no folds")
				}
			}
			measure(phase+"-typing", 120, func(i int) { a.typed("x"); a.tick() })
			measure(phase+"-scroll", 160, func(i int) { a.editorList().moveTo(i * a.lh) })
		}
		return
	}
	mem := func(n int) {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		var pss, private int
		data, _ := os.ReadFile("/proc/self/smaps_rollup")
		for _, s := range strings.Split(string(data), "\n") {
			if strings.HasPrefix(s, "Pss:") {
				fmt.Sscanf(s, "Pss: %d", &pss)
			}
			if strings.HasPrefix(s, "Private_") {
				var key string
				var v int
				fmt.Sscanf(s, "%s %d", &key, &v)
				private += v
			}
		}
		t.Logf("tabs=%d heap_kib=%d rss_kib=%d pss_kib=%d private_kib=%d", n, m.HeapAlloc/1024, residentKiB(), pss, private)
	}
	toggle := func() { a.key(event{key: "Z", alt: true}) }
	if mode != "plain" {
		measure("enable", 1, func(int) { toggle() })
		if mode == "toggled" {
			measure("disable", 1, func(int) { toggle() })
		}
	}
	a.doc().set(point(52))
	a.reveal()
	measure("typing", 100, func(i int) { a.typed(string("editing words at a boundary "[i%28])); a.tick() })
	measure("navigation", 60, func(i int) {
		k := "Down"
		if i >= 30 {
			k = "Up"
		}
		a.key(event{key: k})
	})
	measure("select", 40, func(i int) {
		e := event{kind: evDown, button: 1, clicks: 1, x: a.codeX() + 2*a.cw, y: a.editorList().top() + codePad + a.lh*(i%6)}
		a.mouse(e)
		e.x += 12 * a.cw
		e.y += a.lh * 3
		e.kind = evMouse
		a.mouse(e)
		e.kind = evUp
		a.mouse(e)
	})
	measure("pasteUndo", 24, func(i int) {
		if i%2 == 0 {
			must(t, a.doc().paste(line, true))
			a.editDone()
		} else {
			a.key(event{ctrl: true, key: "Z"})
		}
	})
	w := a.Width
	measure("resize", 22, func(i int) { a.Width = w + (i%11)*10 })
	a.Width = w
	measure("zoom", 4, func(i int) {
		key := "="
		if i%2 != 0 {
			key = "-"
		}
		a.key(event{key: key, ctrl: true})
	})
	mem(1)
	for i := 1; i < 50; i++ {
		a.openMode(name(i), false)
		if mode == "wrapped" {
			toggle()
		}
		a.render()
		pump()
		if i == 9 || i == 49 {
			mem(i + 1)
		}
	}
	measure("tabs", 40, func(i int) { a.switchTab(i % 10) })
	for len(a.Tabs) > 1 {
		a.removeTab(len(a.Tabs)-1, true)
	}
	a.switchTab(0)
	a.render()
	mem(-1)
	g := gitDelta{hunks: []gitHunk{{removed: 60, added: 60}}}
	for i := 0; i < 60; i++ {
		g.before = append(g.before, line)
		g.after = append(g.after, "return a\n")
	}
	a.changes.gitDiff = gitDiff{hunks: g.hunks, before: tiny(strings.Join(g.before, ""))}
	a.changes.name = a.activeName()
	// Include first presentation and pointer selection as separate
	// measurements. Use the same prepared Git data in both builds.
	measure("inlineOpen", 1, func(int) { a.toggleHunk(&g.hunks[0]) })
	a.stopScroll()
	a.editorList().moveTo(0)
	measure("inlinePick", 4, func(i int) {
		a.gitView = &gitView{}
		a.git.branch = "main"
		a.changes.diffKey = a.diffKey()
		list := a.editorList()
		e := event{kind: evDown, button: 1, ctrl: true, x: a.codeX() + a.cw, y: list.origin() + a.lh + 1}
		if !a.diffMouse(e) || a.changes.pick.selected(1) != (i%2 == 0) {
			t.Fatal("inline selection", i, a.changes.pick)
		}
		a.gitView = nil
		a.git.branch = ""
	})
	measure("inline", 20, func(i int) { a.changes.row = position(i) })
	a.closeHunk()
	p, err := snapshotComparison(stagedFile{}, g, name(0), "Before", "After")
	must(t, err)
	measure("splitOpen", 1, func(int) { a.revision = p })
	measure("splitPick", 4, func(i int) {
		e := event{kind: evDown, button: 1, clicks: 1, x: a.Width + a.documentGutter(p.old) + a.cw, y: a.editorList().origin() + 1}
		a.mouse(e)
		e.kind = evMouse
		e.x += 5 * a.cw
		e.y += a.lh
		a.mouse(e)
		e.kind = evUp
		a.mouse(e)
		if p.old.main().empty() {
			t.Fatal("split selection", i)
		}
	})
	measure("split", 20, func(i int) { p.row = position(i) })
	a.revision = nil
	measure("compactOpen", 1, func(int) {
		a.review = &gitReview{item: entry{name: name(0)}, reviewData: makeReview(g), cancel: func() {}}
	})
	measure("compactPick", 4, func(i int) {
		e := event{kind: evDown, x: a.Width + 114, y: a.reviewList().origin() + a.lh + 1, button: 1}
		a.reviewMouse(e)
		e.kind = evUp
		a.reviewMouse(e)
		if sel := a.review.selection(); sel == nil || len(sel.removed) != 1 {
			t.Fatal("compact selection", i)
		}
	})
	measure("compact", 20, func(i int) { a.review.row = position(i); a.review.head = i })
	a.review = nil
	c := &mergeEditor{record: &syncRecord{Conflict: &conflictDraft{Name: name(0), Stage: "merge", Left: syncFile{Data: []byte(strings.Join(g.before, ""))}, Right: syncFile{Data: []byte(strings.Join(g.after, ""))}}}}
	c.field.text = strings.Join(g.before, "")
	c.record.Root = root
	measure("mergeOpen", 1, func(int) { a.syncUI.editor = c })
	measure("mergePick", 4, func(i int) {
		_, f := a.mergeView(c)
		pane := f.panes[resultPane]
		e := event{kind: evDown, button: 1, x: pane.x + f.gutter[resultPane] + 4, y: pane.y + 2}
		a.mergeEvent(e)
		e.kind = evMouse
		e.x += 100
		e.y += a.lh
		a.mergeEvent(e)
		e.kind = evUp
		a.mergeEvent(e)
		if c.field.anchor == c.field.at || c.problem != "" {
			t.Fatal("result selection", i, c.problem)
		}
	})
	measure("merge", 20, func(i int) { c.at = position(i) })
	a.syncUI.editor = nil
}

// Include the editor handlers which the document-only benchmarks bypass.
func BenchmarkEditorHandlers(b *testing.B) {
	a := scrollApp()
	a.prefs.Minimap = false
	a.prefs.EnableLSP = false
	d := a.doc()
	d.root = tiny(strings.Repeat("plain line of code\n", 1000))
	d.saved = d.root
	d.set(point(5))
	a.focus = "code"
	b.Run("typeUndo", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			a.typed("x")
			a.key(event{ctrl: true, key: "Z"})
		}
	})
	b.Run("move", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			a.navigate(event{key: "Down"})
			a.navigate(event{key: "Up"})
		}
	})
	b.Run("hit", func(b *testing.B) {
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			a.at(a.codeX()+a.cw*(i%15), a.barHeight()+10+a.lh*(i%10))
		}
	})
}
