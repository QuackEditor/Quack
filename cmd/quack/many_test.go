package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestManyCursors(t *testing.T) {
	for _, n := range []int{1, 128, 129, 1000, 10000} {
		orig := strings.Repeat("x\r\n", n)
		d := &document{root: tiny(orig), carets: []cursor{{0, len(orig)}}}
		must(t, d.splitLines())
		if len(d.carets) != n {
			t.Fatal(n)
		}
		before := d.snapshot()
		d.typeText("!", true)
		if contents(d.root) != strings.Repeat("x!\r\n", n) {
			t.Fatal(n)
		}
		if n >= 32 && len(d.visibleCursors(0, 5)) != 1 {
			t.Fatal("culling")
		}
		d.history(false)
		restored := d.snapshot()
		if contents(d.root) != orig || restored.root != before.root ||
			!slices.Equal(restored.carets, before.carets) || !slices.Equal(restored.packed, before.packed) {
			t.Fatal("undo")
		}
		d.history(true)
		if len(d.carets) != n || d.main().Head != 4*n-2 {
			t.Fatal("redo")
		}
	}
}
func TestCursorOrderPacked(t *testing.T) {
	cs := []cursor{{12345, 0}, {0, 500}, {2, 4}, point(1)}
	if !slices.Equal(cs, unpackCursors(packCursors(cs))) {
		t.Fatal(cs)
	}
}
func TestManyReplace(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	d.root = tiny(strings.Repeat("one ", 10000))
	d.set(point(5))
	a.prompt("replace")
	a.field.set("one")
	a.replacement.set("two")
	a.find(true, true)
	if len(d.carets) != 1 || contents(d.root) != strings.Repeat("two ", 10000) {
		t.Fatal("bulk replace")
	}
	d.history(false)
	if d.main() != point(5) || contents(d.root) != strings.Repeat("one ", 10000) {
		t.Fatal("undo")
	}
}

func TestCursorSessionRecovery(t *testing.T) {
	const rows = 262144
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "large.go"), []byte(strings.Repeat("x\n", rows)), 0600))
	original := tab{Name: "large.go"}
	must(t, original.load(root))
	d := original.doc
	defer d.close()
	d.set(cursor{0, d.root.len()})
	must(t, d.splitLines())
	if len(d.carets) != rows {
		t.Fatal("incomplete split during background indexing", len(d.carets))
	}
	before := d.root
	d.typeText("!", true)
	d.history(false)
	if d.root != before || len(d.carets) != rows || d.main() != point(2*rows-1) {
		t.Fatal("bulk undo")
	}
	d.history(true)
	original.capture()
	if len(original.CursorDeltas) != 2*rows || len(original.Carets) != 1 {
		t.Fatal("expected compact cursor state")
	}
	b, err := json.Marshal(original)
	must(t, err)
	var reopened tab
	must(t, json.Unmarshal(b, &reopened))
	must(t, reopened.load(root))
	defer reopened.doc.close()
	waitForIndex(t, reopened.doc)
	if got := reopened.doc; !slices.Equal(got.carets, d.carets) || contents(got.root) != strings.Repeat("x!\n", rows) {
		t.Fatal("draft did not round-trip")
	}
}

func TestSplitLineWindows(t *testing.T) {
	// CR and LF on opposite sides of both a piece and a read window.
	tail := strings.Repeat("\n\r\n中\nx\r\n", 500) + "last"
	text := strings.Repeat("a", (128<<10)-1) + "\r" + tail
	root := tiny(text[:128<<10]).replace(128<<10, 128<<10, tail)
	a := scrollApp()
	d := a.doc()
	d.root = root
	d.set(cursor{root.len(), 0})
	must(t, d.splitLines())
	if len(d.carets) != root.lines() {
		t.Fatal("missing cursors")
	}
	for row, c := range d.carets {
		if c != point(root.end(row)) {
			t.Fatalf("row %d: %+v", row, c)
		}
	}
	ends := append([]cursor(nil), d.carets...)
	a.navigate(event{key: "End"})
	if !slices.Equal(d.carets, ends) {
		t.Fatal("End moved a split cursor")
	}
}

