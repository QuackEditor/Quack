package main

import (
	"encoding/json"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
)

const (
	hintWindow  = 64 << 10
	hintTimeout = 10 * time.Second
)

// The UI owns the request. Workers only receive immutable draft snapshots.
// Replacing this pointer also invalidates work that hasn't reached the host yet.
type hintRequest struct {
	origin        extensionOrigin
	provider      *installedExtension
	manual        bool
	partial       bool
	due, deadline time.Time
	id            uint64
	choices       *hintChoices
}

type hintChoices struct {
	preview     *hintPreview
	edits       []change
	left, right int
	original    string
}

func (a *app) hintEligible(d *document) bool {
	return a.session != nil && !a.Restricted && a.HintProvider != "" && !a.privateToolFile() && a.prefs.InlineHints && d != nil &&
		a.focus == "code" && a.undisturbed() && !a.popupOpen() && !a.gitPreviewOpen() && a.changes.open == nil &&
		!d.readOnly && !d.binary() && (d.src == nil || d.src.ready == nil) && d.snippet == nil &&
		len(d.carets) == 1 && d.main().empty() && (a.prefs.KeyboardMode != vimMode || a.keys.vim.mode == insert)
}

func (a *app) requestHints(d *document, manual bool) bool {
	if !a.hintEligible(d) || a.completion != nil && a.completion.index >= 0 {
		return false
	}
	x := &a.extensions
	ext := x.byID(a.HintProvider)
	if ext == nil || !ext.InlineHints || !a.canGrantExtension(ext) {
		return false
	}
	a.cancelHints()
	due := time.Now()
	if !manual {
		due = due.Add(extensionChanges)
	}
	x.hint = &hintRequest{origin: a.extensionOrigin(), provider: ext, manual: manual, due: due}
	return true
}

func (a *app) cancelHints() {
	x := &a.extensions
	if h := x.hint; h != nil {
		x.hint = nil
		if h.id != 0 && x.client != nil {
			x.client.send(extbridge.Message{Kind: extbridge.Cancel, ID: h.id})
		}
		if h.choices != nil {
			a.paint = true
		}
	}
}

func (a *app) currentHint(h *hintRequest) bool {
	return h != nil && h == a.extensions.hint && a.hintEligible(a.doc()) && h.origin == a.extensionOrigin() &&
		a.HintProvider == h.provider.ID && a.extensions.byID(a.HintProvider) == h.provider
}

func (a *app) pollHints(now time.Time) {
	x := &a.extensions
	if h := x.hint; h != nil && (!a.currentHint(h) || !h.deadline.IsZero() && !now.Before(h.deadline)) {
		a.cancelHints()
	}
	if x.hintWork != nil {
		select {
		case finish := <-x.hintWork:
			x.hintWork = nil
			finish(a)
		default:
			return
		}
	}
	h := x.hint
	if h == nil || h.due.IsZero() || now.Before(h.due) {
		return
	}
	h.due = time.Time{}
	h.deadline = now.Add(hintTimeout)
	if x.paused || x.disabled[h.provider.ID] {
		a.cancelHints()
		return
	}
	d := h.origin.doc
	root, at := d.root, h.origin.caret.Head
	req := extbridge.HintRequest{Revision: a.extensionRevision(d), Trigger: "automatic"}
	req.DraftID = strconv.FormatUint(d.serial, 10)
	req.IndentUnit = d.indent.unit()
	if h.manual {
		req.Trigger = "manual"
	}
	if t := h.origin.tab; t != nil && !t.Untitled {
		req.Path = filepath.ToSlash(t.Name)
	}
	kind, _ := d.languageFor(req.Path)
	req.Language = strings.ToLower(languages[kind].name)
	q := extbridge.Run{PrivateStorage: a.PrivateStorage, Hint: &req, Dir: h.provider.dir, Root: a.root, Source: h.provider.source.URL}
	grant := a.Extensions[h.provider.ID]
	done := make(chan func(*app), 1)
	x.hintWork = done
	go func() {
		line := root.prefix(at).lines
		start := root.start(line)
		var data json.RawMessage
		if at-start <= hintWindow && h.provider.grant() == grant {
			q.Allowed = h.provider.Digest()
			text := string(root.read(start, at))
			if utf8.ValidString(text) {
				req.Position = extbridge.Position(lspbridge.EndPosition(text))
				req.Position.Line = line
				data = extbridge.Data(q)
			}
		}
		done <- func(a *app) {
			if !a.currentHint(h) {
				return
			}
			if data == nil || grant != a.Extensions[h.provider.ID] {
				a.cancelHints()
				return
			}
			id, err := a.sendExtension(h.provider, extbridge.ProvideHints, data)
			if err != nil {
				a.cancelHints()
				return
			}
			h.id = id
		}
		postWake()
	}()
}

