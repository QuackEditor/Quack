package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const hintManifest = `{"id":"test.hints","name":"Hints","version":"1.0.0","api":6,"main":"main.ts","inlineHints":true,"permissions":{"documents":"read"}}`

func enableTestHints(t testing.TB, a *app) {
	t.Helper()
	m, err := extbridge.ParseManifest([]byte(hintManifest))
	must(t, err)
	ext := &installedExtension{Manifest: m}
	a.extensions.installed = []*installedExtension{ext}
	a.HintProvider = ext.ID
	a.Extensions = map[string]string{ext.ID: ext.grant()}
}

func hintRange(l1, c1, l2, c2 int) *extbridge.Range {
	return &extbridge.Range{Start: extbridge.Position{Line: l1, Character: c1}, End: extbridge.Position{Line: l2, Character: c2}}
}

func TestInlineHintWindow(t *testing.T) {
	text := "skip\r\nα\r\n🦆a.tab()\r\ntwo\r\nskip"
	root := tiny(text)
	at := strings.Index(text, "(")
	for _, tc := range []struct {
		n           int
		left, right string
	}{{0, "🦆a.tab", "()"}, {1, "α\r\n🦆a.tab", "()\r\ntwo"}, {500, text[:at], text[at:]}} {
		w, err := readHintLines(root, at, tc.n, tc.n)
		must(t, err)
		if w.Prefix != tc.left || w.Suffix != tc.right || w.Truncated {
			t.Fatalf("window %+v", w)
		}
	}
	text = strings.Repeat("界", hintWindow)
	w, err := readHintLines(tiny(text), 3*hintWindow/2, 1, 1)
	must(t, err)
	if !w.Truncated || !utf8.ValidString(w.Prefix+w.Suffix) || len(w.Prefix) > hintWindow || len(w.Suffix) > hintWindow {
		t.Fatal("unbounded or partial UTF-8 read")
	}
	v := validateHints(root, at, "\r\n", []extbridge.InlineHint{
		{Text: "bad", Range: hintRange(2, 1, 2, 7)}, // split surrogate
		{Text: "elsewhere", Range: hintRange(1, 0, 1, 1)},
		{Text: "bad", Range: hintRange(2, 2, 2, 100)},
		{Text: "x\ny", Range: hintRange(2, 2, 2, 7)},
	}, nil)
	if len(v.edits) != 1 || v.original != "a.tab" || v.edits[0].text != "x\r\ny" {
		t.Fatalf("edits %+v", v)
	}
}

func TestInlineHintMixedCycle(t *testing.T) {
	const rest = "()\nsecond\ntabRow tabs"
	a := keyApp(t, regularMode, rest)
	enableTestHints(t, a)
	typeKeys(a, "a.tab")
	waitWordHint(t, a, "Row")
	d := a.doc()
	h := a.extensions.hint
	if h == nil {
		t.Fatal("no automatic request")
	}
	h.choices = validateHints(d.root, 5, d.eol, []extbridge.InlineHint{
		{Text: "first\nnew", Range: hintRange(0, 0, 1, 6)},
		{Text: "tabRow", Range: hintRange(0, 2, 0, 5)},
		{Text: "Row"},
	}, nil)
	if got := contents(h.choices.preview.grid.roots[0]); got != "first\nnew (1/3)" {
		t.Fatalf("provider and local matches should count once: %q", got)
	}
	for i, step := range []struct {
		back bool
		want string
	}{
		{false, "first\nnew\ntabRow tabs"}, {false, "a.tabRow" + rest}, {false, "a.tabs" + rest},
		{true, "a.tabRow" + rest}, {true, "first\nnew\ntabRow tabs"}, {true, "a.tabs" + rest},
	} {
		if step.back {
			press(a, "Tab", shift)
		} else {
			press(a, "Tab", 0)
		}
		a.pollWordHint()
		checkText(t, a, step.want)
		want := []string{" (1/3)", " (2/3)", " (3/3)", " (2/3)", " (1/3)", " (3/3)"}[i]
		if suffix, count := a.inlineHint(d); suffix != "" || count != want {
			t.Fatal("cycle counter", suffix, count)
		}
		if a.extensions.hint != nil {
			t.Fatal("cycling scheduled another request")
		}
	}
	press(a, "Z", ctrl)
	checkText(t, a, "a.tab"+rest)
	if d.main() != point(5) {
		t.Fatal(d.main())
	}
	press(a, "Z", ctrl|shift)
	checkText(t, a, "a.tabs"+rest)
}