// Includes a viewport traversal and the actual session codec. Report the
// individual stages so a fast edit cannot hide expensive draft recovery.
func BenchmarkCursorWorkflow(b *testing.B) {
	for _, n := range []int{1, 128, 129, 1000, 10000, 50000, 65536, 262144} {
		b.Run(strconv.Itoa(n), func(b *testing.B) {
			dir := b.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "x"), []byte(strings.Repeat("x\n", n)), 0600); err != nil {
				b.Fatal(err)
			}
			var split, edit, undo, scroll, restore time.Duration
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				file := tab{Name: "x"}
				if err := file.load(dir); err != nil {
					b.Fatal(err)
				}
				d := file.doc
				d.set(cursor{0, d.root.len()})
				now := time.Now()
				if err := d.splitLines(); err != nil {
					b.Fatal(err)
				}
				split += time.Since(now)
				now = time.Now()
				d.typeText("!", true)
				edit += time.Since(now)
				now = time.Now()
				for j := 0; j < 40; j++ {
					row := min(n-1, n/2+j)
					if len(d.visibleCursors(3*row, 3*row+2)) == 0 {
						b.Fatal("viewport")
					}
				}
				scroll += time.Since(now)
				now = time.Now()
				d.history(false)
				undo += time.Since(now)
				d.history(true)
				file.capture()
				d.close()
				data, err := json.Marshal(file)
				if err != nil {
					b.Fatal(err)
				}
				now = time.Now()
				var restored tab
				if err = json.Unmarshal(data, &restored); err != nil {
					b.Fatal(err)
				}
				if err = restored.load(dir); err != nil {
					b.Fatal(err)
				}
				restore += time.Since(now)
				if len(restored.doc.carets) != n {
					b.Fatal("recovery")
				}
				restored.doc.close()
			}
			for name, value := range map[string]time.Duration{"split": split, "type": edit, "undo": undo, "viewport": scroll, "restore": restore} {
				b.ReportMetric(float64(value.Nanoseconds())/float64(b.N)/1e3, name+"-us")
			}
		})
	}
}

// The same replacements arrive either in one batch or individually in a
// deterministic permutation that jumps around the file.
func BenchmarkScatteredEdits(b *testing.B) {
	const count, stride = 200000, 128
	line := strings.Repeat("x", stride-1) + "\n"
	base := tiny(strings.Repeat(line, count))
	ops := make([]change, count)
	for i := range ops {
		at := i*stride + 5
		ops[i] = change{at, at + 1, "Y"}
	}
	for _, mode := range []string{"batch", "individual"} {
		b.Run(mode, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				root := base
				if mode == "batch" {
					root = root.replaceMany(ops)
				} else {
					for j := range ops {
						o := ops[(j*7919)%count]
						root = root.replace(o.a, o.b, o.text)
					}
				}
				if root.lines() != count+1 || root.at(5) != 'Y' || root.at(ops[count-1].a) != 'Y' {
					b.Fatal("incorrect edit")
				}
			}
		})
	}
	// Time the same edits through the document, including the page cache
	// and normal undo history. Opening and indexing are outside the timer.
	b.Run("file", func(b *testing.B) {
		b.StopTimer()
		path := filepath.Join(b.TempDir(), "large")
		if err := os.WriteFile(path, base.read(0, base.len()), 0600); err != nil {
			b.Fatal(err)
		}
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			d, err := loadDoc(path)
			if err != nil {
				b.Fatal(err)
			}
			if d.src.ready != nil {
				if err := d.installIndex(<-d.src.indexResults()); err != nil {
					b.Fatal(err)
				}
			}
			b.StartTimer()
			for j := range ops {
				d.apply([]change{ops[j*7919%count]}, false)
			}
			b.StopTimer()
			if len(d.undo) == 0 || d.root.lines() != count+1 || d.root.at(5) != 'Y' || d.root.at(ops[count-1].a) != 'Y' {
				b.Fatal("incorrect file edit")
			}
			d.close()
		}
	})
}

