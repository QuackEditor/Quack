package main

import (
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/markup"
)

// Documents and compact hover tables lay out relative to their column.
// Scrolling only moves the origin.
type markdownLayout struct {
	width, height int
	page          *extensionPage
	blocked       bool
	waiting       map[registryImageKey]bool
	fonts         *markdownFonts
	compact       *compactTable
	palette       *palette
	blocks        []markdownBlock
	links         []markdownLink
	next          int
	flow          markdownFlow
}

type markdownBlock struct {
	kind                string
	marker              string
	start, indent, y, h int
	header              bool
	pieces              []markdownPiece
}

type markdownPiece struct {
	box
	image  *markdownImage
	font   *face
	text   string
	start  int // byte offset in the selectable text
	link   int // one-based index in links
	style  markup.Style
	tokens []markdownToken
}

type markdownToken struct {
	end   int
	color ink
}

// A single paragraph, fence or table cell can span the whole page. Keep
// the pen between frames so even these can yield within the page budget.
type markdownFlow struct {
	cell, part, offset int
	x, y, rowTop       int
	lexer              syntax
	source             []byte
	sourceAt           int
	token              markdownToken
}

func (a *app) newMarkdownLayout(width int) *markdownLayout {
	a.prepareMarkdownFonts()
	return &markdownLayout{width: max(1, width), fonts: a.markdownFonts, palette: a.palette}
}

func (a *app) layoutMarkdown(doc markup.Document, width int) *markdownLayout {
	l := a.newMarkdownLayout(width)
	a.measureMarkdown(l, doc, time.Time{})
	return l
}

func (a *app) measureMarkdown(l *markdownLayout, doc markup.Document, until time.Time) {
	for l.next < len(doc) {
		line := doc[l.next]
		if line.Kind == "space" {
			l.height += a.extensionPx(10)
			l.next++
		} else if a.layoutMarkdownBlock(l, line, until) {
			l.next++
			l.flow = markdownFlow{}
		} else {
			return
		}
		if !until.IsZero() && !time.Now().Before(until) {
			return
		}
	}
}

func (a *app) layoutMarkdownBlock(l *markdownLayout, line markup.Block, until time.Time) bool {
	w := &l.flow
	inset, pad, step := 0, 0, a.extensionPx(26)
	gap := 0
	switch line.Kind {
	case "heading":
		step = a.extensionPx(49)
	case "subheading":
		gap, step = a.extensionPx(20), a.extensionPx(36)
	case "minor":
		gap, step = a.extensionPx(12), a.extensionPx(30)
	case "item":
		inset, pad = 22, 3
		if line.Ordered {
			inset = max(inset, a.width(&l.fonts.body, line.Marker())+10)
		}
	case "quote", "code":
		inset, pad = 14, 6
	case "table":
		pad = 10
		if l.compact != nil {
			pad, step = 0, l.compact.step
		}
	}
	if w.cell == 0 && w.part == 0 && w.offset == 0 {
		b := markdownBlock{start: line.Start, kind: line.Kind, y: l.height + gap, header: line.Kind == "table" && line.First}
		if l.compact != nil {
			b.start += l.compact.offset
		}
		if line.Kind == "item" {
			b.indent = min(l.width/2, 22*clamp(line.Depth, 0, 12))
			if line.Ordered {
				b.marker = line.Marker()
			}
		}
		if line.Kind == "code" {
			w.lexer = syntax{kind: fenceKind([]byte(line.Language))}
		}
		l.blocks = append(l.blocks, b)
	}
	b := &l.blocks[len(l.blocks)-1]
	if line.Kind == "rule" {
		b.h = 12
		l.height = b.y + b.h
		return true
	}
	// Stack wide tables, advancing each band by its tallest cell.
	cols := max(1, min(len(line.Cells), l.width/a.extensionPx(140)))
	if l.compact != nil {
		cols = len(l.compact.columns)
	}
	for {
		parts, left, width := line.Parts, b.indent+inset, l.width-b.indent-2*inset
		if w.cell < len(line.Cells) {
			parts = line.Cells[w.cell]
			if l.compact != nil {
				col := l.compact.columns[w.cell%cols]
				left, width = col.x, col.w
			} else {
				width = l.width / cols
				left, width = w.cell%cols*width+12, width-24
			}
		}
		for w.part < len(parts) {
			p := parts[w.part]
			a.wrapMarkdown(l, b, p, left, pad, width, step)
			if w.offset >= len(p.Text) {
				w.part++
				w.offset = 0
			}
			b.h = max(b.h, w.y+step+2*pad)
			l.height = b.y + b.h
			if !until.IsZero() && !time.Now().Before(until) {
				return false
			}
		}
		b.h = max(b.h, w.y+step+2*pad)
		l.height = b.y + b.h
		w.cell++
		if w.cell >= len(line.Cells) {
			return true
		}
		if w.cell%cols == 0 {
			w.rowTop = b.h - 2*pad
		}
		w.x, w.y, w.part = 0, w.rowTop, 0
		if !until.IsZero() && !time.Now().Before(until) {
			return false
		}
	}
}