func TestInlineHintRequests(t *testing.T) {
	a := keyApp(t, regularMode, "\ntabRow tabs")
	enableTestHints(t, a)
	c := newExtensionClient()
	defer c.stop()
	a.extensions.client = c
	take := func() extbridge.Message {
		t.Helper()
		waitExtensions(t, a, "inline hint", func() bool { return len(c.out) > 0 })
		return <-c.out
	}
	press(a, "Space", ctrl) // no word prefix on the blank first line
	first := take()
	var run extbridge.Run
	must(t, json.Unmarshal(first.Data, &run))
	if first.Method != extbridge.ProvideHints || first.Extension != "test.hints" || run.Hint.Trigger != "manual" || run.Hint.Path != "a.go" || run.Hint.Language != "go" {
		t.Fatal(first, run.Hint)
	}
	firstDraft := run.Hint.DraftID
	if firstDraft == "" {
		t.Fatal("missing draft identity")
	}
	typeKeys(a, "a.tab")
	if m := take(); m.Kind != extbridge.Cancel || m.ID != first.ID {
		t.Fatal(m)
	}
	waitWordHint(t, a, "Row")
	if len(c.out) != 0 || a.extensionWait() > 251 {
		t.Fatal("debounce", a.extensionWait())
	}
	h := a.extensions.hint
	a.pollHints(h.due)
	second := take()
	must(t, json.Unmarshal(second.Data, &run))
	if run.Hint.DraftID != firstDraft || run.Hint.Trigger != "automatic" || run.Hint.Position.Character != 5 {
		t.Fatal(run.Hint)
	}
	reply := func(id uint64) {
		c.handle(extbridge.Message{Kind: extbridge.Reply, ID: id, Method: extbridge.ProvideHints, Data: extbridge.Data([]extbridge.InlineHint{{Text: "AI"}})})(a)
	}
	reply(first.ID)
	if a.providerChoices() != nil || a.extensions.hint != h {
		t.Fatal("stale response")
	}
	press(a, "Tab", 0)
	checkText(t, a, "a.tabRow\ntabRow tabs")
	reply(second.ID)
	press(a, "Tab", 0)
	checkText(t, a, "a.tabs\ntabRow tabs")
	if m := take(); m.Kind != extbridge.Cancel || m.ID != second.ID {
		t.Fatal(m)
	}
	typeKeys(a, ".")
	press(a, "Space", ctrl|alt)
	third := take()
	press(a, "Escape", 0)
	reply(third.ID)
	if a.extensions.hint != nil || a.completion != nil {
		t.Fatal("Escape revived a hint")
	}
	a.disallowExtension(h.provider)
	typeKeys(a, "x")
	if a.extensions.hint != nil || a.HintProvider != "" {
		t.Fatal("revocation")
	}
}

