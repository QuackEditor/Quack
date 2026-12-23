package main

import (
	"fmt"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Key transitions matter even when the pointer hasn't moved. On macOS Ctrl
// also emulates a secondary click, so only Command follows a symbol.
func (a *app) setSymbolModifier(e event) {
	held := e.ctrl
	if a.frameStyle() == macFrame {
		held = e.command
	}
	held = held && !e.shift && !e.alt && !e.altGr
	if held == a.symbolHeld {
		return
	}
	a.symbolHeld = held
	if held && !a.keepHover() {
		a.dismissHover()
	}
	a.refreshSymbolLink()
}

func (a *app) refreshSymbolLink() {
	var next cursor
	if a.symbolHeld {
		next = a.symbolLinkAt(a.mx, a.my)
	}
	if next == a.linkedSymbol {
		return
	}
	a.linkedSymbol, a.paint = next, true
	if a.win != nil {
		if !next.empty() {
			a.win.pointer(cursorHand)
		} else if a.win.cursor == cursorHand && a.editorRegion(a.mx, a.my) == editorText && !a.popupOpen() {
			a.win.pointer(cursorText)
		}
	}
}

func (a *app) symbolLinkAt(x, y int) cursor {
	if a.drag != "" || a.tabRow.drag != nil || a.settings != nil || a.welcome != nil || a.dialog != "" ||
		a.popupOpen() || a.syncUI.editor != nil || a.editorRegion(x, y) != editorText {
		return cursor{}
	}
	if c := a.activeHoverCard(); c != nil && c.panel.has(x, y) {
		return cursor{}
	}
	d := a.doc()
	if d.readOnly || d.binary() {
		return cursor{}
	}
	// Ctrl-click on a changed line in Git mode selects it for staging.
	if a.gitView != nil && a.comparison == nil {
		row := a.baseRow(a.editorList().index(y))
		if p := a.revision; p != nil && p.hunkAt(row) != nil {
			return cursor{}
		}
		if h := a.changes.open; h != nil && row > h.line && row <= h.line+h.removed+h.added {
			return cursor{}
		}
	}
	span, _, ok := a.symbolAt(x, y)
	if !ok || digit(d.root.at(span.lo())) {
		return cursor{}
	}
	// Reuse the line's lexer state to exclude comments, strings and keywords.
	// Annotations share the color of literals but name a symbol.
	// Keep hit testing bounded on generated lines, just like syntax rendering.
	kind, _ := d.languageFor(a.activeName())
	line := d.root.prefix(span.lo()).lines
	start, end := d.root.start(line), d.root.end(line)
	if kind != plainCode && kind != markdown && end-start <= syntaxLineLimit {
		p := &themes[0]
		state := d.syntaxAt(kind, line, p)
		b := d.root.read(start, end)
		for at := start; at <= span.lo(); {
			n, color := state.next(p, b, at == start)
			if at+n > span.lo() && (color == p.muted || color == p.green || color == p.purple || color == p.gold && b[0] != '@') {
				return cursor{}
			}
			at, b = at+n, b[n:]
		}
	}
	return span
}

// Paint outside the cached glyph row using the same display cells as selections.
func (a *app) underlineSymbol(x, baseline int, span selectionSpan, rtl hebrewRuns) {
	rtl.spans(span, func(part selectionSpan) {
		a.fill(x+part.left*a.cw, baseline+2, (part.right-part.left)*a.cw, 1, a.blue)
	})
}

func (a *app) followSymbol(span cursor) {
	if a.lspAvailable() {
		a.queryLSP(lspbridge.Definition, span.lo(), "", func() { a.followLocalSymbol(span) })
	} else {
		a.followLocalSymbol(span)
	}
}

func (a *app) followLocalSymbol(span cursor) {
	name := string(a.doc().root.read(span.lo(), span.hi()))
	a.withSymbols(func(list []declaration, err error) {
		var matches []declaration
		for _, s := range list {
			if s.name == name && s.pos != span.lo() {
				matches = append(matches, s)
			}
		}
		jump := func(i int) {
			a.goTo(jumpTarget{at: matches[i].pos}, a.location())
		}
		switch len(matches) {
		case 0:
			if a.lspAvailable() {
				a.askLSPAt(lspTypeDefinition, span.lo())
			} else if err != nil {
				a.message(err.Error())
			} else {
				a.message("No matching symbol in this file")
			}
		case 1:
			jump(0)
		default:
			names := make([]string, len(matches))
			for i, s := range matches {
				names[i] = fmt.Sprintf("%s  ·  %d", s.name, s.row)
			}
			a.choices("Go to Symbol", names, jump)
		}
	})
}
