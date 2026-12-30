package main

import (
	"testing"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func TestTerminalColumnsStayAlignedDuringResize(t *testing.T) {
	a := problemsApp(t)
	a.term = &terminalPanel{}
	p := &termPane{rows: 4, lines: make([][]tb.Run, tb.Overscan+1)}
	for col := range 16 {
		p.lines[tb.Overscan] = append(p.lines[tb.Overscan], tb.Run{X: col, Width: 1, BG: uint32(0x123457 + col)})
	}
	for _, dpi := range []scale{1, 1.25, 1.5, 1.75} {
		a.scale = dpi
		for i := range 81 {
			left := 200 + min(i, 80-i)
			p.area = box{left, 200, 800 - left, 4 * a.lh}
			p.cols = (p.area.w - 14 - scrollW) / a.cw
			a.list = nil
			a.drawTerminalPane(p)
			seen := 0
			for _, q := range a.list {
				col := int(q.color) - 0x123456
				if col < 0 || col >= 16 {
					continue
				}
				x := a.px(col * a.cw)
				w := a.px((col+1)*a.cw) - x
				if int(q.x)-a.px(left+7) != x || int(q.w) != w {
					t.Fatalf("scale %v left %d col %d: relative x %d width %d, want %d and %d", dpi, left, col, int(q.x)-a.px(left+7), q.w, x, w)
				}
				seen++
			}
			if seen != 16 || a.shiftX != (scrollShift{}) {
				t.Fatalf("painted %d columns, remaining shift %v", seen, a.shiftX)
			}
		}
	}
}