func TestInlineHintPreview(t *testing.T) {
	for _, wrap := range []wrapMode{wrapOff, wrapOn} {
		a := scrollApp()
		prepareBracketPainter(a)
		a.h, a.Font, a.root = 600, 16, t.TempDir()
		d := a.doc()
		d.root = tiny("()\nnext")
		a.prefs.WordWrap = wrap
		a.bindEditor()
		enableTestHints(t, a)
		typeKeys(a, "a.tab")
		h := a.extensions.hint
		if h == nil {
			t.Fatal("missing hint")
		}
		h.choices = validateHints(d.root, 5, "\n", []extbridge.InlineHint{{Text: "Row\n  more"}, {Text: "other"}}, nil)
		l := a.editorList()
		a.drawCodePane(l, d, a.Width, a.codeRight())
		x, y := a.codeX(), l.origin()
		if l.extra != a.lh || a.at(x+9*a.cw, y+a.lh+1) != 5 || a.at(x+13*a.cw, y+a.lh+1) != 6 || a.at(x+a.cw, y+2*a.lh+1) != 9 {
			t.Fatal(wrap, l.extra, a.at(x+13*a.cw, y+a.lh+1), a.at(x+a.cw, y+2*a.lh+1))
		}
		for row, want := range []string{"a.tabRow", "  more (1/2)()", "next"} {
			got := []byte(strings.Repeat(" ", len(want)))
			for _, q := range a.list {
				if q.u < 512 || int(q.x) < x || int(q.y) < y+row*a.lh || int(q.y) >= y+(row+1)*a.lh {
					continue
				}
				col := (int(q.x) - x) / a.cw
				if col >= len(got) || got[col] != ' ' {
					t.Fatal("overlap", row, col)
				}
				got[col] = byte(q.u - 512)
				if (row == 0 && col >= 5 || row == 1 && col < 12) && q.color != a.muted {
					t.Fatal("ghost color", q)
				}
			}
			if string(got) != want {
				t.Fatalf("%s row %d %q", wrap, row, got)
			}
		}
		checkText(t, a, "a.tab()\nnext")
		h.choices = validateHints(d.root, 5, "\n", []extbridge.InlineHint{{Range: hintRange(0, 2, 1, 4), Text: "replacement"}}, nil)
		a.list = nil
		a.drawCodePane(a.editorList(), d, a.Width, a.codeRight())
		if a.editorList().extra != a.lh {
			t.Fatal("missing diff")
		}
		if wrap == wrapOn {
			h.choices = validateHints(d.root, 5, "\n", []extbridge.InlineHint{{Text: strings.Repeat("X", 160) + "\nmore"}}, nil)
			list := a.editorList()
			if list.extra < 2*a.lh {
				t.Fatal("long ghost did not wrap")
			}
			a.drawCodePane(list, d, a.Width, a.codeRight())
			if a.at(x+a.cw, y+a.lh+list.extra+1) != 9 {
				t.Fatal("wrong line below wrapped preview")
			}
		}
		press(a, "Escape", 0)
		if a.editorList().extra != 0 {
			t.Fatal("preview not dismissed")
		}
	}
}

// Set QUACK_HINT_HOST to a built quack-ext to exercise the real process.
func TestInlineHintProcess(t *testing.T) {
	host := os.Getenv("QUACK_HINT_HOST")
	if host == "" {
		t.Skip("needs quack-ext")
	}
	t.Setenv("PATH", filepath.Dir(host)+string(os.PathListSeparator)+os.Getenv("PATH"))
	a := manifestApp(t, hintManifest)
	ext := a.extensions.installed[0]
	must(t, os.WriteFile(filepath.Join(ext.dir, "main.ts"), []byte(`import {inlineHints} from "quack"
 export function activate(){
 inlineHints.register({async provide(ctx){
 if(ctx.indentUnit !== "   ") throw new Error("Missing draft indent override")
 const {beforeCursor,afterCursor}=await ctx.readLines({beforeLines:2,afterLines:2})
 return [{text:beforeCursor+"|"+afterCursor+"\nnext"}]
 }})
 }`), 0600))
	a.allowExtension(ext)
	a.HintProvider = ext.ID
	a.focus = "code"
	a.doc().indent = indentation{Size: 3}
	typeKeys(a, "a.tab")
	waitExtensions(t, a, "real provider", func() bool { return a.providerChoices() != nil })
	press(a, "Return", ctrl)
	checkText(t, a, "a.taba.tab|one\nnextone\ntwo 🦆 x\n")
	waitExtensions(t, a, "continued provider hint", func() bool { return a.providerChoices() != nil })
	press(a, "Tab", 0)
	checkText(t, a, "a.taba.tab|one\nnextnext|one\nnextone\ntwo 🦆 x\n")
}