// Called on the extension reader. The callback binds a read to its original
// run, even when the same extension is asked again at the same position.
func (c *extensionClient) hintRead(m extbridge.Message) func(*app) {
	var q struct {
		Run                     uint64
		BeforeLines, AfterLines int
	}
	if json.Unmarshal(m.Data, &q) != nil || q.Run == 0 || q.BeforeLines < 0 || q.AfterLines < 0 || q.BeforeLines > 500 || q.AfterLines > 500 {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "Invalid cursor window"))
		return nil
	}
	return func(a *app) {
		h := a.extensions.hint
		if c != a.extensions.client || !a.currentHint(h) || h.id != q.Run || h.provider.ID != m.Extension || h.provider.Permissions.Documents == "" {
			c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The request ended"))
			return
		}
		root, at := h.origin.doc.root, h.origin.caret.Head
		c.background(m.ID, func() (any, error) { return readHintLines(root, at, q.BeforeLines, q.AfterLines) })
	}
}

type hintLines struct {
	Prefix    string `json:"prefix"`
	Suffix    string `json:"suffix"`
	Truncated bool   `json:"truncated"`
}

func readHintLines(root *tree, at, before, after int) (hintLines, error) {
	line := root.prefix(at).lines
	start, end := root.start(max(0, line-before)), root.end(min(root.lines()-1, line+after))
	lo, hi := max(start, at-hintWindow), min(end, at+hintWindow)
	b := make([]byte, hi-lo)
	if err := readWindow(root, lo, b); err != nil {
		return hintLines{}, err
	}
	left, right := b[:at-lo], b[at-lo:]
	if lo > start {
		for len(left) > 0 && !utf8.RuneStart(left[0]) {
			left = left[1:]
		}
		if len(left) > 0 && left[0] == '\n' && root.at(lo-1) == '\r' {
			left = left[1:]
		}
	}
	if hi < end && len(right) > 0 {
		if right[len(right)-1] == '\r' {
			right = right[:len(right)-1]
		}
		for len(right) > 0 && !utf8.RuneStart(root.at(at+len(right))) {
			right = right[:len(right)-1]
		}
	}
	return hintLines{string(left), string(right), lo > start || hi < end}, nil
}

func (c *extensionClient) hintReply(m extbridge.Message) func(*app) {
	var hints []extbridge.InlineHint
	if m.Error != nil || len(m.Data) > 512<<10 || json.Unmarshal(m.Data, &hints) != nil || len(hints) > 20 {
		hints = nil
	}
	return func(a *app) {
		x := &a.extensions
		h := x.hint
		if c != x.client || !a.currentHint(h) || h.id != m.ID || m.ID == 0 {
			return
		}
		h.id = 0
		if len(hints) == 0 || x.hintWork != nil {
			a.cancelHints()
			return
		}
		root, at, eol := h.origin.doc.root, h.origin.caret.Head, h.origin.doc.eol
		// Reuse the immutable local results if the nearby scan already finished.
		var names []string
		if c := a.completion; c.valid(h.origin.doc) {
			names = c.names
		}
		done := make(chan func(*app), 1)
		x.hintWork = done
		go func() {
			choices := validateHints(root, at, eol, hints, names)
			done <- func(a *app) {
				if !a.currentHint(h) {
					return
				}
				if len(choices.edits) == 0 {
					a.cancelHints()
					return
				}
				h.deadline = time.Time{}
				h.choices = choices
				a.paint = true
			}
			postWake()
		}()
	}
}

