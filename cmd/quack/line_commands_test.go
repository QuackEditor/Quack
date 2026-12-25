package main

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLineCommands(t *testing.T) {
	for _, tc := range []struct {
		name   string
		id     commandID
		before string
		carets []cursor
		after  string
		want   []cursor
	}{
		{"select reversed", selectLines, "a\r\nbb\r\nc", []cursor{{7, 4}}, "a\r\nbb\r\nc", []cursor{{7, 3}}},
		{"exclude next", selectLines, "abc\ndef", []cursor{{1, 4}, point(0)}, "abc\ndef", []cursor{{0, 4}}},
		{"duplicate block", duplicateDown, "a\nb\nc", []cursor{{0, 4}, point(3)}, "a\nb\na\nb\nc", []cursor{{4, 8}, point(7)}},
		{"duplicate above", duplicateUp, "a\r\nbb", []cursor{point(4)}, "a\r\nbb\r\nbb", []cursor{point(4)}},
		{"duplicate last", duplicateDown, "a\r\nbb", []cursor{point(4)}, "a\r\nbb\r\nbb", []cursor{point(8)}},
		{"move adjacent", moveDown, "a\nb\nc", []cursor{point(2), point(0)}, "c\na\nb", []cursor{point(4), point(2)}},
		{"move up", moveUp, "a\r\nb\r\ncc", []cursor{{8, 3}}, "b\r\ncc\r\na", []cursor{{5, 0}}},
		{"move down to EOF", moveDown, "a\r\nb\r\ncc", []cursor{{3, 6}}, "a\r\ncc\r\nb", []cursor{{7, 8}}},
		{"mixed separators", moveDown, "a\nbb\r\nc", []cursor{{0, 2}}, "bb\na\r\nc", []cursor{{3, 6}}},
		{"separate moves", moveUp, "a\nb\nc\nd\n", []cursor{point(2), point(6)}, "b\na\nd\nc\n", []cursor{point(0), point(4)}},
		{"no move", moveDown, "a\nb\n", []cursor{point(2)}, "a\nb\n", []cursor{point(2)}},
		{"delete merged", deleteLines, "a\nb\nc\nd", []cursor{point(0), {0, 4}, point(6)}, "c", []cursor{point(0), point(1)}},
		{"delete last", deleteLines, "a\r\nb\r\n", []cursor{point(4)}, "a\r\n", []cursor{point(3)}},
		{"join overlapping", joinLines, "a \r\n b\r\n\tc\r\n", []cursor{point(1), point(5)}, "a b c\r\n", []cursor{point(1)}},
		{"join excludes next", joinLines, "a\nb\nc", []cursor{{0, 4}}, "a b\nc", []cursor{point(1)}},
		{"sort", sortAscending, "z\r\na\nc", []cursor{{0, 5}}, "a\r\nz\nc", []cursor{{0, 5}}},
		{"sort descending", sortDescending, "a\nc\r\nb", []cursor{{6, 0}}, "c\nb\r\na", []cursor{{6, 0}}},
		{"unicode byte change", uppercase, "ıabc", []cursor{{0, 2}, {4, 3}, point(5)}, "IaBc", []cursor{{0, 1}, {3, 2}, point(4)}},
		{"overlap", lowercase, "ABCDE", []cursor{{1, 3}, {2, 4}}, "AbcdE", []cursor{{1, 4}}},
		{"uppercase invalid byte", uppercase, "caf\xe9 x", []cursor{{0, 6}, point(5)}, "CAF\xe9 X", []cursor{{0, 6}, point(5)}},
		{"lowercase invalid byte", lowercase, "CAF\xc9 X", []cursor{{6, 0}}, "caf\xc9 x", []cursor{{6, 0}}},
		{"cut off character", uppercase, "a\xe2\x82", []cursor{{0, 3}}, "A\xe2\x82", []cursor{{0, 3}}},
		{"only invalid bytes", uppercase, "\xe9\xff", []cursor{{0, 2}}, "\xe9\xff", []cursor{{0, 2}}},
		{"replacement character", uppercase, "é\ufffdx", []cursor{{0, 6}}, "É\ufffdX", []cursor{{0, 6}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := tiny(tc.before)
			d := &document{root: root, saved: root, carets: tc.carets}
			if strings.Contains(tc.before, "\r\n") {
				d.eol = "\r\n"
			}
			must(t, d.lineCommand(tc.id))
			if contents(d.root) != tc.after || !reflect.DeepEqual(d.carets, tc.want) {
				t.Fatalf("got %q %v, want %q %v", contents(d.root), d.carets, tc.after, tc.want)
			}
			if tc.before == tc.after {
				if d.dirty() || len(d.undo) != 0 {
					t.Fatal("no-op edit")
				}
				return
			}
			d.history(false)
			if d.dirty() || !reflect.DeepEqual(d.carets, tc.carets) || len(d.undo) != 0 {
				t.Fatal("undo", d.carets)
			}
			d.history(true)
			if contents(d.root) != tc.after || !reflect.DeepEqual(d.carets, tc.want) {
				t.Fatal("redo", d.carets)
			}
		})
	}
}