func TestInlineHintProviderSelection(t *testing.T) {
	a := keyApp(t, regularMode, "")
	enableTestHints(t, a)
	first := a.extensions.installed[0]
	m, err := extbridge.ParseManifest([]byte(strings.Replace(hintManifest, "test.hints", "test.other", 1)))
	must(t, err)
	other := &installedExtension{Manifest: m}
	a.extensions.installed = append(a.extensions.installed, other)
	a.Extensions[other.ID] = other.grant()
	a.chooseHintProvider()
	a.picker.selected = 2
	a.finishCommands(true)
	if a.HintProvider != other.ID || a.extensions.client != nil {
		t.Fatal("selection must stay lazy")
	}
	a.prefs.InlineHints = false
	typeKeys(a, "x")
	if a.extensions.hint != nil {
		t.Fatal("requested while disabled")
	}
	a.prefs.InlineHints = true
	c := newExtensionClient()
	defer c.stop()
	a.extensions.client = c
	a.current().Untitled = true
	press(a, "Return", 0)
	h := a.extensions.hint
	if h == nil || h.provider != other {
		t.Fatal("missing newline hint")
	}
	a.pollHints(h.due)
	waitExtensions(t, a, "blank line request", func() bool { return len(c.out) > 0 })
	msg := <-c.out
	var run extbridge.Run
	must(t, json.Unmarshal(msg.Data, &run))
	if msg.Extension != other.ID || run.Hint.Path != "" || run.Hint.DraftID == "" || run.Hint.Position.Line != 1 || run.Hint.Position.Character != 0 {
		t.Fatal("untitled metadata", run.Hint)
	}
	a.pollHints(h.deadline)
	if a.extensions.hint != nil || len(c.out) != 1 || (<-c.out).Kind != extbridge.Cancel {
		t.Fatal("deadline did not cancel")
	}
	a.requestHints(a.doc(), false)
	press(a, "Left", 0)
	if a.extensions.hint != nil {
		t.Fatal("motion did not cancel")
	}
	a.requestHints(a.doc(), false)
	a.showTab(a.Active)
	if a.extensions.hint != nil {
		t.Fatal("switch did not cancel")
	}
	a.chooseHintProvider()
	a.finishCommands(true)
	if a.HintProvider != "" || !a.extensionAllowed(first) {
		t.Fatal("local only should leave existing grants intact")
	}
}

func TestRestrictedInlineHints(t *testing.T) {
	a := manifestApp(t, hintManifest)
	ext := a.extensions.installed[0]
	a.allowExtension(ext)
	a.HintProvider, a.focus = ext.ID, "code"
	c := newExtensionClient()
	a.extensions.client = c
	if !a.requestHints(a.doc(), false) {
		t.Fatal("automatic hint was not scheduled")
	}
	a.pollHints(a.extensions.hint.due)
	if a.extensions.hintWork == nil {
		t.Fatal("hint snapshot did not start")
	}
	// Restrict and resume before the UI consumes the snapshot.
	a.setRestricted(true)
	if a.extensions.hint != nil || a.requestHints(a.doc(), true) || a.requestHints(a.doc(), false) {
		t.Fatal("restricted project accepted a hint request")
	}
	a.setRestricted(false)
	next := newExtensionClient()
	a.extensions.client = next
	waitExtensions(t, a, "old snapshot", func() bool { return a.extensions.hintWork == nil })
	if len(c.out) != 0 || len(next.out) != 0 {
		t.Fatal("stale hint reached a provider")
	}
	a.PrivateStorage = true
	if !a.requestHints(a.doc(), true) {
		t.Fatal("lost hint provider after resuming")
	}
	waitExtensions(t, a, "fresh hint", func() bool { return len(next.out) != 0 })
	m := <-next.out
	var run extbridge.Run
	must(t, json.Unmarshal(m.Data, &run))
	if m.Method != extbridge.ProvideHints || !run.PrivateStorage || run.Root != a.root || run.Hint == nil || run.Hint.Trigger != "manual" {
		t.Fatal("fresh hint did not use the current project settings")
	}
}

