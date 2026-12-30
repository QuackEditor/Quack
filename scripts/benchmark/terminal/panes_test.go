//go:build linux && ghostbench

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
	gh "go.mitchellh.com/libghostty"
)

const paneRows = 30

type benchPane interface {
	resize(int)
	frame()
	check(*testing.T, int)
	anchor(int)
	top() string
	close()
}

func must[T any](v T, err error) T { checkErr(err); return v }
func checkErr(err error) {
	if err != nil {
		panic(err)
	}
}

type ghostPane struct {
	term  *gh.Terminal
	state *gh.RenderState
	iter  *gh.RenderStateRowIterator
}

func (g *ghostPane) resize(w int) { checkErr(g.term.Resize(uint16(w), paneRows, 8, 16)) }
func (g *ghostPane) frame() {
	checkErr(g.state.Update(g.term))
	checkErr(g.state.RowIterator(g.iter))
	for g.iter.Next() {
		cells := must(g.iter.CellsRaw())
		for i := 0; i < cells.Len(); i++ {
			paneSink += cells.Cell(i).PackedValue()
		}
	}
	checkErr(g.state.Clean())
}
func (g *ghostPane) anchor(row int) { checkErr(g.term.ScrollViewportRow(uint(row))) }
func (g *ghostPane) top() string {
	g.frame()
	checkErr(g.state.RowIterator(g.iter))
	if !g.iter.Next() {
		return ""
	}
	cells := must(gh.NewRenderStateRowCells())
	defer cells.Close()
	return string(must(g.iter.AppendText(nil, cells)))
}
func (g *ghostPane) close() { g.iter.Close(); g.state.Close(); g.term.Close() }
func (g *ghostPane) check(t *testing.T, n int) {
	checkRows(t, n, int(must(g.term.ScrollbackRows())), int(must(g.term.CursorY())))
}

// Block the live parser at the next read after consuming the fixture,
// just as it would wait on the PTY while the user moves the divider.
type idlePTY struct {
	data        []byte
	ready, stop chan struct{}
}

func (p *idlePTY) Read(buf []byte) (int, error) {
	if len(p.data) == 0 {
		close(p.ready)
		<-p.stop
		return 0, io.EOF
	}
	n := copy(buf, p.data[:min(len(p.data), 4096)])
	p.data = p.data[n:]
	return n, nil
}
func (p *idlePTY) Write(buf []byte) (int, error) { return len(buf), nil }
func (p *idlePTY) Resize(int, int) error         { return nil }
func (p *idlePTY) Close() error                  { close(p.stop); return nil }

type quackPane struct{ e *emulator }

func (q *quackPane) resize(w int) { checkErr(q.e.Resize(w, paneRows)) }
func (q *quackPane) frame() {
	f := q.e.frame()
	for _, line := range f.Lines {
		for _, r := range line.Runs {
			paneSink += uint64(len(r.Text)) + uint64(r.FG)
		}
	}
}
func (q *quackPane) anchor(row int) {
	q.e.input(tb.Request{Op: "view", Offset: q.e.frame().History - row})
}
func (q *quackPane) top() string {
	q.frame()
	var line strings.Builder
	for _, r := range q.e.previous[tb.Overscan] {
		line.WriteString(r.Text)
	}
	return line.String()
}
func (q *quackPane) close() { checkErr(q.e.Close()); <-q.e.Done() }
func (q *quackPane) check(t *testing.T, n int) {
	f := q.e.frame()
	checkRows(t, n, f.History, f.Y)
}

func checkRows(t *testing.T, n, history, y int) {
	t.Helper()
	if history+y != n {
		t.Fatalf("expected %d rows before prompt, got %d history + %d live", n, history, y)
	}
}

var paneSink uint64

func openBenchPane(backend string, w, n int, data []byte) benchPane {
	// Enough physical rows to keep all data at the narrowest width.
	capacity := max(10000, n*2+100)
	if backend == "ghostty" {
		term := must(gh.NewTerminal(gh.WithSize(uint16(w), paneRows), gh.WithMaxScrollbackLines(uint(capacity)), gh.WithMaxScrollbackBytes(256<<20)))
		g := &ghostPane{term, must(gh.NewRenderState()), must(gh.NewRenderStateRowIterator())}
		for len(data) > 0 {
			k := min(4096, len(data))
			term.VTWrite(data[:k])
			data = data[k:]
		}
		return g
	}
	// Wait for input to drain before measuring synchronous grid changes.
	p := &idlePTY{data, make(chan struct{}), make(chan struct{})}
	e := newEngine(p, w, paneRows, capacity, make(chan struct{}, 1), make(chan string, 1))
	<-p.ready
	return &quackPane{e}
}

