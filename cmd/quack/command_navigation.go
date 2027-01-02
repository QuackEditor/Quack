package main

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

func (a *app) fileLocation() string {
	d := a.doc()
	if d.binary() {
		return fmt.Sprintf("%s:0x%X", a.activeName(), d.hexOffset())
	}
	x, y := d.root.xy(d.main().Head, d.indent.size())
	return fmt.Sprintf("%s:%d:%d", a.activeName(), y+1, x+1)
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
	} else if v, d := a.results[i], a.doc(); d != nil && a.activeName() == v.path && d.main() == v.selection(a.search.text) {
		i = (i + step + n) % n
	}
	for count := 0; count < n; count++ {
		if !a.results[i].group {
			a.jump(i)
			a.revealRow(a.sidebarList(), i, 1)
			return
		}
		i = (i + step + n) % n
	}
}

func (a *app) stepChange(reverse bool) {
	if a.revision != nil {
		a.stepRevision(reverse)
		return
	}
	if a.comparison != nil {
		a.stepDifference(reverse)
		return
	}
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
const bracketPairs = "()[]{}"

func (t *tree) bracketStart(ctx context.Context, at int, inside bool, buf []byte) (int, int) {
	for _, p := range []int{at, at - 1} {
		if i := strings.IndexByte(bracketPairs, t.at(p)); i >= 0 {
			return p, i
		}
	}
	if inside {
		// Walk past complete nested pairs to the nearest enclosing opener.
		depth := 0
		for at > 0 && ctx.Err() == nil {
			lo := max(0, at-len(buf))
			if readWindow(t, lo, buf[:at-lo]) != nil {
				break
			}
			for at > lo {
				at--
				if i := strings.IndexByte(bracketPairs, buf[at-lo]); i >= 0 {
					if i%2 == 1 {
						depth++
					} else if depth > 0 {
						depth--
					} else {
						return at, i
					}
				}
			}
		}
	}
	return -1, -1
}

func (t *tree) bracketEnd(ctx context.Context, at, i int, buf []byte) int {
	scan := newBracketScan(i)
	for p := at + scan.step; p >= 0 && p < t.len() && ctx.Err() == nil; {
		lo, hi := scan.window(p, t.len(), len(buf))
		if readWindow(t, lo, buf[:hi-lo]) != nil {
			return -1
		}
		if hit := scan.next(buf[:hi-lo]); hit >= 0 {
			return lo + hit
		}
		p += scan.step * (hi - lo)
	}
	return -1
}

func (a *app) jumpBracket(inside bool) {
	d := a.doc()
	root, cs := d.root, slices.Clone(d.carets)
	a.scanFile(root.len(), func(ctx context.Context) func() {
		buf := make([]byte, min(32<<10, root.len()))
		for i, c := range cs {
			from, pair := root.bracketStart(ctx, c.Head, inside, buf)
			if pair < 0 {
				continue
			}
			at := root.bracketEnd(ctx, from, pair, buf)
			if at < 0 {
				continue
			}
			if inside {
				cs[i] = cursor{min(from, at) + 1, max(from, at)}
			} else {
				cs[i] = point(at)
			}
		}
		return func() {
			defer a.remember(a.location())
			d.rememberSelection()
			d.carets = cs
			a.reveal()
		}
	})
}