func validateHints(root *tree, at int, eol string, hints []extbridge.InlineHint, names []string) *hintChoices {
	out := &hintChoices{left: at, right: at}
	line := root.prefix(at).lines
	offset := func(p extbridge.Position) (int, bool) {
		if p.Character > hintWindow || p.Line < line-500 || p.Line > line+500 {
			return 0, false
		}
		return lspOffset(root, lspbridge.Position(p))
	}
	for _, hint := range hints {
		op := change{at, at, strings.ReplaceAll(hint.Text, "\r\n", "\n")}
		if len(op.text) > 16384 || strings.ContainsAny(op.text, "\r\x00") || strings.Count(op.text, "\n") > 200 {
			continue
		}
		if eol == "\r\n" {
			op.text = strings.ReplaceAll(op.text, "\n", eol)
		}
		if r := hint.Range; r != nil {
			var ok bool
			if op.a, ok = offset(r.Start); !ok || op.a > at {
				continue
			}
			if op.b, ok = offset(r.End); !ok || op.b < at || op.b-op.a > hintWindow {
				continue
			}
		}
		original := string(root.read(op.a, op.b))
		if original == op.text {
			continue
		}
		// A replacement below the caret must include the unchanged text
		// from the caret to the next edit. Validate the anchor first, then
		// keep those identical lines out of the strikeout and the edit.
		if op.a == at {
			common := 0
			for i := 0; i < min(len(original), len(op.text)) && original[i] == op.text[i]; i++ {
				if original[i] == '\n' {
					common = i + 1
				}
			}
			if common < len(original) && common < len(op.text) {
				op.a += common
				op.text = op.text[common:]
			}
		}
		if out.preview == nil {
			out.preview = newHintPreview(root, op)
			if out.preview == nil {
				continue
			}
		}
		out.left = min(out.left, op.a)
		out.right = max(out.right, op.b)
		out.edits = append(out.edits, op)
	}
	if out.preview == nil {
		return out
	}
	out.original = string(root.read(out.left, out.right))
	// Finalize the same distinct list for the preview and Tab on this worker.
	prefix := root.completionPrefix(at)
	if prefix != "" && root.kind(at) != 1 && names == nil {
		names = root.nearbyWords(at, prefix)
	}
	out.mergeWords(names, prefix, at)
	out.preview.addCounter(len(out.edits))
	return out
}

func (a *app) chooseHintProvider() {
	if a.session == nil || a.remote != nil {
		a.message("Open a local project first")
		return
	}
	names := []string{"Local words only"}
	list := []*installedExtension{nil}
	for _, ext := range a.extensions.installed {
		if ext.InlineHints && a.canGrantExtension(ext) {
			names = append(names, ext.Name+" · "+ext.ID)
			list = append(list, ext)
		}
	}
	a.choices("Inline hint provider for this project", names, func(i int) {
		ext := list[i]
		selectProvider := func() {
			a.cancelHints()
			a.HintProvider = ""
			if ext != nil {
				a.HintProvider = ext.ID
			}
			a.checkpointSoon()
			a.paint = true
		}
		if ext != nil && !a.extensionAllowed(ext) {
			a.askExtension(ext, selectProvider)
			return
		}
		selectProvider()
	})
}

func (a *app) providerChoices() *hintChoices {
	if a.passive != nil {
		return nil
	}
	h := a.extensions.hint
	if !a.currentHint(h) {
		return nil
	}
	return h.choices
}

// Compare edits by the change they make. A provider replacing "tab" with
// "tabRow" and the nearby word inserting "Row" should only appear once.
func (v *hintChoices) mergeWords(names []string, prefix string, at int) {
	seen := make(map[change]bool)
	add := func(op change) {
		key := op
		for key.a < at && len(key.text) > 0 && key.text[0] == v.original[key.a-v.left] {
			key.a++
			key.text = key.text[1:]
		}
		for key.b > max(at, key.a) && len(key.text) > 0 && key.text[len(key.text)-1] == v.original[key.b-v.left-1] {
			key.b--
			key.text = key.text[:len(key.text)-1]
		}
		if !seen[key] {
			seen[key] = true
			v.edits = append(v.edits, op)
		}
	}
	edits := v.edits
	v.edits = nil
	for _, op := range edits {
		add(op)
	}
	for _, name := range names {
		add(change{at, at, name[len(prefix):]})
	}
}

// Include separators before the next identifier, so ".name" and a newline
// plus indentation and the first word each take one keystroke. A final run
// of punctuation (such as closing parentheses) is a step of its own.
func completionWordEnd(s string) int {
	found := false
	for i, r := range s {
		if word(r) {
			found = true
		} else if found {
			return i
		}
	}
	return len(s)
}

