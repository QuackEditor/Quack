package main

import (
	"fmt"
	"strings"
)

type commandID int

const (
	existingKey commandID = iota
	selectLines
	deleteLines
	joinLines
	moveUp
	moveDown
	duplicateUp
	duplicateDown
	sortAscending
	sortDescending
	uppercase
	lowercase
	removeCursor
	matchBracket
	copyLocation
	nextChange
	prevChange
	nextFind
	prevFind
	nextResult
	prevResult
	keepTab
	revealFile
	reopenTab
	goBack
	goForward
	tabNumber
)

type modifiers uint8

const (
	ctrl modifiers = 1 << iota
	shift
	alt
)

type command struct {
	name, key string
	mod       modifiers
	id        commandID
}

// Entries without a key are palette-only. Existing shortcuts are routed
// through key so they retain the same dialog, focus and binary-file rules.
var commands = []command{
	{"Quick Open", "P", ctrl, existingKey},
	{"Find in File", "F", ctrl, existingKey},
	{"Find in Project", "F", ctrl | shift, existingKey},
	{"Replace in File", "H", ctrl, existingKey},
	{"Go to Line or Column", "G", ctrl, existingKey},
	{"Go Back", "Left", alt, goBack},
	{"Go Forward", "Right", alt, goForward},
	{"Reopen Closed Tab", "T", ctrl | shift, reopenTab},
	{"Reveal Active File in Tree", "E", ctrl | shift, revealFile},
	{"Keep Preview Open", "Return", ctrl, keepTab},
	{"Copy File Location", "C", ctrl | shift, copyLocation},
	{"Jump to Matching Bracket", "\\", ctrl | shift, matchBracket},
	{"Select Line", "L", ctrl, selectLines},
	{"Delete Line", "K", ctrl | shift, deleteLines},
	{"Join Lines", "J", ctrl, joinLines},
	{"Move Line Up", "Up", alt, moveUp},
	{"Move Line Down", "Down", alt, moveDown},
	{"Duplicate Line Down", "Down", alt | shift, duplicateDown},
	{"Duplicate Line Up", "Up", alt | shift, duplicateUp},
	{"Remove Last Cursor", "U", ctrl, removeCursor},
	{"Sort Lines Ascending", "", 0, sortAscending},
	{"Sort Lines Descending", "", 0, sortDescending},
	{"Convert to Uppercase", "", 0, uppercase},
	{"Convert to Lowercase", "", 0, lowercase},
	{"Find Next", "F3", 0, nextFind},
	{"Find Previous", "F3", shift, prevFind},
	{"Next Project Result", "F4", 0, nextResult},
	{"Previous Project Result", "F4", shift, prevResult},
	{"Next Git Change", "F7", 0, nextChange},
	{"Previous Git Change", "F7", shift, prevChange},
	{"Save File", "S", ctrl, existingKey},
	{"Save All", "S", ctrl | shift, existingKey},
	{"Close Tab", "W", ctrl, existingKey},
	{"Open Settings", ",", ctrl, existingKey},
}

func (c command) event() event {
	return event{key: c.key, ctrl: c.mod&ctrl != 0, alt: c.mod&alt != 0, shift: c.mod&shift != 0}
}

func (c command) available(d *document) bool {
	switch c.id {
	case existingKey:
		switch c.key {
		case "P", ",":
			return true
		case "F":
			return d != nil || c.mod&shift != 0
		case "H":
			return d != nil && !d.binary()
		}
		return d != nil
	case reopenTab, goBack, goForward, nextResult, prevResult, tabNumber:
		return true
	case nextFind, prevFind, keepTab, revealFile:
		return d != nil
	default:
		return d != nil && !d.binary()
	}
}

func (a *app) commandKey(e event) bool {
	if e.ctrl && e.shift && !e.alt && e.key == "P" {
		a.openCommands()
		return true
	}
	if (a.focus == "search" || a.focus == "tree") && e.key != "F4" && !e.ctrl {
		return false
	}
	if e.ctrl && !e.alt && !e.shift && isTabNumber(e.key) {
		a.switchTab(int(e.key[0] - '1'))
		return true
	}
	if !e.ctrl && !e.alt && e.key != "F3" && e.key != "F4" && e.key != "F7" {
		return false
	}
	if e.key == "Keypad Enter" {
		e.key = "Return"
	}
	for _, c := range commands {
		if c.id == existingKey || c.key == "" || c.key != e.key {
			continue
		}
		b := c.event()
		if (a.focus == "search" || a.focus == "tree") && c.id != nextResult && c.id != prevResult && c.id != reopenTab && c.id != revealFile {
			continue
		}
		if e.ctrl == b.ctrl && e.shift == b.shift && e.alt == b.alt && c.available(a.doc()) {
			a.runCommand(c)
			return true
		}
	}
	return false
}

func isTabNumber(key string) bool { return len(key) == 1 && key[0] >= '1' && key[0] <= '9' }