func TestLineCommandDraft(t *testing.T) {
	for _, cmd := range []commandID{duplicateDown, moveUp} {
		a := previewApp(t)
		const old = "one\r\ntwo\r\nthree\r\nfour"
		must(t, os.WriteFile(filepath.Join(a.root, "a.go"), []byte(old), 0600))
		a.open("a.go")
		d := a.doc()
		d.carets = []cursor{point(6), point(18)}
		a.runCommand(command{id: cmd})
		want := contents(d.root)
		if want == old || a.current().Preview || !a.store() {
			t.Fatal("draft not stored")
		}
		// A failed checkpoint must leave the last successful draft usable.
		saved := a.state
		a.state = filepath.Join(saved, "missing", "state")
		d.typeText("oops", false)
		if a.store() {
			t.Fatal("unexpected checkpoint success")
		}
		a.state = saved
		restart := func() {
			base := a.root
			a.session.close()
			s, e := openSession(base)
			must(t, e)
			a.session = s
			must(t, s.loadTab(s.current()))
		}
		restart()
		if got := contents(a.doc().root); got != want || len(a.doc().carets) != 2 {
			t.Fatalf("reopened %q want %q", got, want)
		}
		a.doc().set(point(0))
		a.runCommand(command{id: duplicateUp})
		if !a.saveFiles(false) || !a.finishSave(true) {
			t.Fatal(a.notice)
		}
		a.key(event{ctrl: true, key: "Z"})
		if contents(a.doc().root) != want || !a.store() {
			t.Fatal("undo after save")
		}
		restart()
		if contents(a.doc().root) != want || !a.doc().dirty() {
			t.Fatal("undo draft did not survive reopen")
		}
	}
}

func TestLineCommandExternalRecovery(t *testing.T) {
	for _, cmd := range []commandID{moveDown, duplicateUp} {
		old := strings.Repeat("header", 15) + "\nfirst\nsecond\n" + strings.Repeat("suffix", 15)
		root := tiny(old)
		d := &document{root: root, saved: root, carets: []cursor{point(root.start(1))}}
		must(t, d.lineCommand(cmd))
		log := diff(root, d.root)
		changed := document{root: tiny("new header\n" + old)}
		changed.recover(log, false)
		if got := contents(changed.root); got != "new header\n"+contents(d.root) || len(changed.conflict) > 0 {
			t.Fatalf("recovery %q", got)
		}
		other := document{root: tiny("unrelated")}
		other.recover(log, false)
		if contents(other.root) != "unrelated" || len(other.conflict) == 0 {
			t.Fatal("conflict lost")
		}
	}
}

func TestCommandDuringIndex(t *testing.T) {
	text := strings.Repeat("rows\n", initialPages*pageSize/5+1024) + "last\nend"
	d, err := loadDoc(fixture(t, "large.txt", text))
	must(t, err)
	defer d.close()
	d.set(point(len(text) - 1))
	must(t, d.lineCommand(moveUp))
	if got := string(d.root.read(len(text)-8, len(text))); got != "end\nlast" {
		t.Fatalf("unindexed move %q", got)
	}
	d.history(false)
	if contents(d.root) != text {
		t.Fatal("unindexed undo")
	}
}

func TestRemoveLatestAfterTyping(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.doc().carets = []cursor{point(8), point(1)}
	a.typed("X")
	press(a, "U", ctrl)
	if a.doc().main() != point(10) {
		t.Fatal(a.doc().carets)
	}
}

func TestIndentDuringIndex(t *testing.T) {
	text := strings.Repeat("rows\n", initialPages*pageSize/5+1024) + "last"
	d, err := loadDoc(fixture(t, "large.go", text))
	must(t, err)
	defer d.close()
	rows := strings.Count(text, "\n") + 1
	for _, comment := range []bool{false, true} {
		prefix := d.indent.unit()
		if comment {
			prefix, _ = d.commentMarkers()
		}
		d.set(cursor{0, d.root.len()})
		must(t, d.lineEdit(false, comment))
		if got := strings.Count("\n"+contents(d.root), "\n"+prefix); got != rows {
			t.Fatalf("%q on %d of %d lines", prefix, got, rows)
		}
		d.history(false)
	}
}

func TestShiftDeleteLine(t *testing.T) {
	a := keyApp(t, regularMode, "one\ntwo\nthree")
	a.doc().set(point(5))
	press(a, "Delete", shift)
	checkText(t, a, "one\nthree")
	press(a, "Z", ctrl)
	checkText(t, a, "one\ntwo\nthree")

	// Text fields keep their own Delete behavior.
	press(a, "F", ctrl)
	press(a, "Delete", shift)
	checkText(t, a, "one\ntwo\nthree")

	a = keyApp(t, regularMode, "one\ntwo")
	a.doc().readOnly = true
	press(a, "Delete", shift)
	checkText(t, a, "one\ntwo")
}