func (a *app) wrapMarkdown(l *markdownLayout, b *markdownBlock, p markup.Span, left, pad, width, step int) {
	w := &l.flow
	fonts := l.fonts
	var f *face
	switch {
	case l.compact != nil:
		f = a.hoverFace(p.Style)
	case b.kind == "heading":
		f = &fonts.title
	case b.kind == "subheading":
		f = &fonts.section
	case b.kind == "minor":
		f = &fonts.minor
	case p.Code() || b.kind == "code":
		f = &fonts.code
	case p.Bold() || b.header || p.URL != "":
		f = &fonts.strong
	case p.Italic():
		f = &fonts.italic
	default:
		f = &fonts.body
	}
	var img *markdownImage
	if p.Image != "" && w.offset == 0 && l.compact == nil {
		if p.Screenshot != "" && width > 0 {
			img = &markdownImage{hash: p.Screenshot, key: registryImageKey{p.Screenshot, min(2400, max(1, a.px(width)))}}
		} else {
			img = a.markdownImage(l, p.Image, width)
		}
		if img != nil {
			if tiles := a.extensions.catalog.images[img.key]; len(tiles) > 0 {
				img.ready = true
				size := tiles[len(tiles)-1].Rect.Max
				iw, ih := max(1, a.logical(size.X)), max(1, a.logical(size.Y))
				if w.x > 0 && (ih > step || w.x+iw*64 > width*64) {
					w.x, w.y = 0, w.y+step
				}
				piece := markdownPiece{box: box{left + (w.x+32)/64, pad + w.y, iw, max(step, ih)}, image: img, text: p.Text, font: f, start: p.Start}
				l.addPiece(b, piece, p.URL)
				w.offset = len(p.Text)
				if ih > step {
					w.x, w.y = width*64, w.y+ih-step
				} else {
					w.x += iw * 64
				}
				return
			}
		}
	}
	padding := 0
	if p.Code() && l.compact == nil {
		padding = 5 * 64
	}
	text := p.Text[w.offset:]
	if b.kind == "code" && w.offset > 0 && p.Text[w.offset-1] != '\n' {
		indent := min(max(0, width/3), a.width(f, "  "))
		left, width = left+indent, width-indent
	}
	// Keep fractional advances within a run. Even in a very narrow column
	// always consume at least one grapheme on an empty row.
	end, space, advance, breakWidth := 0, -1, 0, 0
	for end < len(text) && text[end] != '\n' {
		n, size := a.labelUnit(f, text[end:])
		if text[end] == ' ' && b.kind != "code" {
			space, breakWidth = end, advance
		}
		if (w.x+advance+size+2*padding+32)/64 > width && (w.x != 0 || end != 0) {
			break
		}
		end += n
		advance += size
		if p.Code() && text[end-1] == '-' || b.kind == "code" && strings.ContainsRune(" ,(.", rune(text[end-1])) {
			space, breakWidth = end, advance
		}
	}
	if end < len(text) && text[end] != '\n' {
		if space >= 0 {
			end, advance = space, breakWidth
		} else if w.x != 0 {
			w.x, w.y = 0, w.y+step
			return
		}
	}
	if end > 0 || b.kind == "code" {
		piece := markdownPiece{box: box{left + (w.x+padding+32)/64, pad + w.y, (advance + 32) / 64, step}, text: text[:end], font: f, start: p.Start + w.offset, style: p.Style}
		if l.compact != nil {
			piece.start += l.compact.offset
		}
		piece.image = img
		if b.kind == "code" && w.lexer.kind != plainCode {
			w.highlight(&piece, p.Text, a.palette)
		}
		l.addPiece(b, piece, p.URL)
		w.x += advance + 2*padding
	}
	w.offset += end
	if end < len(text) {
		if text[end] == '\n' {
			w.offset++
		} else if b.kind != "code" {
			w.offset += len(text[end:]) - len(strings.TrimLeft(text[end:], " "))
		}
		w.x, w.y = 0, w.y+step
	}
}

func (l *markdownLayout) addPiece(b *markdownBlock, piece markdownPiece, url string) {
	if url != "" {
		l.links = append(l.links, markdownLink{box{piece.x, b.y + piece.y, piece.w, piece.h}, url})
		piece.link = len(l.links)
	}
	b.pieces = append(b.pieces, piece)
}

// Feed the lexer source lines, not visual rows. A token can span several
// wraps. Limit lookahead on generated lines to keep each step bounded.
func (w *markdownFlow) highlight(piece *markdownPiece, text string, palette *palette) {
	end := w.offset + len(piece.text)
	for at := w.offset; at < end; {
		if at >= w.token.end {
			if at >= w.sourceAt+len(w.source) {
				line := text[at:min(len(text), at+pageBlockSize)]
				line, _, _ = strings.Cut(line, "\n")
				w.sourceAt, w.source = at, []byte(line)
			}
			n, color := w.lexer.next(palette, w.source[at-w.sourceAt:], at == 0 || text[at-1] == '\n')
			w.token = markdownToken{at + n, color}
		}
		at = min(end, w.token.end)
		piece.tokens = append(piece.tokens, markdownToken{at - w.offset, w.token.color})
	}
}
