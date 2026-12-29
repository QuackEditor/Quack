package main

import (
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/markup"
)

// An extension page covers the editor or lives in its own tab. Measure
// its content a few blocks at a time so long pages don't hold up a frame.
type extensionPage struct {
	web              *webPane
	remoteImages     bool
	imageID          string
	projectImages    bool
	tab              *extbridge.PageTab
	refresh          uint64
	owner            *installedExtension
	actions          []extbridge.PageAction
	preview          *editProposal
	diffColor        ink // continuation lines of a wrapped preview hunk
	opening          chan func()
	truncated        bool
	extension, title string
	card             hoverCard
	document         markup.Document
	blocks           []pageBlock
	next             int // block to measure
	key              pageKey
	wantRow          position // scroll here once its line is there
	wantAt           int      // or to this place in the text
	over             pageOver
}

type pageBlock struct {
	start int // in the text of the page
	text  string
	runs  []lspbridge.HoverRun
}

type pageKey struct {
	width, height, left, top int
	scale                    scale
	font, size               float64
	sans, mono               string
	palette                  *palette
}

// What the page covers. It goes away once that changes.
type pageOver struct {
	tab      *tab
	inspect  *commitInspector
	revision *revisionPreview
	review   *gitReview
	merge    *mergeEditor
}

const (
	pageBlockSize  = 2048
	pageBlockLines = 100
	maxPageLines   = 20000
	pageWidth      = 920
	pageBudget     = time.Millisecond
)

// Index selectable text in the reader, before the page reaches the UI thread.
func newExtensionPage(q extbridge.Page) (*extensionPage, error) {
	invalid := extbridge.Errorf(extbridge.InvalidArgument, "The page is not valid")
	if q.Blocks != nil {
		text := q.Blocks.IndexText()
		if len(text) > 2*extbridge.MaxPage || !utf8.ValidString(text) {
			return nil, invalid
		}
		return &extensionPage{title: extensionText(q.Title, 100), document: q.Blocks, card: hoverCard{text: text}}, nil
	}
	// Literal diffs and older hosts provide text with byte-indexed runs.
	if len(q.Text) > 2*extbridge.MaxPage || !utf8.ValidString(q.Text) {
		return nil, invalid
	}
	last := 0
	for _, r := range q.Runs {
		if r.Start < last || r.End <= r.Start || r.End > len(q.Text) || !utf8.RuneStart(q.Text[r.Start]) || r.End < len(q.Text) && !utf8.RuneStart(q.Text[r.End]) {
			return nil, invalid
		}
		last = r.End
	}
	text := strings.Map(func(r rune) rune {
		if r < ' ' && r != '\n' || r == 0x7f {
			return ' ' // also one byte
		}
		return r
	}, q.Text)
	if text == "" {
		text = "\n"
	}
	p := &extensionPage{title: extensionText(q.Title, 100), card: hoverCard{text: text}}
	runs := q.Runs
	for start := 0; start < len(text); {
		end, lines := start, 0
		for end < len(text) && lines < pageBlockLines {
			n := strings.IndexByte(text[end:], '\n') + 1
			if n == 0 {
				n = len(text) - end
			}
			if end > start && end+n-start > pageBlockSize {
				break
			}
			if n > 2*pageBlockSize { // one long line
				n = pageBlockSize
				if i := strings.LastIndexByte(text[end:end+n], ' '); i > 0 {
					n = i + 1
				}
				for !utf8.RuneStart(text[end+n]) {
					n--
				}
			}
			end, lines = end+n, lines+1
		}
		b := pageBlock{start: start, text: text[start:end]}
		for _, r := range runs {
			if r.Start >= end {
				break
			}
			r.Start, r.End = max(r.Start, start)-start, min(r.End, end)-start
			b.runs = append(b.runs, r)
		}
		for len(runs) > 0 && runs[0].End <= end {
			runs = runs[1:]
		}
		p.blocks = append(p.blocks, b)
		start = end
	}
	return p, nil
}

func (a *app) pageOver() pageOver {
	return pageOver{a.current(), a.inspection(), a.revision, a.review, a.syncUI.editor}
}

// The page on screen, if any.
func (a *app) page() *extensionPage {
	if a.session == nil {
		return nil
	}
	if p := a.extensions.page; p != nil && p.over == a.pageOver() {
		return p
	}
	if t := a.current(); t != nil && t.page != nil && a.revision == nil && a.review == nil && a.syncUI.editor == nil && a.inspection() == nil {
		return t.page
	}
	return nil
}