func TestInlineHintKeyApproval(t *testing.T) {
	const manifest = `{"id":"test.hints","name":"Hints","version":"1.0.0","api":8,"main":"main.ts","inlineHints":true,
  "permissions":{"documents":"read","accounts":{"service":{"title":"AI","server":"api.example.com","apiKey":{"post":["/complete"]}}}}}`
	a := manifestApp(t, manifest)
	ext := a.extensions.installed[0]
	a.focus = "code"
	a.HintProvider = ext.ID
	c := newExtensionClient()
	defer c.stop()
	a.extensions.client = c
	press(a, "Space", ctrl|alt)
	waitExtensions(t, a, "no approval", func() bool { return a.extensions.hint == nil })
	if len(c.out) != 0 {
		t.Fatal("provider contacted without grant")
	}
	a.allowExtension(ext)
	ext.dir += ".other"
	if a.extensionAllowed(ext) {
		t.Fatal("changed linked source inherited an old grant")
	}
	ext.source.URL = "https://example.com/ai"
	a.allowExtension(ext)
	press(a, "Space", ctrl|alt)
	waitExtensions(t, a, "approved", func() bool { return len(c.out) > 0 })
	var run extbridge.Run
	must(t, json.Unmarshal((<-c.out).Data, &run))
	if run.Source != ext.source.URL || run.Allowed != ext.Digest() {
		t.Fatal("missing origin")
	}
	a.disallowExtension(ext)
	if a.extensions.hint != nil || a.HintProvider != "" {
		t.Fatal("revocation left a request alive")
	}
}

func TestInlineHintAcceptAndContinue(t *testing.T) {
	a := keyApp(t, regularMode, "()\nold!\ntabRow")
	enableTestHints(t, a)
	c := newExtensionClient()
	defer c.stop()
	a.extensions.client = c
	typeKeys(a, "a.tab")
	waitWordHint(t, a, "Row")
	d := a.doc()
	a.extensions.hint.choices = validateHints(d.root, 5, d.eol, []extbridge.InlineHint{
		{Text: "first\n🦆new", Range: hintRange(0, 0, 1, 3)},
		{Text: "other"},
	}, nil)
	press(a, "Return", ctrl)
	checkText(t, a, "first\n🦆new!\ntabRow")
	if d.main() != point(len("first\n🦆new")) {
		t.Fatal(d.main())
	}
	waitExtensions(t, a, "follow-up hint", func() bool { return len(c.out) > 0 })
	m := <-c.out
	var run extbridge.Run
	must(t, json.Unmarshal(m.Data, &run))
	if m.Method != extbridge.ProvideHints || run.Hint.Trigger != "manual" || run.Hint.Position != (extbridge.Position{Line: 1, Character: 5}) || run.Hint.Revision != a.extensionRevision(d) {
		t.Fatalf("follow-up request: %+v", run.Hint)
	}
	c.handle(extbridge.Message{Kind: extbridge.Reply, ID: m.ID, Method: extbridge.ProvideHints, Data: extbridge.Data([]extbridge.InlineHint{{Text: "er"}})})(a)
	waitExtensions(t, a, "next preview", func() bool { return a.providerChoices() != nil })
	press(a, "Return", ctrl)
	checkText(t, a, "first\n🦆newer!\ntabRow")
	press(a, "Z", ctrl)
	checkText(t, a, "first\n🦆new!\ntabRow")
	press(a, "Z", ctrl)
	checkText(t, a, "a.tab()\nold!\ntabRow")
}

func TestInlineHintCtrlSpace(t *testing.T) {
	a := keyApp(t, regularMode, "\ntabRow tabs")
	press(a, "Space", ctrl)
	if a.notice != "Type a prefix first" || a.extensions.hint != nil {
		t.Fatal("expected the local prefix prompt without a provider")
	}
	enableTestHints(t, a)
	typeKeys(a, "a.")
	press(a, "Space", ctrl)
	if h := a.extensions.hint; h == nil || !h.manual || h.origin.caret != point(2) || a.picker != nil {
		t.Fatal("expected a manual hint after punctuation")
	}
	press(a, "Escape", 0)
	typeKeys(a, "tab")
	press(a, "Space", ctrl)
	if a.picker == nil || len(a.picker.matches) != 2 || a.picker.matches[0].name != "tabRow" {
		t.Fatal("expected the nearby word picker with a prefix")
	}
}