func TestScatteredEditSnapshots(t *testing.T) {
	const count = 4096
	var src strings.Builder
	src.WriteString("界\te\u0301\r\n")
	var ops []change
	for i := 0; i < count; i++ {
		src.WriteString(strings.Repeat("x", []int{8, 128, 513, 1000}[i%4]))
		ops = append(ops, change{src.Len(), src.Len() + 1, "Y"})
		src.WriteString("Z\r\n")
	}
	path := fixture(t, "scattered", src.String())
	want := strings.ReplaceAll(src.String(), "Z", "Y")
	d, err := loadDoc(path)
	must(t, err)
	defer d.close()
	waitForIndex(t, d)
	base := d.root
	d.apply(ops, false)
	if contents(d.root) != want || d.root.widestLine(4) != 1001 {
		t.Fatal("incorrect batch")
	}
	d.history(false)
	if d.root != base {
		t.Fatal("undo")
	}
	edit := func(j int) change { return ops[j*7919%count] }
	for j := range ops {
		d.apply([]change{edit(j)}, false)
	}
	// The existing history policy drops 200 entries each time it exceeds
	// 1500. Even the oldest retained edit must still be a separate step.
	const retained = count - 13*200
	if len(d.undo) != retained || len(d.redo) != 0 {
		t.Fatalf("history after individual edits: %d undo, %d redo", len(d.undo), len(d.redo))
	}
	final := d.root
	for j := count - 1; j >= count-retained; j-- {
		d.history(false)
		if d.root.at(edit(j).a) != 'Z' || d.main() != point(edit(j-1).b) {
			t.Fatalf("undo edit %d", j)
		}
	}
	for j := count - retained; j < count; j++ {
		d.history(true)
		if d.root.at(edit(j).a) != 'Y' || d.main() != point(edit(j).b) {
			t.Fatalf("redo edit %d", j)
		}
	}
	if d.root != final {
		t.Fatal("redo lost final revision")
	}
	for i, o := range ops {
		if d.root.end(i+1) != o.b || d.root.prefix(o.a) != base.prefix(o.a) {
			t.Fatalf("incorrect line or prefix counts at edit %d", i)
		}
	}
	checkScatteredDraft(t, d, src.String(), want, count)
	var walk func(*tree)
	walk = func(node *tree) {
		if node == nil {
			return
		}
		for _, sub := range []*tree{node.left, node.right} {
			if sub != nil && sub.priority > node.priority {
				t.Fatal("broken treap priority")
			}
			walk(sub)
		}
	}
	walk(d.root)
	must(t, d.save())
	b, err := os.ReadFile(path)
	must(t, err)
	if string(b) != want || contents(base) != src.String() || d.root.widestLine(4) != 1001 {
		t.Fatal("incorrect individual edits or saved bytes")
	}
}

func checkScatteredDraft(t *testing.T, d *document, original, want string, count int) {
	t.Helper()
	file := tab{Name: filepath.Base(d.path), doc: d}
	file.capture()
	if len(file.Edits) != count {
		t.Fatalf("draft has %d deltas, want %d", len(file.Edits), count)
	}
	data, err := json.Marshal(file)
	must(t, err)
	var reopened tab
	must(t, json.Unmarshal(data, &reopened))
	must(t, reopened.load(filepath.Dir(d.path)))
	restored := reopened.doc
	defer restored.close()
	waitForIndex(t, restored)
	if !restored.dirty() || len(restored.conflict) != 0 || contents(restored.root) != want || restored.main() != d.main() {
		t.Fatal("incomplete draft recovery")
	}
	restored.history(false)
	if restored.dirty() || contents(restored.root) != original {
		t.Fatal("undo recovered draft")
	}
	restored.history(true)
	if contents(restored.root) != want {
		t.Fatal("redo recovered draft")
	}
}