func usage() (int64, int64) {
	var u syscall.Rusage
	checkErr(syscall.Getrusage(syscall.RUSAGE_SELF, &u))
	return u.Utime.Nano() + u.Stime.Nano(), u.Maxrss
}
func resident() float64 {
	data := must(os.ReadFile("/proc/self/smaps_rollup"))
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "Rss:") {
			return float64(must(strconv.Atoi(strings.Fields(line)[1]))) / 1024
		}
	}
	panic("missing RSS")
}

func TestPaneBench(t *testing.T) {
	backend := os.Getenv("ENGINE")
	if backend != "termemu" && backend != "ghostty" {
		t.Fatal("set ENGINE=termemu or ghostty")
	}
	count := must(strconv.Atoi(os.Getenv("PANES")))
	n := must(strconv.Atoi(os.Getenv("LINES")))
	if count < 1 || n < 100 {
		t.Fatal("need at least one pane and 100 lines")
	}
	// Eight alternating foreground spans, 80 printable cells per line.
	var buf bytes.Buffer
	for i := range n {
		fmt.Fprintf(&buf, "\x1b[32m%09d:\x1b[33mabcdefghij", i)
		buf.WriteString(strings.Repeat("\x1b[32mabcdefghij\x1b[33mabcdefghij", 3) + "\x1b[0m\r\n")
	}
	buf.WriteString("$ ")
	data := buf.Bytes()
	panes := make([]benchPane, count)
	measure := func(name string, steps int, fn func(int)) {
		timings := make([]float64, steps)
		cpu, _ := usage()
		for i := range steps {
			start := time.Now()
			fn(i)
			timings[i] = float64(time.Since(start)) / 1e6
		}
		end, peak := usage()
		slices.Sort(timings)
		debug.FreeOSMemory()
		checkErr(json.NewEncoder(os.Stdout).Encode(map[string]any{
			"engine": backend, "panes": count, "lines": n, "phase": name, "steps": steps,
			"cpu_ms": float64(end-cpu) / 1e6 / float64(steps), "p50_ms": timings[(steps-1)/2], "p95_ms": timings[(steps*95-1)/100],
			"peak_mib": float64(peak) / 1024, "rss_mib": resident(),
		}))
	}
	measure("fill", 1, func(_ int) {
		for i := range panes {
			panes[i] = openBenchPane(backend, 100, n, data)
			panes[i].frame()
		}
	})
	verify := func() {
		for _, p := range panes {
			p.check(t, n)
		}
	}
	verify()
	// Change only the two panes bordering a dragged divider.
	measure("drag", 36, func(i int) {
		delta := 5 * min(i%18+1, 17-i%18)
		for j := range min(2, count) {
			panes[j].resize(100 + (2*j-1)*delta)
			panes[j].frame()
		}
	})
	verify()
	measure("all", 12, func(i int) {
		for _, p := range panes {
			p.resize(55 + 45*(i%2))
			p.frame()
		}
	})
	verify()
	measure("split", 12, func(i int) {
		p := panes[i%count]
		p.resize(50)
		p.frame()
		child := openBenchPane(backend, 50, 0, []byte("$ "))
		child.frame()
		child.close()
		p.resize(100)
		p.frame()
	})
	verify()
	// Check a logical history anchor outside the timed regions.
	p := panes[0]
	p.anchor(n / 2)
	want := fmt.Sprintf("%09d:", n/2)
	if !strings.HasPrefix(p.top(), want) {
		t.Fatal("failed to position scrollback")
	}
	stable := true
	for _, width := range []int{55, 100, 55, 100} {
		p.resize(width)
		line := p.top()
		stable = stable && strings.HasPrefix(line, want)
		p.check(t, n*((80+width-1)/width))
	}
	checkErr(json.NewEncoder(os.Stdout).Encode(map[string]any{"phase": "anchor", "engine": backend, "panes": count, "lines": n, "stable": stable}))
	for _, p := range panes {
		p.close()
	}
	runtime.KeepAlive(data)
}
