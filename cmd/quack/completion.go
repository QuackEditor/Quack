package main

import (
	"bytes"
	"sort"
	"strconv"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Keep the original prefix and ranking while Tab replaces just the suffix
// between at and head. An index of -1 means no choice has been inserted.
type wordCompletion struct {
	hints    *hintChoices
	doc      *document
	version  uint64
	at, head int
	prefix   string
	names    []string
	index    int
	dot      bool // Vim can repeat the chosen hint
}

func (c *wordCompletion) valid(d *document) bool {
	return c != nil && c.doc == d && c.version == d.version && len(d.carets) == 1 && d.main() == point(c.head)
}

const maxCompletionBytes = 256

func newWordCompletion(d *document) *wordCompletion {
	at := d.main().Head
	prefix := d.root.completionPrefix(at)
	if prefix == "" {
		return nil
	}
	return &wordCompletion{doc: d, version: d.version, at: at, head: at, prefix: prefix, index: -1}
}

func (t *tree) completionPrefix(at int) string {
	// Include a whole preceding rune so a long UTF-8 word cannot look
	// like a shorter prefix at the edge of the window.
	text := t.read(at-maxCompletionBytes-utf8.UTFMax, at)
	p := len(text)
	for p > 0 {
		r, n := utf8.DecodeLastRune(text[:p])
		if !word(r) {
			break
		}
		p -= n
	}
	if p == len(text) || len(text)-p >= maxCompletionBytes {
		return ""
	}
	return string(text[p:])
}

// Ctrl+Space, Tab and the inline hint share this bounded search of the draft.
// Rank each distinct word by the distance to its closest occurrence.
func (t *tree) nearbyWords(at int, prefix string) []string {
	start, end := max(0, at-32768), min(t.len(), at+32768)
	text := t.read(start, end)
	p := at - start - len(prefix)
	distances := map[string]int{}
	var names []string
	for i := 0; i < len(text); {
		match := bytes.Index(text[i:], []byte(prefix))
		if match < 0 {
			break
		}
		j := i + match
		i = j + len(prefix)
		prev, _ := utf8.DecodeLastRune(text[:j])
		if word(prev) {
			continue
		}
		for i < len(text) {
			r, n := utf8.DecodeRune(text[i:])
			if !word(r) {
				break
			}
			i += n
		}
		if j == p || i-j > maxCompletionBytes || j == 0 && start > 0 || i == len(text) && end < t.len() || i-j == len(prefix) {
			continue
		}
		s := string(text[j:i])
		diff := abs(j - p)
		if prev, ok := distances[s]; !ok {
			names = append(names, s)
		} else if diff >= prev {
			continue
		}
		distances[s] = diff
	}
	sort.SliceStable(names, func(i, j int) bool { return distances[names[i]] < distances[names[j]] })
	return names[:min(100, len(names))]
}

// Only offer implicit completions at a word end. Leave Tab to snippets,
// selections and indentation everywhere else.
func canComplete(d *document) bool {
	return !d.readOnly && !d.binary() && d.snippet == nil && len(d.carets) == 1 && d.main().empty() && d.root.kind(d.main().Head) != 1
}

func (a *app) requestCompletions(d *document, manual bool) {
	a.requestHints(d, manual)
	a.assistTyping(d)
	if a.prefs.InlineHints && canComplete(d) {
		a.completion = newWordCompletion(d)
	}
}

// Ctrl+Enter commits the displayed choice. Tab has already applied its
// current choice, so finish that cycle without advancing it.
func (a *app) acceptAndComplete(d *document) {
	if a.focus != "code" || !a.undisturbed() || a.popupOpen() || d == nil || d.readOnly || d.snippet != nil {
		return
	}
	if v := a.providerChoices(); v != nil {
		// Apply just the preview, without starting a Tab cycle.
		a.applyHint(d, v.preview.op, v.preview.op, nil)
		a.editDone()
	} else if hint, _ := a.inlineHint(d); hint != "" {
		a.insertCompletion(a.completion, 0)
	} else if !a.completion.valid(d) || a.completion.index < 0 {
		return
	}
	a.completion = nil
	a.requestCompletions(d, true)
}

// At most one nearby scan per window. While it runs, typing replaces the
// request. Escape or another edit can drop it without waiting for the worker.
func (a *app) pollWordHint() {
	if a.wordLookup != nil {
		select {
		case finish := <-a.wordLookup:
			a.wordLookup = nil
			finish()
		default:
			return
		}
	}
	c := a.completion
	if c == nil || c.hints != nil || c.names != nil {
		return
	}
	if !a.prefs.InlineHints || !c.valid(a.doc()) {
		a.completion = nil
		return
	}
	done := make(chan func(), 1)
	a.wordLookup = done
	t, at, prefix := c.doc.root, c.at, c.prefix
	go func() {
		names := t.nearbyWords(at, prefix)
		done <- func() {
			if a.completion != c || c.names != nil {
				return
			}
			if len(names) == 0 || !c.valid(a.doc()) {
				a.completion = nil
				return
			}
			c.names = names
			a.paint = true
		}
		postWake()
	}()
}

func completionCounter(index, total int) string {
	if total < 2 {
		return ""
	}
	return " (" + strconv.Itoa(index+1) + "/" + strconv.Itoa(total) + ")"
}

// Keep the display counter separate from the suffix Ctrl+Enter accepts.
// Once Tab inserts an option, only the counter remains at the caret.
func (a *app) inlineHint(d *document) (suffix, counter string) {
	c := a.completion
	if !a.prefs.InlineHints || !c.valid(d) || a.providerChoices() != nil {
		return "", ""
	}
	if d.snippet != nil || a.focus != "code" || a.popupOpen() || a.prefs.KeyboardMode == vimMode && a.keys.vim.mode != insert {
		return "", ""
	}
	if c.hints != nil {
		return "", completionCounter(c.index, len(c.hints.edits))
	}
	if c.index < 0 && len(c.names) > 0 {
		suffix = c.names[0][len(c.prefix):]
	}
	return suffix, completionCounter(max(0, c.index), len(c.names))
}

// Tab and the explicit picker also work before the hint arrives or with
// hints turned off.
func (a *app) wordChoices(d *document) *wordCompletion {
	c := a.completion
	if !c.valid(d) || c.hints != nil {
		c = newWordCompletion(d)
	}
	if c != nil && c.names == nil {
		c.names = d.root.nearbyWords(c.at, c.prefix)
	}
	return c
}

func (a *app) completeWord() {
	d := a.doc()
	if h := a.extensions.hint; h != nil && h.partial && a.currentHint(h) && a.requestHints(d, true) {
		return
	}
	if len(d.carets) != 1 || !d.main().empty() {
		a.message("Place one cursor after a word prefix")
		return
	}
	if a.requestAssistance(lspbridge.Completion, true) {
		return
	}
	a.completeLocalWord()
}
func (a *app) completeLocalWord() {
	d := a.doc()
	c := a.wordChoices(d)
	if c == nil {
		if !a.requestHints(d, true) {
			a.message("Type a prefix first")
		}
		return
	}
	a.choices("Complete "+c.prefix, c.names, func(i int) {
		if c.valid(a.doc()) && c.index != i {
			a.insertCompletion(c, i)
		}
	})
	if len(c.names) > 0 {
		a.picker.tabAccept = true
	}
}

func (a *app) tabComplete(d *document, backward bool) bool {
	if a.cycleHint(d, backward) {
		return true
	}
	if !canComplete(d) {
		return false
	}
	c := a.wordChoices(d)
	if c == nil || len(c.names) == 0 {
		return false
	}
	n := len(c.names)
	i := (c.index + 1) % n
	if backward {
		i = (max(0, c.index) + n - 1) % n
	}
	if i != c.index {
		a.insertCompletion(c, i)
	}
	return true
}

func (a *app) insertCompletion(c *wordCompletion, i int) {
	d := c.doc
	suffix := c.names[i][len(c.prefix):]
	d.joinUndo = c.index >= 0
	vim := a.prefs.KeyboardMode == vimMode && a.keys.vim.mode == insert
	ch := &a.keys.vim.inserting
	if vim && ch.changed && ch.version == d.version {
		d.joinUndo = true
	}
	d.apply([]change{{c.at, c.head, suffix}}, false)
	d.joinUndo = false
	if vim {
		// Dot repeats only the final suffix of this insertion.
		if c.index >= 0 && len(ch.text) > 0 {
			ch.text = ch.text[:len(ch.text)-1]
		}
		ch.text = append(ch.text, suffix)
		ch.changed, ch.version = true, d.version
	}
	a.editDone()
	c.index, c.head, c.version = i, d.main().Head, d.version
	a.completion = c
}