func (a *app) showPage(p *extensionPage) {
	old := a.extensions.page
	if old != nil && old.extension == p.extension && old.title == p.title {
		p.wantRow = max(old.card.row, old.wantRow) // a newer version of the same page
	}
	a.hidePage()
	if a.settings == nil {
		a.dismissHover()
	}
	p.over = a.pageOver()
	a.extensions.page = p
	a.bindEditor()
	a.paint = true
}

func (a *app) closePage() {
	if p := a.page(); p != nil && (p.web != nil || p.tab != nil) {
		a.removeTab(a.Active, false)
		return
	}
	a.hidePage()
}

// Switching tabs dismisses overlays, but leaves a page tab and its scroll intact.
func (a *app) hidePage() {
	p := a.extensions.page
	if p == nil {
		p = a.page()
	}
	if p == nil {
		return
	}
	a.releasePage(p)
	a.extensions.page, a.paint = nil, true
	if a.session != nil {
		a.bindEditor()
	}
}

func (a *app) pageArea() box {
	y := a.barHeight() + revisionBar
	return box{a.Width, y, a.w - a.Width, max(0, a.editorBottom()-y)}
}

// Measure more blocks until the time is up. At least one, so that there is
// always something to point at.
func (a *app) measurePage(p *extensionPage, until time.Time) {
	c := &p.card
	if l := c.markdown; l != nil {
		a.measureMarkdown(l, p.document, until)
	} else {
		a.measurePageText(p, until)
	}
	c.rows = max(1, (c.panel.h-2*hoverPadY)/c.step)
	if c.lineCount() > int(p.wantRow)+c.rows || !p.measuring() {
		c.row, p.wantRow = max(c.row, p.wantRow), 0
	}
	if l := c.markdown; l != nil {
		if p.wantAt > 0 && (l.end() > p.wantAt || !p.measuring()) {
			c.row = position(l.textY(p.wantAt)) / position(c.step)
			p.wantAt = 0
		}
		return
	}
	if p.wantAt > 0 && (c.lines[len(c.lines)-1].start > p.wantAt || !p.measuring()) {
		c.row = position(max(0, sort.Search(len(c.lines), func(i int) bool { return c.lines[i].start > p.wantAt })-1))
		p.wantAt = 0
	}
}

func (a *app) measurePageText(p *extensionPage, until time.Time) {
	c := &p.card
	for p.next < len(p.blocks) && len(c.lines) < maxPageLines {
		b := p.blocks[p.next]
		p.next++
		part := hoverCard{text: b.text, runs: b.runs}
		part.wrap(a.measureHover(&part), min(c.panel.w, pageWidth), 2*a.cw, true)
		for _, line := range part.lines {
			line.start += b.start
			if p.preview != nil && line.start < len(c.text) && (line.start == 0 || c.text[line.start-1] == '\n') {
				switch c.text[line.start] {
				case '+':
					p.diffColor = a.gitNew
				case '-':
					p.diffColor = a.red
				case '@':
					p.diffColor = a.blue
				default:
					p.diffColor = a.fg
				}
			}
			for i := range line.cells {
				line.cells[i].end += b.start
				if p.preview != nil {
					line.cells[i].color = p.diffColor
				}
			}
			c.lines = append(c.lines, line)
		}
		if !time.Now().Before(until) {
			break
		}
	}
	if len(c.lines) >= maxPageLines {
		p.truncated = p.next < len(p.blocks)
		p.next = len(p.blocks)
	}
}

func (p *extensionPage) measuring() bool {
	if l := p.card.markdown; l != nil {
		return l.next < len(p.document)
	}
	return p.key != pageKey{} && p.next < len(p.blocks)
}

// Start over when the size or a font changes, and return to the same text.
func (a *app) layoutPage(p *extensionPage) {
	area := a.pageArea()
	key := pageKey{area.w, area.h, area.x, area.y, a.scale, a.Font, a.prefs.InterfaceSize, a.prefs.InterfaceFont, a.prefs.FontFile, a.palette}
	if p.key == key && (p.card.markdown == nil || p.card.markdown.fonts == a.markdownFonts && !a.imagesReady(p.card.markdown)) {
		return
	}
	c := &p.card
	if c.row > 0 && p.wantAt == 0 {
		if c.markdown != nil {
			p.wantAt, _ = a.markdownHit(c.markdown, 0, c.row.pixels(c.step))
		} else if i := int(c.row); i < len(c.lines) {
			p.wantAt = c.lines[i].start
		}
	}
	p.truncated = false
	p.key, p.next, c.lines, c.panel, c.row = key, 0, nil, area, 0
	if p.document != nil {
		c.markdown = a.newMarkdownLayout(min(area.w, pageWidth) - 2*hoverPadX - hoverCopyWidth)
		c.markdown.page = p
		c.step = a.extensionPx(26)
	} else {
		a.hoverMetrics(c)
	}
	a.measurePage(p, time.Now().Add(2*pageBudget))
}