func TestInlineHintFollowingLines(t *testing.T) {
	for _, key := range []string{"Ctrl+Enter", "Tab"} {
		a := keyApp(t, regularMode, " := load()\r\n\r\nrow.paint()\r\nreturn row.height\r\nitemCount")
		enableTestHints(t, a)
		typeKeys(a, "item")
		d := a.doc()
		before := contents(d.root)
		h := a.extensions.hint
		h.choices = validateHints(d.root, 4, d.eol, []extbridge.InlineHint{
			{Text: " := load()\n\nitem.paint()\nreturn item.height", Range: hintRange(0, 4, 3, 17)},
		}, nil)
		p := h.choices.preview
		if p == nil || p.firstLine != 2 || p.lastLine != 3 || p.op.a != d.root.start(2) || len(h.choices.edits) != 2 {
			t.Fatalf("unexpected preview %+v", p)
		}
		checkText(t, a, before)
		pressKeys(a, key)
		checkText(t, a, "item := load()\r\n\r\nitem.paint()\r\nreturn item.height\r\nitemCount")
		if d.main() != point(d.root.end(3)) {
			t.Fatal(d.main())
		}
		if key == "Tab" {
			pressKeys(a, "Tab")
			checkText(t, a, "itemCount := load()\r\n\r\nrow.paint()\r\nreturn row.height\r\nitemCount")
		}
		pressKeys(a, "Ctrl+Z")
		checkText(t, a, before)
	}
}

func TestInlineHintAcceptWords(t *testing.T) {
	const rest = "!\r\nnext"
	a := keyApp(t, regularMode, rest)
	enableTestHints(t, a)
	typeKeys(a, "a.tab")
	d := a.doc()
	a.extensions.hint.choices = validateHints(d.root, 5, d.eol, []extbridge.InlineHint{
		{Text: "Row.render(δ_2)\n\treturn item()"},
	}, nil)
	want := "a.tab"
	remaining := "Row.render(δ_2)\r\n\treturn item()"
	for _, part := range []string{"Row", ".render", "(δ_2", ")\r\n\treturn", " item", "()"} {
		press(a, "\\", ctrl)
		a.typed("\\")
		want += part
		remaining = strings.TrimPrefix(remaining, part)
		checkText(t, a, want+rest)
		if d.main() != point(len(want)) {
			t.Fatal(d.main())
		}
		if remaining != "" {
			v := a.providerChoices()
			if v == nil || v.preview.op != (change{len(want), len(want), remaining}) || !a.extensions.hint.due.IsZero() {
				t.Fatalf("lost or re-requested %q after %q", remaining, part)
			}
		}
	}
	if a.extensions.hint != nil {
		t.Fatal("finished hint still active")
	}
	press(a, "\\", ctrl)
	checkText(t, a, want+rest)
	pressKeys(a, "Ctrl+Z")
	checkText(t, a, strings.TrimSuffix(want, "()")+rest)
}