func (a *app) runCommand(c command) {
	d := a.doc()
	if !c.available(d) {
		return
	}
	switch c.id {
	case existingKey:
		a.key(c.event())
	case tabNumber:
		a.switchTab(int(c.key[0] - '1'))
	case keepTab:
		a.keepPreview()
	case revealFile:
		a.revealFile()
	case reopenTab:
		a.reopenTab()
	case goBack, goForward:
		a.travel(c.id == goForward)
	case nextFind, prevFind:
		if a.lastFind == "" {
			a.prompt("find")
			return
		}
		a.searchFile(a.lastFind, c.id == prevFind)
	case nextResult, prevResult:
		a.stepResult(c.id == prevResult)
	case nextChange, prevChange:
		a.stepChange(c.id == prevChange)
	case copyLocation:
		if d.src != nil && d.src.ready != nil && d.main().Head >= initialPages*pageSize {
			if err := d.installIndex(<-d.src.ready); err != nil {
				a.message(err.Error())
				return
			}
		}
		copyText(a.fileLocation())
		a.message("File location copied")
	case matchBracket:
		a.jumpBracket()
	case removeCursor:
		if len(d.carets) > 1 {
			d.carets = d.carets[:len(d.carets)-1]
			a.reveal()
		}
	default:
		version := d.version
		a.targetLine, d.pending = 0, -1
		if err := d.lineCommand(c.id); err != nil {
			a.message(err.Error())
		} else if version != d.version {
			a.editDone()
		} else {
			a.reveal()
		}
	}
}

func (a *app) fileLocation() string {
	d := a.doc()
	x, y := d.root.xy(d.main().Head, d.indent.size())
	return fmt.Sprintf("%s:%d:%d", a.activeName(), y+1, x+1)
}

func (a *app) searchFile(query string, reverse bool) {
	d := a.doc()
	a.lastFind = query
	var hit int
	if reverse {
		hit = findPrevious(d.root, []byte(query), d.main().lo())
	} else {
		hit = findNext(d.root, []byte(query), d.main().hi())
	}
	if hit < 0 {
		a.message("No match")
		return
	}
	defer a.remember(a.location())
	a.closeHunk()
	d.set(cursor{hit, hit + len(query)})
	a.reveal()
	if a.findOpen() {
		a.uncoverMatch()
	}
}

func (a *app) stepResult(reverse bool) {
	n := len(a.results)
	if a.quick || n == 0 {
		a.message("No project results")
		return
	}
	i, step := a.resultSelect, 1
	if reverse {
		step = -1
	}
	// The first result is highlighted before it has ever been opened.
	if i < 0 || i >= n {
		i = 0
		if reverse {
			i = n - 1
		}
	} else if v, d := a.results[i], a.doc(); d != nil && a.activeName() == v.path && d.main() == (cursor{v.pos, v.pos + len(a.search.text)}) {
		i = (i + step + n) % n
	}
	for count := 0; count < n; count++ {
		if !a.results[i].group {
			a.jump(i)
			a.sidebarList().reveal(i, 1)
			return
		}
		i = (i + step + n) % n
	}
}

func (a *app) stepChange(reverse bool) {
	g, d := &a.changes, a.doc()
	if len(g.hunks) == 0 || g.name != a.activeName() || g.snapshot != d.root {
		a.message("No Git changes available")
		return
	}
	row := d.root.prefix(d.main().Head).lines
	// Git can anchor a deletion just past the final line.
	last := d.root.lines() - 1
	target := min(last, g.hunks[0].line)
	if reverse {
		target = min(last, g.hunks[len(g.hunks)-1].line)
	}
	for _, h := range g.hunks {
		if reverse {
			if h.line+max(1, h.added) <= row {
				target = h.line
			}
		} else if min(h.line, last) > row {
			target = h.line
			break
		}
	}
	a.gotoPosition(target+1, 1)
}

// Scan in bounded windows in either direction. A match is deliberately
// textual, so it works without a parser, a syntax cache or a file index.
func (t *tree) bracket(at int) int {
	const pairs = "()[]{}"
	i := strings.IndexByte(pairs, t.at(at))
	if i < 0 {
		at--
		i = strings.IndexByte(pairs, t.at(at))
		if i < 0 {
			return -1
		}
	}
	step := 1 - 2*(i%2)
	depth := 1
	buf := make([]byte, min(32<<10, t.len()))
	for p := at + step; p >= 0 && p < t.len(); {
		lo, hi := p, min(t.len(), p+len(buf))
		if step < 0 {
			lo, hi = max(0, p+1-len(buf)), p+1
		}
		if readWindow(t, lo, buf[:hi-lo]) != nil {
			return -1
		}
		for ; p >= lo && p < hi; p += step {
			switch buf[p-lo] {
			case pairs[i]:
				depth++
			case pairs[i^1]:
				depth--
				if depth == 0 {
					return p
				}
			}
		}
	}
	return -1
}

func (a *app) jumpBracket() {
	d := a.doc()
	defer a.remember(a.location())
	for i, c := range d.carets {
		if at := d.root.bracket(c.Head); at >= 0 {
			d.carets[i] = point(at)
		}
	}
	a.reveal()
}
