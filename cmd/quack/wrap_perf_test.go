package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func BenchmarkWrapSidebarResize(b *testing.B) {
	for _, tc := range []struct {
		name  string
		words int
	}{
		{"short", 8}, {"paragraph", 130}, {"long", 1080},
	} {
		b.Run(tc.name, func(b *testing.B) {
			line := strings.Repeat("word ", tc.words) + "\n"
			a := wrappedMapApp("notes.md", strings.Repeat(line, 500))
			a.w, a.h, a.doc().row = 1580, 1000, 220
			a.editorList()
			b.ReportAllocs()
			for i := 0; b.Loop(); i++ {
				a.resizeSidebar(200 + abs(24-i%48)*a.cw)
				a.editorList()
			}
		})
	}
}

// Run against the same disposable project as TestGPU. Its horizontal
// scrolling assertion deliberately stays in the unwrapped test.
func TestWrapPerformance(t *testing.T) {
	root := os.Getenv("QUACK_BENCH")
	if root == "" || os.Getenv("QUACK_WRAP_BENCH") == "" {
		t.Skip("set QUACK_BENCH and QUACK_WRAP_BENCH")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := openSession(root)
	must(t, err)
	defer s.close()
	a, err := newApp(s, "src/00000.ts", false, true)
	must(t, err)
	defer a.win.close()
	defer a.textRuns.close()
	defer a.minimap.stop()
	defer a.changes.stop()
	defer a.git.stop()
	a.render()
	a.prefs.WordWrap = wrapOn
	a.resizeSidebar(a.w - 520)
	a.bindEditor()
	pump := func() {
		for {
			if _, ok := a.win.next(0); !ok {
				break
			}
		}
	}
	for _, name := range []string{"normal.ts", "huge.ts", "one-line.js", "large.bin"} {
		pump()
		start := time.Now()
		a.openMode(name, false)
		// Measure the first layout even if the minimap is still pending.
		// Replaying the previous tab would skip drawing this document.
		a.hold.end = 0
		a.render()
		first := time.Since(start)
		d := a.doc()
		if d == nil || a.activeName() != name {
			t.Fatal(name)
		}
		if d.binary() {
			if a.handlers != nil || d.wrap != nil || a.wrapWork != nil {
				t.Fatal("binary allocated a wrapped layout")
			}
			t.Logf("wrap=%s first_ms=%.3f", name, ms(first))
			continue
		}
		if d.wrap == nil {
			t.Fatal("missing layout")
		}
		var overlap timings
		for i := 0; d.src.ready != nil; i++ {
			pump()
			before := time.Now()
			a.tick()
			if i%2 == 0 {
				a.typed("x")
			} else {
				press(a, "Z", ctrl)
			}
			a.render()
			overlap = append(overlap, time.Since(before))
		}
		if d.dirty() {
			press(a, "Z", ctrl)
		}
		a.render()
		if d.dirty() || d.wrap == nil {
			t.Fatal("index handoff", name)
		}
		a.search.set("no_such_symbol")
		a.runSearch()
		var frames timings
		for i := 0; i < 90; i++ {
			pump()
			before := time.Now()
			if a.output == nil {
				a.runSearch()
			}
			a.tick()
			e := event{x: a.Width + 100, y: a.h / 2, dy: -1}
			if i >= 45 {
				e.dy = 1
			}
			a.scroll(e)
			a.render()
			frames = append(frames, time.Since(before))
			if i == 44 && d.wrap.pos <= 0 {
				t.Fatal("no vertical scroll", name)
			}
		}
		a.clearSearch()
		a.stopScroll()
		t.Logf("wrap=%s first_ms=%.3f overlap=%d overlap_p95=%.3f vertical_ms=%.3f p95=%.3f max=%.3f slow=%d fps=%.2f", name, ms(first), len(overlap), overlap.percentile(95), frames.percentile(50), frames.percentile(95), frames.percentile(100), frames.slow(), frames.fps())
		if name == "one-line.js" {
			for i, at := range []int{d.root.len() / 2, d.root.len(), d.root.len() / 2, d.root.len()} {
				start := time.Now()
				a.goTo(jumpTarget{at: at}, a.location())
				var steps timings
				for a.wrapWork != nil {
					pump()
					before := time.Now()
					a.advanceWrap()
					steps = append(steps, time.Since(before))
					if time.Since(start) > time.Minute {
						t.Fatal("wrap did not finish")
					}
				}
				a.render()
				elapsed := time.Since(start)
				if d.main().Head != at {
					t.Fatal("jump", at, d.main())
				}
				row, ready := a.wrapPosition(d.wrap, at)
				hit := d.wrap.segment(row, 0)
				if !ready || !hit.contains(at, false) {
					t.Fatal("incorrect row", row, hit)
				}
				l := d.wrap.breaks(0, 0)
				t.Logf("jump=%d elapsed_ms=%.3f slices=%d slice_p95=%.3f slice_max=%.3f checkpoints=%d rows=%d rss_kib=%d", i, ms(elapsed), len(steps), steps.percentile(95), steps.percentile(100), len(l.marks), l.rows, residentKiB())
			}
		}
	}
	// Check the actual merge view, wide characters, toggle and recovery.
	text := strings.Repeat("one two three Καλημέρα 🌍 ", 28) + "\nend"
	c := &mergeEditor{record: &syncRecord{Root: t.TempDir(), Conflict: &conflictDraft{Name: "notes.md", Stage: "merge", Left: syncFile{Data: []byte(text)}, Right: syncFile{Data: []byte("short\nend")}}}}
	c.field.set(text)
	c.field.at, c.field.anchor = 0, 0
	a.syncUI.editor, a.focus = c, "code"
	a.render()
	if v := c.view; v == nil || !v.key.wrap || v.lineRows(0, 0) <= v.lineRows(resultPane, 0) {
		t.Fatal("merge widths")
	}
	a.mergeEvent(event{kind: evKey, key: "Down"})
	if c.field.at == 0 || c.field.at > len(text)-4 || c.problem != "" {
		t.Fatal("merge movement", c.field.at, c.problem)
	}
	// Moving the caret alone doesn't schedule a draft write.
	if !c.save() {
		t.Fatal(c.problem)
	}
	saved, err := loadSyncRecord(c.record.Root)
	must(t, err)
	if saved == nil || saved.Conflict == nil || saved.Conflict.Cursor != c.field.at || string(saved.Conflict.Result.Data) != text {
		t.Fatal("merge recovery")
	}
	a.mergeEvent(event{kind: evKey, key: "Z", alt: true})
	a.mergeEvent(event{kind: evText, key: "z"})
	if v, _ := a.mergeView(c); v.key.wrap || c.field.text != text || a.session.doc().wrap != nil {
		t.Fatal("merge toggle changed text")
	}
}
