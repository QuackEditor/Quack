//go:build linux

// Run one workload in a fresh process. Peak RSS includes the harness.
// Feed the same read boundaries to both parsers, without sleeps or a PTY.
package main

import (
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"syscall"
	"time"

	xt "github.com/eugenioenko/xterm-go"
	te "github.com/ricochet1k/termemu"
)

const cols, rows = 100, 30

type damage struct {
	te.EmptyFrontend
	dirty   [rows]bool
	scanned int
}

func (d *damage) RegionChanged(_ te.LockedView, r te.Region, _ te.ChangeReason) {
	for y := max(0, r.Y); y < min(rows, r.Y2); y++ {
		d.dirty[y] = true
	}
}
func (d *damage) visit(y int, full bool) bool {
	if !full && !d.dirty[y] {
		return false
	}
	d.scanned++
	d.dirty[y] = false
	return true
}

type feed struct {
	start     chan struct{}
	chunks    [][]byte
	repeat, i int
	rest      []byte
	snapshot  func()
}

func (f *feed) Read(p []byte) (int, error) {
	if f.start != nil {
		<-f.start
		f.start = nil
	}
	if len(f.rest) == 0 {
		if f.i != 0 && f.snapshot != nil {
			f.snapshot()
		}
		if f.i == len(f.chunks)*f.repeat {
			return 0, io.EOF
		}
		f.rest = f.chunks[f.i%len(f.chunks)]
		f.i++
	}
	n := copy(p, f.rest)
	f.rest = f.rest[n:]
	return n, nil
}

func capture(filename string) [][]byte {
	b, err := os.ReadFile(filename)
	if err != nil {
		panic(err)
	}
	var chunks [][]byte
	for len(b) > 0 {
		if len(b) < 4 {
			panic("short frame")
		}
		n := int(binary.LittleEndian.Uint32(b))
		b = b[4:]
		if n <= 0 || n > len(b) {
			panic("invalid frame length")
		}
		chunks = append(chunks, b[:n])
		b = b[n:]
	}
	if len(chunks) == 0 {
		panic("empty recording")
	}
	return chunks
}

func cpu() (float64, int64) {
	var r syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
		panic(err)
	}
	return float64(r.Utime.Nano()+r.Stime.Nano()) / 1e6, r.Maxrss
}

func main() {
	if len(os.Args) < 3 {
		panic("engine and workload required")
	}
	engine, work := os.Args[1], os.Args[2]
	if work == "resize" {
		resize(engine, os.Args[3])
		return
	}
	f := &feed{start: make(chan struct{}), repeat: 1}
	history := 10000
	switch work {
	case "codex", "viewport", "damage":
		f.chunks = capture(os.Args[3])
		f.repeat = 100
	case "redraw":
		f.repeat = 1
		for i := range 1000 {
			var buf strings.Builder
			buf.WriteString("\x1b[H")
			for y := range rows {
				fmt.Fprintf(&buf, "\x1b[%d;1H\x1b[3%dm%04d\x1b[0m%s\x1b[K", y+1, i%7+1, i, strings.Repeat("x", 76))
			}
			f.chunks = append(f.chunks, []byte(buf.String()))
		}
	case "one", "eight":
		history = 100000
		line := "\x1b[34m" + strings.Repeat("x", 80) + "\x1b[0m\r\n"
		if work == "eight" {
			line = strings.Repeat("\x1b[34m1234567890\x1b[32mabcdefghij", 4) + "\x1b[0m\r\n"
		}
		// Retain exactly 100k lines after filling the live screen.
		chunk := []byte(strings.Repeat(line, 32))
		for n := 100000 + rows - 1; n > 0; n -= 32 {
			f.chunks = append(f.chunks, chunk[:len(line)*min(n, 32)])
		}
	default:
		panic(work)
	}
	var count func() int
	var run func()
	var checksum uint64
	start := f.start
	d := &damage{}
	switch engine {
	case "termemu":
		var front te.Frontend = &te.EmptyFrontend{}
		if work == "damage" {
			front = d
		}
		e := te.NewWithMode(front, te.NewNoPTYBackend(f, io.Discard), te.TextReadModeGrapheme, te.WithScrollback(history))
		if err := e.Resize(cols, rows); err != nil {
			panic(err)
		}
		count = e.Scrollback().Len
		if work == "viewport" || work == "damage" {
			f.snapshot = func() {
				e.View(func(v te.LockedView) {
					for y := range rows {
						if !d.visit(y, work == "viewport") {
							continue
						}
						for _, s := range v.StyledLine(0, cols, y).Spans {
							fg, _ := s.Style.GetColor(te.ComponentFG)
							bg, _ := s.Style.GetColor(te.ComponentBG)
							checksum += uint64(fg.Index() + bg.Index() + s.Width + len(s.Text))
						}
					}
				})
			}
		}
		run = func() {
			close(start)
			<-e.Done()
			if err := e.Err(); err != nil {
				panic(err)
			}
		}
	case "xterm-go":
		e := xt.New(xt.WithCols(cols), xt.WithRows(rows), xt.WithScrollback(history))
		count = func() int { return e.Buffer().YBase }
		if work == "damage" {
			e.OnRender(func(r xt.RowRange) {
				for y := max(0, r.Start); y <= min(rows-1, r.End); y++ {
					d.dirty[y] = true
				}
			})
		}
		if work == "viewport" || work == "damage" {
			f.snapshot = func() {
				b := e.Buffer()
				for y := range rows {
					if !d.visit(y, work == "viewport") {
						continue
					}
					line := b.Lines.Get(b.YBase + y)
					for x := range cols {
						checksum += uint64(line.GetCodePoint(x)) + uint64(line.GetFg(x)) + uint64(line.GetBg(x)) + uint64(line.GetWidth(x))
					}
				}
			}
		}
		run = func() {
			close(start)
			if _, err := io.CopyBuffer(e, f, make([]byte, 4096)); err != nil {
				panic(err)
			}
		}
	default:
		panic(engine)
	}
	var a, b runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&a)
	before, _ := cpu()
	t := time.Now()
	run()
	wall := time.Since(t)
	after, peak := cpu()
	runtime.GC()
	runtime.ReadMemStats(&b)
	n := count()
	if history == 100000 && n != history {
		panic(fmt.Sprintf("only %d rows", n))
	}
	repeat := float64(f.repeat)
	json.NewEncoder(os.Stdout).Encode(map[string]any{
		"engine": engine, "work": work, "repeat": f.repeat, "chunks": len(f.chunks), "rows": n,
		"wall_ms": float64(wall) / 1e6 / repeat, "cpu_ms": (after - before) / repeat, "peak_MiB": float64(peak) / 1024,
		"heap_MiB": float64(b.HeapAlloc) / 1048576, "heap_before_MiB": float64(a.HeapAlloc) / 1048576,
		"alloc_KiB": float64(b.TotalAlloc-a.TotalAlloc) / 1024 / repeat, "mallocs": float64(b.Mallocs-a.Mallocs) / repeat,
		"scanned": float64(d.scanned) / repeat, "checksum": checksum,
	})
	runtime.KeepAlive(f)
	runtime.KeepAlive(run)
}
