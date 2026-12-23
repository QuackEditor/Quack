package main

import (
	"bytes"
	"context"
	"regexp"
	"strconv"
	"unicode/utf8"
)

type matchOptions struct {
	IgnoreCase bool
	WholeWord  bool
	Folder     string
}

func (o matchOptions) scoped(name string) bool { return o.Folder == "" || withinEntry(name, o.Folder) }

type matcher struct {
	query  string
	word   bool
	folded *regexp.Regexp
}

func (o matchOptions) compile(query string) matcher {
	m := matcher{query: query, word: o.WholeWord}
	if o.IgnoreCase && query != "" && utf8.ValidString(query) {
		m.folded, _ = regexp.Compile("(?i)" + regexp.QuoteMeta(query))
	}
	return m
}

// A comparison can highlight the project search in one pane and Find in
// the other. Keep both compiled across frames.
func (a *app) textMatcher(query string) matcher {
	if query == "" {
		return matcher{}
	}
	for _, m := range a.highlight {
		if m.query == query && m.word == a.options.WholeWord && (m.folded != nil) == a.options.IgnoreCase {
			return m
		}
	}
	m := a.options.compile(query)
	a.highlight = [2]matcher{m, a.highlight[0]}
	return m
}
func (m matcher) plain() bool { return !m.word && m.folded == nil }
func (m matcher) span() int {
	if m.folded != nil {
		return len(m.query) * utf8.UTFMax
	}
	return len(m.query)
}

// Return byte coordinates in the original text. Unicode simple folding can
// change the UTF-8 width of a match, for example K and the Kelvin sign.
func (m matcher) next(b []byte, from int) (int, int) {
	for from < len(b) && m.query != "" {
		var lo, hi int
		if m.folded != nil {
			x := m.folded.FindIndex(b[from:])
			if x == nil {
				break
			}
			lo, hi = from+x[0], from+x[1]
		} else {
			i := bytes.Index(b[from:], []byte(m.query))
			if i < 0 {
				break
			}
			lo, hi = from+i, from+i+len(m.query)
		}
		if !m.word {
			return lo, hi
		}
		left, _ := utf8.DecodeLastRune(b[:lo])
		right, _ := utf8.DecodeRune(b[hi:])
		if !word(left) && !word(right) {
			return lo, hi
		}
		_, n := utf8.DecodeRune(b[lo:])
		from = lo + n
	}
	return -1, -1
}
func (m matcher) matches(t *tree, c cursor) bool {
	// Offsets of remote results come from the server. Don't trust them.
	if c.empty() || c.lo() < 0 || c.hi() > t.len() || c.hi()-c.lo() > m.span() {
		return false
	}
	start := max(0, c.lo()-utf8.UTFMax)
	i, j := m.next(t.read(start, min(t.len(), c.hi()+utf8.UTFMax)), c.lo()-start)
	return start+i == c.lo() && start+j == c.hi()
}
func (m matcher) scan(ctx context.Context, t *tree, from, to int, hit func(int, int) bool) error {
	if m.plain() {
		return scan(ctx, t, []byte(m.query), from, to, func(i int) bool { return hit(i, i+len(m.query)) })
	}
	return m.scanWindows(ctx, t, from, to, nil, hit)
}

