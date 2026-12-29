package main

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func waitWordHint(t *testing.T, a *app, want string) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		a.pollWordHint()
		if a.wordLookup == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("word lookup timed out")
		}
		time.Sleep(time.Millisecond)
	}
	if got, _ := a.inlineHint(a.doc()); got != want {
		t.Fatalf("inline hint %q, want %q", got, want)
	}
}

func TestTabCompletionCycle(t *testing.T) {
	const rest = "()\ntabRow tabs tabStats tabStrip tabArea tabRow xtab tab"
	a := keyApp(t, regularMode, rest)
	typeKeys(a, "a.tab")
	d := a.doc()
	root, version := d.root, d.version
	waitWordHint(t, a, "Row")
	if d.root != root || d.version != version || d.main() != point(5) {
		t.Fatal("hint edited the document")
	}
	press(a, "Space", ctrl)
	var names []string
	for _, c := range a.picker.matches {
		names = append(names, c.name)
	}
	if !slices.Equal(names, []string{"tabRow", "tabs", "tabStats", "tabStrip", "tabArea"}) {
		t.Fatal(names)
	}
	press(a, "Escape", 0)
	for i, name := range append(names, names[0]) {
		press(a, "Tab", 0)
		checkText(t, a, "a."+name+rest)
		hint, count := a.inlineHint(d)
		if d.main() != point(2+len(name)) || hint != "" || count != completionCounter(i%len(names), len(names)) {
			t.Fatal("caret or hint after Tab", d.main(), hint, count)
		}
	}
	press(a, "Left Shift", shift)
	press(a, "Tab", shift)
	checkText(t, a, "a.tabArea"+rest)
	press(a, "Tab", shift)
	checkText(t, a, "a.tabStrip"+rest)
	press(a, "Tab", 0)
	checkText(t, a, "a.tabArea"+rest)
	press(a, "Z", ctrl)
	if d.root != root || d.main() != point(5) {
		t.Fatal("one undo should restore the original prefix")
	}
	press(a, "Tab", shift)
	checkText(t, a, "a.tabArea"+rest)
	press(a, "Tab", 0)
	checkText(t, a, "a.tabRow"+rest)
	typeKeys(a, ".tabS")
	waitWordHint(t, a, "tats")
	press(a, "Tab", 0)
	checkText(t, a, "a.tabRow.tabStats"+rest)
}

func TestTabCompletionWhileTyping(t *testing.T) {
	const rest = "\ntabRow tabs tabStats tabStrip tabArea"
	a := keyApp(t, regularMode, rest)
	typeKeys(a, "a.ta")
	a.pollWordHint()
	typeKeys(a, "b")
	waitWordHint(t, a, "Row")
	press(a, "Escape", 0)
	waitWordHint(t, a, "")
	checkText(t, a, "a.tab"+rest)
	typeKeys(a, "S")
	waitWordHint(t, a, "tats")
	press(a, "Backspace", 0)
	a.pollWordHint()
	press(a, "Escape", 0)
	waitWordHint(t, a, "")
	press(a, "Backspace", 0)
	waitWordHint(t, a, "bRow")
	press(a, "Left", 0)
	waitWordHint(t, a, "")
	press(a, "Right", 0)
	waitWordHint(t, a, "")
	a.prefs.InlineHints = false
	typeKeys(a, "b")
	waitWordHint(t, a, "")
	press(a, "Tab", 0)
	checkText(t, a, "a.tabRow"+rest)
	press(a, "Tab", 0)
	checkText(t, a, "a.tabs"+rest)
}

func TestTabCompletionFastKeys(t *testing.T) {
	const rest = "\nübernehmen überholen"
	a := keyApp(t, regularMode, rest)
	typeKeys(a, "übe")
	a.pollWordHint()
	press(a, "Tab", 0)
	waitWordHint(t, a, "")
	checkText(t, a, "übernehmen"+rest)
	press(a, "Tab", shift)
	checkText(t, a, "überholen"+rest)
	press(a, "Z", ctrl)
	press(a, "Space", ctrl)
	press(a, "Down", 0)
	press(a, "Return", 0)
	checkText(t, a, "überholen"+rest)
	press(a, "Tab", 0)
	checkText(t, a, "übernehmen"+rest)
	press(a, "Z", ctrl)
	press(a, "Space", ctrl)
	press(a, "Tab", shift)
	checkText(t, a, "überholen"+rest)
	press(a, "Tab", 0)
	checkText(t, a, "übernehmen"+rest)
}