func TestInlineHintPartialRefresh(t *testing.T) {
	a := keyApp(t, regularMode, "\ntabRow tabRows")
	enableTestHints(t, a)
	c := newExtensionClient()
	defer c.stop()
	a.extensions.client = c
	typeKeys(a, "a.tab")
	waitWordHint(t, a, "Row")
	d := a.doc()
	a.extensions.hint.choices = validateHints(d.root, 5, d.eol, []extbridge.InlineHint{{Text: "Row.first()"}}, nil)
	press(a, "\\", ctrl)
	checkText(t, a, "a.tabRow\ntabRow tabRows")
	if v := a.providerChoices(); v == nil || len(v.edits) != 2 || v.preview.op.text != ".first()" || v.edits[1].text != "s" {
		t.Fatal("expected the rest of the selected suggestion")
	}
	pressKeys(a, "Ctrl+Space")
	if a.picker != nil || a.providerChoices() != nil {
		t.Fatal("expected a fresh provider request instead of a word picker")
	}
	waitExtensions(t, a, "partial refresh", func() bool { return len(c.out) > 0 })
	m := <-c.out
	var run extbridge.Run
	must(t, json.Unmarshal(m.Data, &run))
	if m.Method != extbridge.ProvideHints || run.Hint.Trigger != "manual" || run.Hint.Position.Character != 8 || run.Hint.Revision != a.extensionRevision(d) {
		t.Fatalf("wrong refresh position: %+v", run.Hint)
	}
	c.handle(extbridge.Message{Kind: extbridge.Reply, ID: m.ID, Method: extbridge.ProvideHints, Data: extbridge.Data([]extbridge.InlineHint{{Text: ".second()"}})})(a)
	waitExtensions(t, a, "fresh suggestion", func() bool { return a.providerChoices() != nil })
	pressKeys(a, "Tab")
	checkText(t, a, "a.tabRow.second()\ntabRow tabRows")
}

func TestInlineHintPartialCycle(t *testing.T) {
	a := keyApp(t, regularMode, "")
	enableTestHints(t, a)
	typeKeys(a, "a.")
	d := a.doc()
	a.extensions.hint.choices = validateHints(d.root, 2, d.eol, []extbridge.InlineHint{
		{Text: "row.first()"}, {Text: "other()"}, {Text: "row.second()"},
	}, nil)
	press(a, "\\", ctrl)
	if v := a.providerChoices(); v == nil || contents(v.preview.grid.roots[0]) != "a.row.first() (1/2)" {
		t.Fatal("expected just the compatible alternatives")
	}
	pressKeys(a, "Tab")
	checkText(t, a, "a.row.first()")
	pressKeys(a, "Tab")
	checkText(t, a, "a.row.second()")
	pressKeys(a, "Ctrl+Z")
	checkText(t, a, "a.row")
	pressKeys(a, "Ctrl+Z")
	checkText(t, a, "a.")
}

func TestInlineHintPartialReplacement(t *testing.T) {
	a := keyApp(t, regularMode, " := load()\nrow.paint()\nreturn row.height")
	enableTestHints(t, a)
	typeKeys(a, "item")
	d := a.doc()
	a.extensions.hint.choices = validateHints(d.root, 4, d.eol, []extbridge.InlineHint{
		{Text: " := load()\nitem.paint()\nreturn item.height", Range: hintRange(0, 4, 2, 17)},
	}, nil)
	press(a, "\\", ctrl)
	checkText(t, a, "item := load()\nitem.paint()\nreturn row.height")
	press(a, "\\", ctrl)
	checkText(t, a, "item := load()\nitem.paint()\nreturn item.height")
	if a.providerChoices() != nil {
		t.Fatal("preview repeated unchanged code")
	}
}

func TestInlineHintPartialDismiss(t *testing.T) {
	a := keyApp(t, regularMode, "\ntabRow")
	typeKeys(a, "a.tab")
	waitWordHint(t, a, "Row")
	press(a, "\\", ctrl)
	checkText(t, a, "a.tabRow\ntabRow")
	enableTestHints(t, a)
	typeKeys(a, ".")
	d := a.doc()
	a.extensions.hint.choices = validateHints(d.root, d.main().Head, d.eol, []extbridge.InlineHint{{Text: "draw(ctx)"}}, nil)
	press(a, "\\", ctrl)
	pressKeys(a, "Escape")
	press(a, "\\", ctrl)
	checkText(t, a, "a.tabRow.draw\ntabRow")
}

