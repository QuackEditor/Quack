package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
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
		if contents(d.root) != orig || !reflect.DeepEqual(before, d.snapshot()) {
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
	if !reflect.DeepEqual(cs, unpackCursors(packCursors(cs))) {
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
	const rows = 50000
	root := t.TempDir()
	must(t, os.WriteFile(filepath.Join(root, "large.go"), []byte(strings.Repeat("x\n", rows)), 0600))
	original := tab{Name: "large.go"}
	must(t, original.load(root))
	d := original.doc
	defer d.close()
	d.set(cursor{0, d.root.len()})
	must(t, d.splitLines())
	d.typeText("!", true)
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
	if got := reopened.doc; !reflect.DeepEqual(got.carets, d.carets) || contents(got.root) != strings.Repeat("x!\n", rows) {
		t.Fatal("draft did not round-trip")
	}
}

// Includes a viewport traversal and the actual session codec. Report the
// individual stages so a fast edit cannot hide expensive draft recovery.
func BenchmarkCursorWorkflow(b *testing.B) {
	for _, n := range []int{1, 128, 129, 1000, 10000, 50000} {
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