func TestTabCompletionFallback(t *testing.T) {
	a := keyApp(t, regularMode, "tabRow\ntab\ntab")
	d := a.doc()
	d.indent = indentation{Size: 2}
	d.set(point(3))
	press(a, "Tab", 0)
	checkText(t, a, "tab  Row\ntab\ntab")
	press(a, "Z", ctrl)
	d.carets = []cursor{point(10), point(14)}
	press(a, "Tab", 0)
	checkText(t, a, "tabRow\ntab  \ntab  ")
	press(a, "Z", ctrl)
	d.set(cursor{7, 10})
	press(a, "Tab", 0)
	checkText(t, a, "tabRow\n  tab\ntab")
	press(a, "Tab", shift)
	checkText(t, a, "tabRow\ntab\ntab")
	d.set(point(0))
	a.expandSnippet("${1:x} $0")
	typeKeys(a, "tab")
	waitWordHint(t, a, "")
	press(a, "Tab", 0)
	if d.main() != point(4) || d.snippet != nil {
		t.Fatal("Tab did not advance to the last snippet stop")
	}
	checkText(t, a, "tab tabRow\ntab\ntab")
}

func TestTabCompletionBoundaries(t *testing.T) {
	// The first byte of a 256-byte window lands inside the é.
	long := "é" + strings.Repeat("x", 255)
	a := keyApp(t, regularMode, long+" "+long[2:]+"y")
	d := a.doc()
	d.indent = indentation{Size: 2}
	d.set(point(len(long)))
	press(a, "Tab", 0)
	checkText(t, a, long+"   "+long[2:]+"y")

	// Scan unsaved changes and discard a pending result on tab switch.
	d.set(cursor{0, d.root.len()})
	a.typed("tabRow tabs\n")
	typeKeys(a, "tab")
	a.pollWordHint()
	a.open("b.go")
	waitWordHint(t, a, "")
	a.switchTab(0)
	waitWordHint(t, a, "")
	press(a, "Tab", 0)
	checkText(t, a, "tabRow tabs\ntabs")
}

func TestTabCompletionProfiles(t *testing.T) {
	for _, mode := range keyboardModes {
		a := keyApp(t, mode, "\ntabRow tabs")
		if mode == vimMode {
			typeKeys(a, "i")
		}
		typeKeys(a, "tab")
		waitWordHint(t, a, "Row")
		press(a, "Tab", 0)
		press(a, "Tab", shift)
		checkText(t, a, "tabs\ntabRow tabs")
		if mode == vimMode {
			press(a, "Escape", 0)
			typeKeys(a, "u")
			checkText(t, a, "\ntabRow tabs")
			typeKeys(a, ".")
			checkText(t, a, "tabs\ntabRow tabs")
		}
	}
}

func TestInlineHintDrawing(t *testing.T) {
	for _, wrap := range []wrapMode{wrapOff, wrapOn} {
		a := scrollApp()
		prepareBracketPainter(a)
		a.h, a.Font = 600, 16
		d := a.doc()
		d.root = tiny("()\ntabRow tabs")
		a.prefs.WordWrap = wrap
		a.bindEditor()
		typeKeys(a, "a.tab")
		waitWordHint(t, a, "Row")
		a.drawCodePane(a.editorList(), d, a.Width, a.codeRight())
		const want = "a.tabRow (1/2)()"
		x, y := a.codeX(), a.editorList().origin()
		got := []byte(strings.Repeat(" ", len(want)))
		for _, q := range a.list {
			if q.u < 512 || int(q.x) < x || int(q.y) >= y+a.lh {
				continue
			}
			col := (int(q.x) - x) / a.cw
			if col >= len(got) || got[col] != ' ' {
				t.Fatalf("wrap=%s: overlapping or unexpected glyph at %d", wrap, col)
			}
			got[col] = byte(q.u - 512)
			if col >= 5 && col < 14 && q.color != a.muted {
				t.Fatal("hint color", q)
			}
		}
		if string(got) != want || a.inputArea.x != x+5*a.cw {
			t.Fatalf("wrap=%s: got %q with caret at %d", wrap, got, a.inputArea.x)
		}
		if a.previewSourceX(x+7*a.cw, y+1) != x+5*a.cw || a.previewSourceX(x+12*a.cw, y+1) != x+5*a.cw || a.previewSourceX(x+15*a.cw, y+1) != x+6*a.cw {
			t.Fatal("incorrect hit testing around the inline hint")
		}
		checkText(t, a, "a.tab()\ntabRow tabs")
	}
}

func TestCompletionAcceptAndContinue(t *testing.T) {
	const rest = "\ntabRow tabs tabRowHeight"
	a := keyApp(t, regularMode, rest)
	typeKeys(a, "a.tab")
	waitWordHint(t, a, "Row")
	press(a, "Return", ctrl|shift)
	checkText(t, a, "a.tab"+rest)
	press(a, "Return", ctrl)
	checkText(t, a, "a.tabRow"+rest)
	waitWordHint(t, a, "Height")
	press(a, "Keypad Enter", ctrl)
	checkText(t, a, "a.tabRowHeight"+rest)
	press(a, "Z", ctrl)
	checkText(t, a, "a.tabRow"+rest)
	press(a, "Z", ctrl)
	checkText(t, a, "a.tab"+rest)

	press(a, "Tab", 0)
	press(a, "Return", ctrl)
	checkText(t, a, "a.tabRow"+rest)
	waitWordHint(t, a, "Height")
	press(a, "Escape", 0)
	press(a, "Return", ctrl)
	checkText(t, a, "a.tabRow"+rest)
	waitWordHint(t, a, "")
}
