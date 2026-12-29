package main

import (
	"sort"

	"github.com/QuackEditor/Quack/internal/markup"
)

type markdownLink struct {
	box
	url string
}

func (l *markdownLayout) blockAt(y int) int {
	return sort.Search(len(l.blocks), func(i int) bool { return l.blocks[i].y+l.blocks[i].h > y })
}

// Table cells are in reading order. Other blocks are also in vertical
// order, so a long paragraph or code fence can skip all earlier wraps.
func (b *markdownBlock) visible(top, bottom int) []markdownPiece {
	pieces := b.pieces
	if b.kind != "table" {
		first := sort.Search(len(pieces), func(i int) bool { return pieces[i].y+pieces[i].h > top })
		pieces = pieces[first:]
		pieces = pieces[:sort.Search(len(pieces), func(i int) bool { return pieces[i].y >= bottom })]
	}
	return pieces
}

func (a *app) drawMarkdown(l *markdownLayout, x, top int, selection cursor, hot int) {
	bottom := a.clip.y + a.clip.h
	for _, b := range l.blocks[l.blockAt(a.clip.y-top):] {
		y := top + b.y
		if y >= bottom {
			break
		}
		switch b.kind {
		case "rule":
			a.topLine(x, y+6, l.width, a.border)
		case "item":
			if b.marker != "" {
				a.label(&l.fonts.body, x+b.indent, y+3+a.extensionPx(26)-a.extensionPx(7), b.marker, a.teal)
			} else {
				a.rounded(box{x + b.indent + 5, y + 3 + a.extensionPx(10), a.extensionPx(6), a.extensionPx(6)}, a.extensionPx(3), a.teal)
			}
		case "quote":
			a.fill(x, y, 3, b.h, a.blue)
		case "code":
			a.fill(x, y, l.width, b.h, a.top)
		case "table":
			bg := a.bg.mix(a.fg, 10)
			if b.header {
				bg = a.bg.mix(a.fg, 26)
			}
			a.fill(x, y, l.width, b.h, bg)
			a.bottomLine(x, y+b.h, l.width, a.pane)
		}
		for _, p := range b.visible(a.clip.y-y, bottom-y) {
			rect := box{x + p.x, y + p.y, p.w, p.h}
			if rect.y+p.h <= a.clip.y || rect.y >= bottom {
				continue
			}
			if p.image != nil && a.drawMarkdownImage(l, p.image, rect) {
				if !selection.empty() && selection.lo() < p.start+len(p.text) && selection.hi() > p.start {
					a.fill(rect.x, rect.y, rect.w, rect.h, a.selection.opacity(90))
				}
				continue
			}
			baseline := rect.y + p.h - a.extensionPx(7)
			fg := a.fg
			if b.kind == "quote" {
				fg = a.dim
			}
			if l.compact != nil {
				baseline = rect.y + l.compact.baseline
				fg = a.hoverColor(p.style, p.link != 0)
				if p.style&markup.InlineCode != 0 {
					a.fill(rect.x, rect.y+2, rect.w, rect.h-4, a.teal.opacity(22))
				}
			} else if p.style&markup.InlineCode != 0 {
				a.rounded(box{rect.x - 5, rect.y + 2, rect.w + 10, rect.h - 4}, 5, a.bg.mix(a.fg, 15))
			}
			if !selection.empty() && selection.lo() < p.start+len(p.text) && selection.hi() > p.start {
				start := max(0, selection.lo()-p.start)
				end := min(len(p.text), selection.hi()-p.start)
				left, right := a.width(p.font, p.text[:start]), a.width(p.font, p.text[:end])
				a.fill(rect.x+left, rect.y, right-left, rect.h, a.selection)
			}
			if p.link != 0 {
				fg = a.blue
				if hot == p.link {
					fg = a.blue.mix(a.fg, 30)
				}
				a.fill(rect.x, baseline+3, p.w, 1, fg)
			}
			if l.compact == nil && p.style&markup.InlineCode != 0 {
				fg = a.teal
			}
			if len(p.tokens) == 0 {
				a.label(p.font, rect.x, baseline, p.text, fg)
				if l.compact != nil && (b.header || p.style&markup.Strong != 0) {
					a.label(p.font, rect.x+1, baseline, p.text, fg.opacity(145))
				}
			} else {
				at, pen := 0, 0
				for _, token := range p.tokens {
					pen = a.labelFrom(p.font, rect.x, pen, a.drawY(baseline), p.text[at:token.end], token.color)
					at = token.end
				}
			}
			if p.style&markup.Strike != 0 {
				a.fill(rect.x, baseline-a.extensionPx(5), p.w, 1, fg)
			}
		}
	}
}

// Use the same pieces as the painter, including the separately wrapped
// columns of a table. Only a hit inside a piece can activate its link.
func (a *app) markdownHit(l *markdownLayout, x, y int) (int, string) {
	i := l.blockAt(y)
	if i == len(l.blocks) {
		return l.end(), ""
	}
	b := &l.blocks[i]
	y -= b.y
	if y < 0 {
		return b.start, ""
	}
	at, nearest := b.start, -1
	for _, p := range b.visible(y, y+1) {
		if y < p.y || y >= p.y+p.h {
			continue
		}
		if x >= p.x && x < p.x+p.w {
			url := ""
			if p.link != 0 {
				url = l.links[p.link-1].url
			}
			if p.image != nil && p.image.ready {
				if x >= p.x+p.w/2 {
					return p.start + len(p.text), url
				}
				return p.start, url
			}
			if x == p.x {
				return p.start, url
			}
			return p.start + a.labelHit(p.font, p.text, x-p.x), url
		}
		distance := max(p.x-x, x-p.x-p.w)
		if nearest < 0 || distance < nearest {
			nearest, at = distance, p.start
			if x >= p.x+p.w {
				at += len(p.text)
			}
		}
	}
	if nearest < 0 && y >= b.h/2 {
		return b.end(), ""
	}
	return at, ""
}

func (b *markdownBlock) end() int {
	if len(b.pieces) == 0 {
		return b.start
	}
	last := b.pieces[len(b.pieces)-1]
	return last.start + len(last.text)
}

func (l *markdownLayout) end() int {
	if len(l.blocks) == 0 {
		return 0
	}
	return l.blocks[len(l.blocks)-1].end()
}

func (l *markdownLayout) textY(at int) int {
	i := sort.Search(len(l.blocks), func(i int) bool { return l.blocks[i].end() >= at })
	if i == len(l.blocks) {
		return l.height
	}
	b := &l.blocks[i]
	j := sort.Search(len(b.pieces), func(j int) bool { return b.pieces[j].start > at })
	if j == 0 {
		return b.y
	}
	return b.y + b.pieces[j-1].y
}
