package main

import "math"

// A fine mask for scorch marks and torn edges. Each 10x10 block is also
// one node in the support graph. A strip cut free falls in one burst.
const tileSize = 10

type fracture struct {
	mask             []byte
	cols, rows, lost int
	cell             float64
	missing          []int
	anchored         []bool
	queue            []int
	dirty            bool
}

func (m *fracture) init(w, h float64) {
	m.cell = max(2, max(w, h)/850)
	m.cols, m.rows = int(math.Ceil(w/(tileSize*m.cell))), int(math.Ceil(h/(tileSize*m.cell)))
	n := m.cols * m.rows
	m.mask = make([]byte, n*tileSize*tileSize)
	m.missing = make([]int, n)
	m.anchored = make([]bool, n)
	m.queue = make([]int, 0, n)
}

func (m *fracture) reset() {
	clear(m.mask)
	clear(m.missing)
	m.lost, m.dirty = 0, true
}

func (m *fracture) mark(x, y int, amount byte) {
	i := y*m.cols*tileSize + x
	if m.mask[i] >= amount {
		return
	}
	m.mask[i], m.dirty = amount, true
	if amount == 255 {
		m.lost++
		m.missing[y/tileSize*m.cols+x/tileSize]++
	}
}

func (m *fracture) rect(p, size vec2) box {
	x, y := max(0, int(p.x/m.cell)), max(0, int(p.y/m.cell))
	right, bottom := min(m.cols*tileSize, int(math.Ceil((p.x+size.x)/m.cell))), min(m.rows*tileSize, int(math.Ceil((p.y+size.y)/m.cell)))
	return box{x, y, max(0, right-x), max(0, bottom-y)}
}

func (m *fracture) remove(b box) {
	for y := b.y; y < b.y+b.h; y++ {
		for x := b.x; x < b.x+b.w; x++ {
			m.mark(x, y, 255)
		}
	}
}

// Flood from all four edges. A mostly empty block can't carry its neighbors.
func (m *fracture) support() {
	clear(m.anchored)
	m.queue = m.queue[:0]
	visit := func(i int) {
		if !m.anchored[i] && m.missing[i] < 55 {
			m.anchored[i] = true
			m.queue = append(m.queue, i)
		}
	}
	for i := range m.cols {
		visit(i)
		visit(len(m.missing) - 1 - i)
	}
	for y := range m.rows {
		visit(y * m.cols)
		visit((y+1)*m.cols - 1)
	}
	for k := 0; k < len(m.queue); k++ {
		i := m.queue[k]
		if i >= m.cols {
			visit(i - m.cols)
		}
		if i+m.cols < len(m.missing) {
			visit(i + m.cols)
		}
		if i%m.cols > 0 {
			visit(i - 1)
		}
		if i%m.cols < m.cols-1 {
			visit(i + 1)
		}
	}
}

// Preserve the ragged cut along supported edges, but clear the last
// floating slivers when a shot disconnects them.
func (m *fracture) nextToSupport(i int) bool {
	return i >= m.cols && m.anchored[i-m.cols] ||
		i+m.cols < len(m.anchored) && m.anchored[i+m.cols] ||
		i%m.cols > 0 && m.anchored[i-1] ||
		i%m.cols < m.cols-1 && m.anchored[i+1]
}

type attackPanel struct {
	area        box
	tab, broken bool
}

func (g *attack) panel(b box, tab bool) {
	r := g.damage.rect(vec2{float64(b.x), float64(b.y)}.mul(1/g.scale), vec2{float64(b.w), float64(b.h)}.mul(1/g.scale))
	if r.w*r.h > 0 {
		g.panels = append(g.panels, attackPanel{area: r, tab: tab})
	}
}

func (g *attack) breakSurface(p vec2, r float64) {
	m := &g.damage
	for i := range g.panels {
		panel := &g.panels[i]
		b := panel.area
		if panel.broken || !b.has(int(p.x/m.cell), int(p.y/m.cell)) {
			continue
		}
		if !panel.tab {
			// A tab pops off its rail. A sidebar section takes a few hits.
			holes := 0
			for y := b.y; y < b.y+b.h; y++ {
				for _, d := range m.mask[y*m.cols*tileSize+b.x:][:b.w] {
					if d == 255 {
						holes++
					}
				}
			}
			if holes*3 < b.w*b.h {
				continue
			}
		}
		panel.broken = true
		g.detach(b)
	}
	// Throw the actual painted letters and icons clear before opening the hole.
	count := 0
	for _, q := range g.glyphs {
		size := vec2{float64(q.w), float64(q.h)}.mul(1 / g.scale)
		at := vec2{float64(q.x), float64(q.y)}.mul(1 / g.scale).add(size.mul(.5))
		if at.x >= g.w || at.y >= g.h || math.Abs(at.y-p.y) > r || at.sub(p).length() > r {
			continue
		}
		if m.mask[int(at.y/m.cell)*m.cols*tileSize+int(at.x/m.cell)] == 255 {
			continue
		}
		g.shard(at, size, 15)
		count++
		if count >= 32 {
			break
		}
	}
	// An irregular lip, then hot metal, soot and hairline fractures.
	s := vec2{r * 1.6, r * 1.6}
	b := m.rect(p.sub(s), s.mul(2))
	phase := g.random(0, 6.28)
	for y := b.y; y < b.y+b.h; y++ {
		for x := b.x; x < b.x+b.w; x++ {
			dx, dy := (float64(x)+.5)*m.cell-p.x, (float64(y)+.5)*m.cell-p.y
			d := math.Hypot(dx, dy)/r + .065*math.Sin(dx*.38+phase)*math.Sin(dy*.31) + g.random(-.08, .08)
			switch {
			case d < .94:
				m.mark(x, y, 255)
			case d < 1.04:
				m.mark(x, y, byte(g.random(176, 231)))
			case d < 1.43:
				m.mark(x, y, byte((1.43-d)*337))
			}
		}
	}
	for i := range 7 {
		a := phase + float64(i)*.9 + g.random(-.25, .25)
		tip := p.add(polar(a, r*.96))
		for j := range g.rng.IntN(21) + 7 {
			tip = tip.add(polar(a+g.random(-.48, .48), m.cell))
			x, y := int(tip.x/m.cell), int(tip.y/m.cell)
			if x < 0 || y < 0 || x >= m.cols*tileSize || y >= m.rows*tileSize {
				break
			}
			m.mark(x, y, byte(146-j*4))
		}
	}
	m.support()
	for i, fixed := range m.anchored {
		if fixed || m.missing[i] == tileSize*tileSize {
			continue
		}
		b := box{i % m.cols * tileSize, i / m.cols * tileSize, tileSize, tileSize}
		if m.missing[i] < 55 {
			g.detach(b)
		} else if !m.nextToSupport(i) {
			m.remove(b)
		}
	}
}

func (g *attack) detach(b box) {
	m := &g.damage
	at := vec2{float64(b.x) + float64(b.w)*.5, float64(b.y) + float64(b.h)*.5}.mul(m.cell)
	size := vec2{float64(b.w), float64(b.h)}.mul(m.cell)
	g.shard(at, size, 4)
	m.remove(b)
}

func (g *attack) demolish() {
	m := &g.damage
	for y := 0; y < m.rows; y += 2 {
		for x := 0; x < m.cols; x += 2 {
			if m.missing[y*m.cols+x] < 75 {
				g.detach(box{x * tileSize, y * tileSize, min(2, m.cols-x) * tileSize, min(2, m.rows-y) * tileSize})
			}
		}
	}
	m.remove(box{0, 0, m.cols * tileSize, m.rows * tileSize})
}
