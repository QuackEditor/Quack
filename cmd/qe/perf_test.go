package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"
)

// Opt-in only. Exercise the same OpenGL window, click, search and scrolling
// paths as the editor. The directory is a disposable benchmark fixture.
func TestGPU(t *testing.T) {
	root := os.Getenv("QE_BENCH")
	if root == "" {
		t.Skip("set QE_BENCH to a benchmark fixture directory")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	start := time.Now()
	s, e := openSession(root)
	if e != nil {
		t.Fatal(e)
	}
	defer s.close()
	a, e := newApp(s, filepath.Join("src", "00000.ts"), false, true)
	if e != nil {
		t.Fatal(e)
	}
	win := a.win
	defer win.close()
	a.render()
	t.Logf("first frame %v, %s, %dx%d @%.2fx", time.Since(start), win.renderer, win.pixelW, win.pixelH, win.pixelScale)
	for j := 0; j < 10; j++ {
		a.render()
	}
	rss := func() string {
		b, _ := os.ReadFile("/proc/self/status")
		for _, line := range strings.Split(string(b), "\n") {
			if strings.HasPrefix(line, "VmRSS:") {
				return line
			}
		}
		return ""
	}
	t.Log("normal file", rss())
	start = time.Now()
	a.open(filepath.Join("src", "00001.ts"))
	a.render()
	t.Log("source file", time.Since(start))
	for _, name := range []string{"huge.ts", "one-line.js"} {
		idx := -1
		for i, item := range a.entries {
			if item.name == name {
				idx = i
			}
		}
		if idx < 0 {
			t.Fatal("missing", name)
		}
		start = time.Now()
		s := a.sidebarList()
		a.mouse(event{kind: evDown, button: 1, x: 44, y: s.origin() + idx*s.stride + s.stride/2})
		a.render()
		first := time.Since(start)
		d := a.doc()
		if d == nil || a.activeName() != name {
			t.Fatal("failed to open", name)
		}
		d.typeText("x", true)
		d.history(false)
		for d.src.ready != nil {
			_, e = d.pollIndex()
			if e != nil {
				t.Fatal(e)
			}
			time.Sleep(time.Millisecond)
		}
		t.Logf("%s: %d bytes, first frame %v, indexed %v, %d lines", name, d.root.len(), first, time.Since(start), d.root.lines())
		a.key(event{ctrl: true, key: "End"})
		a.render()
		if d.main().Head != d.root.len() || !strings.Contains(string(d.root.read(d.root.len()-40, d.root.len())), "endMarker") {
			t.Fatal("end of file")
		}
		a.key(event{ctrl: true, key: "Home"})
		a.search.set("no_such_symbol")
		a.runSearch()
		const n = 180
		frames := make([]time.Duration, 0, n)
		missed, busy := 0, 0
		start = time.Now()
		last := start
		for i := 0; i < n; i++ {
			if a.output == nil {
				a.runSearch()
			}
			if a.output != nil {
				busy++
			}
			a.tick()
			a.scroll(event{x: a.Width + 100, dy: -1, shift: name == "one-line.js"})
			a.render()
			now := time.Now()
			frames = append(frames, now.Sub(last))
			last = now
			if frames[i] > 25*time.Millisecond {
				missed++
			}
			for {
				ev, ok := win.next(0)
				if !ok {
					break
				}
				if ev.kind == evQuit {
					t.Fatal("window closed")
				}
			}
		}
		elapsed := time.Since(start)
		sort.Slice(frames, func(i, j int) bool { return frames[i] < frames[j] })
		t.Logf("%d frames, %.2f fps, %d searching, p50=%v p95=%v over 25ms=%d, %s, y=%dpx x=%dpx", n, n/elapsed.Seconds(), busy, frames[n/2], frames[n*95/100], missed, rss(), d.row.pixels(a.lh), d.col.pixels(a.cw))
		a.clearSearch()
	}
}

func TestGenerateFixture(t *testing.T) {
	if os.Getenv("QE_GENERATE_FIXTURE") == "" {
		t.Skip("set QE_GENERATE_FIXTURE to a new directory")
	}
	dir := os.Getenv("QE_GENERATE_FIXTURE")
	must := func(e error) {
		if e != nil {
			t.Fatal(e)
		}
	}
	must(os.Mkdir(dir, 0700))
	must(os.Mkdir(filepath.Join(dir, "src"), 0700))
	line := "export function drawFrame(ctx: Context, t: number) { return t + 0.125 }\n"
	for i := 0; i < 10000; i++ {
		must(os.WriteFile(filepath.Join(dir, fmt.Sprintf("src/%05d.ts", i)), []byte(strings.Repeat(line, 10)), 0600))
	}
	for name, block := range map[string]string{"huge.ts": strings.Repeat(line, 14000), "one-line.js": strings.Repeat("const x=1234567;", 65536)} {
		f, e := os.Create(filepath.Join(dir, name))
		must(e)
		for i := 0; i < 500; i++ {
			_, e = f.WriteString(block)
			must(e)
		}
		_, e = f.WriteString("endMarker")
		must(e)
		must(f.Close())
	}
}