// Project searches can read unindexed snapshots. Count newlines in the
// windows already being scanned, excluding overlap from adjacent windows.
func (m matcher) scanWindows(ctx context.Context, t *tree, from, to int, line *int, hit func(int, int) bool) error {
	const block = 128 << 10
	extra := m.span() + utf8.UTFMax
	buf := make([]byte, min(t.len(), block+extra+utf8.UTFMax))
	for at := from; at < to; {
		if err := ctx.Err(); err != nil {
			return err
		}
		left, end := max(0, at-utf8.UTFMax), min(at+block, to)
		b := buf[:min(t.len(), end+extra)-left]
		if err := readWindow(t, left, b); err != nil {
			return err
		}
		counted := at - left
		for at < end {
			lo, hi := m.next(b, at-left)
			if lo < 0 || left+lo >= end || left+hi > to {
				break
			}
			if line != nil {
				*line += bytes.Count(b[counted:lo], []byte{'\n'})
				counted = lo
			}
			if !hit(left+lo, left+hi) {
				return nil
			}
			at = left + hi
		}
		at = max(at, end)
		if line != nil {
			*line += bytes.Count(b[counted:at-left], []byte{'\n'})
		}
	}
	return nil
}
func (m matcher) find(ctx context.Context, t *tree, from cursor, back bool) cursor {
	if m.plain() {
		q := []byte(m.query)
		var n int
		if back {
			n = previousMatch(ctx, t, q, from.lo())
		} else {
			n = nextFileMatch(ctx, t, q, from.hi(), nil)
		}
		return cursor{n, n + len(q)}
	}
	result := point(-1)
	hit := func(i, j int) bool { result = cursor{i, j}; return back }
	if back {
		m.scan(ctx, t, 0, from.lo(), hit)
	} else {
		m.scan(ctx, t, from.hi(), t.len(), hit)
	}
	if result.Head < 0 {
		m.scan(ctx, t, 0, t.len(), hit)
	}
	return result
}
func (v result) selection(query string) cursor {
	n := v.length
	if n == 0 {
		n = len(query)
	}
	return cursor{v.pos, v.pos + n}
}

func (a *app) toggleSearch(changeCase bool) {
	a.cancelScan()
	if changeCase {
		a.options.IgnoreCase = !a.options.IgnoreCase
	} else {
		a.options.WholeWord = !a.options.WholeWord
	}
	if !a.quick {
		a.scheduleSearch()
	}
	if !a.findOpen() && a.focus != "search" {
		label := "Case sensitive"
		if a.options.IgnoreCase {
			label = "Ignore case"
		}
		if a.options.WholeWord {
			label += " · Whole words"
		}
		a.message(label)
	}
	a.paint = true
}

const searchControlsHeight = 29

func (a *app) searchFilters() box {
	// Opening the first preview adds a status bar. Keep the results under the pointer.
	if a.quick || a.options.Folder == "" && (a.search.text == "" || a.h-statusHeight-a.barHeight() < 135) {
		return box{}
	}
	row := a.searchRow()
	return box{0, row.y + row.h + a.syncHeight(), a.Width - 1, searchControlsHeight}
}

func (a *app) searchFooterHeight() int {
	_, detail := a.searchDetail()
	return detail
}
func (a *app) drawSearchOptions() {
	row := a.searchFilters()
	if row.h == 0 {
		return
	}
	y := row.y
	if v, h := a.searchDetail(); h > 0 {
		a.drawSearchDetail(v, a.contentBottom()-h, h)
	}
	a.clip = row
	a.fill(0, y, a.Width-1, searchControlsHeight, a.top)
	a.fill(0, y+row.h-1, a.Width-1, 1, a.border)
	for i, s := range []string{"Case", "Word"} {
		c := a.dim
		b := box{6 + i*54, y + 3, 50, 23}
		a.rounded(b, 5, a.border)
		if i == 0 && !a.options.IgnoreCase || i == 1 && a.options.WholeWord {
			c = a.filterText()
			a.rounded(b, 5, a.active)
		} else {
			a.rounded(b.inset(1), 4, a.top)
		}
		a.note(14+i*54, y+19, s, c)
	}
	if folder := a.options.Folder; folder != "" {
		a.note(120, y+19, a.fitName(&a.small, folder, max(0, a.Width-125)), a.fg)
	} else if view := a.sidebarResults(); view != nil && !view.quickResults && !a.searchBusy() {
		total := matchLabel(view.matchCount)
		x := a.Width - 12 - a.width(&a.small, total)
		if x > 120 {
			a.note(x, y+19, total, a.dim)
		}
	}
	a.full()
}

func matchLabel(n int) string {
	if n == 1 {
		return "1 match"
	}
	return strconv.Itoa(n) + " matches"
}
