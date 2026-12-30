//go:build linux

package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"

	xt "github.com/eugenioenko/xterm-go"
	te "github.com/ricochet1k/termemu"
)

func numbered(i int) string {
	return fmt.Sprintf("%09d:", i) + strings.Repeat("abcdefghij", 7)
}
func colored(i int) []byte {
	var b strings.Builder
	s := numbered(i)
	for j := range 8 {
		fmt.Fprintf(&b, "\x1b[3%dm%s", 2+j%2, s[j*10:j*10+10])
	}
	b.WriteString("\x1b[0m\r\n")
	return []byte(b.String())
}

type sample struct {
	Engine                                                                string
	N, Cols, Round                                                        int
	ResizeMS, ViewMS, AllMS, CPUms, ViewCPUms, AllocMiB, PeakMiB, HeapMiB float64
	DefaultTop, AnchoredTop                                               string
	Continuation                                                          string
	Verified                                                              int
}

func resize(engine, arg string) {
	n, err := strconv.Atoi(arg)
	if err != nil || n < 100 || n > 100000 {
		panic("line count must be 100..100000")
	}
	target := n / 2
	var x *xt.Terminal
	var mark, continuation *xt.Marker
	var t te.Terminal
	var base, id te.ScrollID
	// Reserve enough room for two physical rows per original line.
	if engine == "xterm-go" {
		x = xt.New(xt.WithCols(cols), xt.WithRows(rows), xt.WithScrollback(2*n+rows))
		for i := range n {
			x.Write(colored(i))
		}
		x.WriteString(strings.Repeat("\r\n", rows-1))
		if x.Buffer().YBase != n {
			panic(x.Buffer().YBase)
		}
		x.ScrollToLine(target)
		mark = x.RegisterMarker(target - x.Buffer().YBase - x.CursorY())
	} else if engine == "termemu" {
		r, p := io.Pipe()
		t = te.NewWithMode(&te.EmptyFrontend{}, te.NewNoPTYBackend(r, io.Discard), te.TextReadModeGrapheme, te.WithScrollback(2*n+rows))
		if err := t.Resize(cols, rows); err != nil {
			panic(err)
		}
		for i := range n {
			if _, err := p.Write(colored(i)); err != nil {
				panic(err)
			}
		}
		io.WriteString(p, strings.Repeat("\r\n", rows-1))
		p.Close()
		<-t.Done()
		if t.Err() != nil {
			panic(t.Err())
		}
		var end te.ScrollID
		base, end = t.Scrollback().Range()
		if int(end-base) != n {
			panic(end - base)
		}
		id = base + te.ScrollID(target)
	} else {
		panic(engine)
	}
	for round := range 3 {
		for _, w := range []int{55, 100} {
			out := sample{Engine: engine, N: n, Cols: w, Round: round + 1}
			runtime.GC()
			var a, b runtime.MemStats
			runtime.ReadMemStats(&a)
			startCPU, _ := cpu()
			start := time.Now()
			if x != nil {
				x.Resize(w, rows)
			} else if err := t.Resize(w, rows); err != nil {
				panic(err)
			}
			out.ResizeMS = float64(time.Since(start)) / 1e6
			per := (80 + w - 1) / w
			// Each engine's native viewport API, with the original anchor.
			if x != nil {
				buf := x.Buffer()
				if continuation == nil {
					continuation = x.RegisterMarker(target*per + 1 - buf.YBase - x.CursorY())
				}
				if continuation.IsDisposed {
					out.Continuation = "disposed"
				} else {
					out.Continuation = fmt.Sprintf("%d", continuation.Line)
				}
				out.DefaultTop = buf.TranslateBufferLineToString(buf.YDisp, true, 0, w)
				if !mark.IsDisposed && mark.Line >= 0 && mark.Line < buf.Lines.Length() {
					out.AnchoredTop = buf.TranslateBufferLineToString(mark.Line, true, 0, w)
				}
				for y := range rows {
					line := buf.Lines.Get(target*per + y)
					for j := range w {
						out.Verified += int(line.GetCodePoint(j)) + int(line.GetFg(j)&255)
					}
				}
			} else {
				out.DefaultTop = "host-managed"
				t.View(func(v te.LockedView) {
					for y := 0; y < rows; y += per {
						group := v.Scrollback().LogicalLine(id + te.ScrollID(y/per))
						if y == 0 {
							out.AnchoredTop = group[0].PlainTextString()
							// Preserve cell 55 independently of which screen row contains it.
							column := 55
							for j, line := range group {
								if column < line.Width {
									if line.PlainTextString()[column] != numbered(target)[55] {
										panic("source cell lost")
									}
									out.Continuation = fmt.Sprintf("part %d, col %d", j, column)
									break
								}
								column -= line.Width
							}
							if out.Continuation == "" {
								panic("continuation missing")
							}
						}
						for _, r := range group {
							for _, s := range r.Spans {
								out.Verified += s.Width
							}
						}
					}
				})
			}
			out.ViewMS = float64(time.Since(start)) / 1e6
			viewCPU, _ := cpu()
			out.ViewCPUms = viewCPU - startCPU
			// Force all of termemu's lazy reflow. xterm-go has already done the
			// equivalent work in Resize. Count actual output rows.
			if t != nil {
				t.View(func(v te.LockedView) {
					for i := range n {
						group := v.Scrollback().LogicalLine(base + te.ScrollID(i))
						if len(group) != per {
							panic(fmt.Sprintf("row %d: %d parts", i, len(group)))
						}
					}
				})
			} else if x.Buffer().YBase != n*per {
				panic(fmt.Sprintf("got %d rows, expected %d", x.Buffer().YBase, n*per))
			}
			out.AllMS = float64(time.Since(start)) / 1e6
			endCPU, peak := cpu()
			out.CPUms = endCPU - startCPU
			out.PeakMiB = float64(peak) / 1024
			runtime.ReadMemStats(&b)
			out.AllocMiB = float64(b.TotalAlloc-a.TotalAlloc) / 1048576
			runtime.GC()
			runtime.ReadMemStats(&b)
			out.HeapMiB = float64(b.HeapAlloc) / 1048576
			// Validate outside timing. Several checks cross a color run at col 55.
			if !strings.HasPrefix(out.AnchoredTop, numbered(target)[:10]) {
				panic("anchor lost")
			}
			out.Verified = 0
			for _, i := range []int{0, 1, target - 1, target, target + 1, n - 1} {
				var text strings.Builder
				var colors []int
				if x != nil {
					for part := range per {
						l := x.Buffer().Lines.Get(i*per + part)
						for j := range l.GetTrimmedLength() {
							text.WriteRune(rune(l.GetCodePoint(j)))
							colors = append(colors, int(l.GetFg(j)&255))
						}
					}
				} else {
					for _, r := range t.Scrollback().LogicalLine(base + te.ScrollID(i)) {
						for _, sp := range r.Spans {
							text.WriteString(sp.Text)
							c, _ := sp.Style.GetColor(te.ComponentFG)
							for range sp.Width {
								colors = append(colors, c.Index())
							}
						}
					}
				}
				if text.String() != numbered(i) || len(colors) != 80 {
					panic(fmt.Sprintf("line %d %q len=%d", i, text.String(), len(colors)))
				}
				for j, c := range colors {
					if c != 2+(j/10)%2 {
						panic(fmt.Sprintf("color %d at %d:%d", c, i, j))
					}
				}
				out.Verified++
			}
			json.NewEncoder(os.Stdout).Encode(out)
		}
	}
}