// Go on with the rest between frames.
func (a *app) pollPage() {
	if p := a.extensions.page; p != nil && (a.session == nil || p.over != a.pageOver()) {
		a.hidePage()
	}
	p := a.page()
	if p == nil {
		return
	}
	if p.opening != nil {
		select {
		case open := <-p.opening:
			p.opening = nil
			open()
			return
		default:
		}
	}
	if l := p.card.markdown; l != nil && l.fonts != a.markdownFonts {
		return // layoutPage will replace the old faces on the next paint
	}
	if p.measuring() && !a.paint {
		wanted := p.wantAt > 0 || p.wantRow > 0 || p.card.lineCount() <= int(p.card.row)+p.card.rows
		a.measurePage(p, time.Now().Add(pageBudget))
		a.paint = wanted || !p.measuring() // the rest is out of sight
	}
}

func (a *app) drawPage(p *extensionPage) {
	if p.web != nil {
		a.drawWeb(webTab)
		return
	}
	a.layoutPage(p)
	area := a.pageArea()
	a.drawComparisonHeading()
	mid := a.barHeight() + revisionBar/2
	a.icon(iconExtension, area.x+16, mid, a.blue)
	right := a.revisionClose().x
	for _, b := range a.pageButtons(p) {
		right = min(right, b.x)
		fg := a.actionFace(b.box, actionRadius, chosenAction(p.preview != nil && b.index == 0), b.has(a.mx, a.my) && !a.popupOpen(), false)
		a.note(b.x+8, mid+4, b.label, fg)
	}
	a.note(area.x+30, mid+4, a.fitName(&a.small, p.title, max(0, right-area.x-40)), a.fg)
	a.finishComparisonHeading()
	a.hoverList(&p.card).bound()
	a.drawHoverLines(&p.card)
	if b := p.card.copyButton(); area.has(a.mx, a.my) && !a.popupOpen() {
		a.drawHoverCopy(&p.card, b, 1)
	}
	a.full()
}

func (a *app) pageMouse(e event) bool {
	p := a.page()
	if p == nil || p.web != nil || a.popupOpen() || a.drag != "" && !a.hoverDrag() {
		return false
	}
	c := &p.card
	inside := e.x > a.Width+splitGrab && e.x < a.w && e.y >= a.barHeight() && e.y < a.editorBottom()
	if !inside && !a.hoverDrag() && c.copyDown == 0 {
		if c.over != "" {
			c.over, a.paint = "", true
		}
		return false
	}
	if e.kind == evDown {
		a.focus = "code"
		if e.button == 1 && a.revisionClose().has(e.x, e.y) {
			a.stopScroll()
			a.closePage()
			return true
		}
	}
	if (e.kind == evDown || e.kind == evMouse) && e.y < a.barHeight()+revisionBar {
		for _, b := range a.pageButtons(p) {
			if b.has(e.x, e.y) {
				if e.kind == evDown && e.button == 1 {
					a.pageAction(p, b.index)
				}
				if e.kind == evMouse && a.win != nil {
					a.win.pointer(cursorHand)
					a.paint = true
				}
				return true
			}
		}
	}
	if p.key != (pageKey{}) && a.hoverCardMouse(c, e) {
		return true
	}
	if e.kind == evMouse {
		a.paint = true
		if a.win != nil {
			icon := cursorArrow
			if a.revisionClose().has(e.x, e.y) {
				icon = cursorHand
			}
			a.win.pointer(icon)
		}
	}
	return true
}

func (a *app) pageKey(e event) bool {
	p := a.page()
	if p == nil || a.focus != "code" || e.alt || p.key == (pageKey{}) {
		return false
	}
	s := a.hoverList(&p.card)
	c := &p.card
	switch {
	case e.key == "Tab" && !e.ctrl && len(p.actions) > 0:
		a.pageAction(p, -1)
	case e.key == "Escape":
		a.closePage()
	case e.ctrl && !e.shift && e.key == "C":
		if !c.selection.empty() && !copyText(c.text[c.selection.lo():c.selection.hi()]) {
			a.copyFailed("the text")
		}
	case e.ctrl && !e.shift && e.key == "A":
		c.selection = cursor{0, len(c.text)}
	case e.key == "Home":
		a.scrollTo(s, 0)
	case e.key == "End":
		a.scrollTo(s, float64(s.limit()))
	case e.ctrl:
		return false
	case e.key == "Up":
		a.scrollPage(s, -1)
	case e.key == "Down":
		a.scrollPage(s, 1)
	case e.key == "PageUp", e.key == "PageDown":
		a.scrollPage(s, e.pageDirection()*s.pageStep())
	default:
		return false
	}
	a.paint = true
	return true
}