func (a *app) acceptNextWord(d *document) {
	if d == nil || d.readOnly || !a.undisturbed() {
		return
	}
	v := a.providerChoices()
	if v == nil {
		if suffix, _ := a.inlineHint(d); suffix != "" {
			a.insertCompletion(a.completion, 0)
			a.completion = nil
		}
		return
	}
	step, rest := v.takeWord()
	if step.text == "" {
		return
	}
	provider := a.extensions.hint.provider
	a.applyHint(d, step, step, nil)
	a.editDone()
	if rest == nil {
		return
	}
	rest.preview = newHintPreview(d.root, rest.edits[0])
	if rest.preview != nil {
		rest.preview.addCounter(len(rest.edits))
		a.extensions.hint = &hintRequest{origin: a.extensionOrigin(), provider: provider, partial: true, choices: rest}
	}
}

func (v *hintChoices) takeWord() (change, *hintChoices) {
	op := v.preview.op
	old := v.original[op.a-v.left : op.b-v.left]
	// A replacement may include the typed prefix or unchanged lines.
	// Skip them and replace at most the corresponding word until the
	// last step, leaving the rest of the draft intact.
	same := 0
	for same < len(old) && same < len(op.text) {
		r, n := utf8.DecodeRuneInString(op.text[same:])
		if x, size := utf8.DecodeRuneInString(old[same:]); x != r || size != n {
			break
		}
		same += n
	}
	end := same + completionWordEnd(op.text[same:])
	if end == len(op.text) {
		return change{op.a + same, op.b, op.text[same:]}, nil
	}
	remaining := old[same:]
	if !strings.HasSuffix(op.text[end:], remaining) {
		remaining = strings.TrimLeftFunc(remaining, word)
	}
	step := change{op.a + same, op.b - len(remaining), op.text[same:end]}
	if op.text[end:] == remaining {
		return step, nil
	}

	// Rebase only compatible alternatives. The accepted bytes are outside
	// the new Tab cycle and can't be overwritten by switching choices.
	at := op.a + end
	rest := &hintChoices{left: at, right: at + len(remaining), original: remaining}
	for _, alt := range v.edits {
		if alt.a == op.a && alt.b == op.b && strings.HasPrefix(alt.text, op.text[:end]) && alt.text[end:] != rest.original {
			rest.edits = append(rest.edits, change{at, rest.right, alt.text[end:]})
		}
	}
	return step, rest
}

// The edit can cover more than the hint that the user chose. In Insert mode dot
// repeats a hint that only adds text, and just the final one of a Tab cycle c.
func (a *app) applyHint(d *document, edit, hint change, c *wordCompletion) {
	at, again := d.main().Head, false
	if c != nil {
		at, again = c.at, c.index >= 0
	}
	vim := a.prefs.KeyboardMode == vimMode && a.keys.vim.mode == insert
	ch := &a.keys.vim.inserting
	d.joinUndo = again || vim && ch.changed && ch.version == d.version
	d.apply([]change{edit}, false)
	d.joinUndo = false
	if !vim {
		return
	}
	if ch.keys == "" {
		ch.keys = "i"
	}
	if again && c.dot && len(ch.text) > 0 {
		ch.text = ch.text[:len(ch.text)-1]
	}
	dot := hint.a == at && hint.b == at
	if dot {
		ch.text = append(ch.text, literalText+hint.text)
	}
	if c != nil {
		c.dot = dot
	}
	ch.changed, ch.version = true, d.version
}

func (a *app) cycleHint(d *document, backward bool) bool {
	c := a.completion
	if !c.valid(d) || c.hints == nil {
		v := a.providerChoices()
		if v == nil {
			return false
		}
		at := d.main().Head
		c = &wordCompletion{doc: d, index: -1, hints: v, at: at, head: at}
	}
	v := c.hints
	n := len(v.edits)
	i := (c.index + 1) % n
	if backward {
		i = (max(0, c.index) + n - 1) % n
	}
	if i == c.index {
		return true
	}
	op := v.edits[i]
	// Restore the original bytes outside this candidate's range in the same edit.
	text := v.original[:op.a-v.left] + op.text + v.original[op.b-v.left:]
	a.applyHint(d, change{v.left, v.right, text}, op, c)
	v.right = v.left + len(text)
	d.set(point(op.a + len(op.text)))
	a.editDone()
	c.index, c.head, c.version = i, d.main().Head, d.version
	a.completion = c
	return true
}