// Dot must type what an extension added, also over a newline and after a cycle.
func TestInlineHintVimRepeat(t *testing.T) {
	start := func(t *testing.T, hints ...extbridge.InlineHint) (*app, *document) {
		a := keyApp(t, vimMode, "\ntabRow")
		enableTestHints(t, a)
		typeKeys(a, "i")
		typeKeys(a, "a.tab")
		waitWordHint(t, a, "Row")
		d := a.doc()
		a.extensions.hint.choices = validateHints(d.root, 5, d.eol, hints, nil)
		return a, d
	}
	tab := func(a *app, d *document) { press(a, "Tab", 0) }
	twice := []extbridge.InlineHint{{Text: "One"}, {Text: "Two"}}
	for _, tc := range []struct {
		name   string
		accept func(*app, *document)
		hints  []extbridge.InlineHint
		once   string
		dot    string
	}{
		{"tab", tab, []extbridge.InlineHint{{Text: "Extra"}}, "a.tabExtra", "a.tabExtra"},
		{"all", (*app).acceptAndComplete, []extbridge.InlineHint{{Text: "Extra"}}, "a.tabExtra", "a.tabExtra"},
		{"word", (*app).acceptNextWord, []extbridge.InlineHint{{Text: "Extra more"}}, "a.tabExtra", "a.tabExtra"},
		{"lines", tab, []extbridge.InlineHint{{Text: " {\n\tx\n}"}}, "a.tab {\n\tx\n}", "a.tab {\n\tx\n}"},
		{"cycle", func(a *app, d *document) { tab(a, d); tab(a, d) }, twice, "a.tabTwo", "a.tabTwo"},
		// End and a lost focus start a new insertion, but not a new cycle.
		{"end", func(a *app, d *document) { tab(a, d); press(a, "End", 0); tab(a, d) }, twice, "a.tabTwo", "Two"},
		{"focus", func(a *app, d *document) { a.keys.cancelPending(); tab(a, d) }, twice, "a.tabOne", "One"},
		{"newline", tab, []extbridge.InlineHint{{Text: "\n"}}, "a.tab\n", "a.tab\n"},
		{"tab character", tab, []extbridge.InlineHint{{Text: "\t"}}, "a.tab\t", "a.tab\t"},
		// Dot cannot repeat a replacement, only what was typed before it.
		{"replaced", tab, []extbridge.InlineHint{{Text: "b.tab", Range: hintRange(0, 0, 0, 5)}}, "b.tab", "a.tab"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, d := start(t, tc.hints...)
			tc.accept(a, d)
			checkText(t, a, tc.once+"\ntabRow")
			press(a, "Escape", 0)
			typeKeys(a, "gg")
			typeKeys(a, "0")
			d.indent = indentation{Size: 4} // dot must not expand a tab
			typeKeys(a, ".")
			checkText(t, a, tc.dot+tc.once+"\ntabRow")
			typeKeys(a, "u")
			checkText(t, a, tc.once+"\ntabRow")
		})
	}

	// One undo removes the typed text together with the hint.
	a, d := start(t, extbridge.InlineHint{Text: "Extra"})
	tab(a, d)
	press(a, "Escape", 0)
	typeKeys(a, "u")
	checkText(t, a, "\ntabRow")

	// A new line comes back without the indentation of the current one.
	a = keyApp(t, vimMode, "\ntabRow")
	enableTestHints(t, a)
	typeKeys(a, "i")
	typeKeys(a, "  a.tab")
	waitWordHint(t, a, "Row")
	d = a.doc()
	a.extensions.hint.choices = validateHints(d.root, 7, d.eol, []extbridge.InlineHint{{Text: "x\n"}}, nil)
	a.acceptNextWord(d)
	a.acceptNextWord(d)
	checkText(t, a, "  a.tabx\n\ntabRow")
	press(a, "Escape", 0)
	typeKeys(a, "gg")
	typeKeys(a, "0")
	typeKeys(a, ".")
	checkText(t, a, "  a.tabx\n  a.tabx\n\ntabRow")

	// In a file with other line endings it uses those.
	d.eol = "\r\n"
	typeKeys(a, "gg")
	typeKeys(a, "0")
	typeKeys(a, ".")
	checkText(t, a, "  a.tabx\r\n  a.tabx\n  a.tabx\n\ntabRow")
}
