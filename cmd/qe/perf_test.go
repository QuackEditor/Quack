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
	startupTime := time.Since(start)
	t.Logf("startup_ms=%.3f gpu=%s display=%dx%d @%.2fx", ms(startupTime), win.renderer, win.pixelW, win.pixelH, win.pixelScale)
	for i := 0; i < 10; i++ {
		a.render()
	}
	pump := func() {
		for {
			ev, ok := win.next(0)
			if !ok {
				return
			}
			if ev.kind == evQuit || ev.kind == evWindow && ev.button == windowClose {
				t.Fatal("window closed")
			}
		}
	}
	for _, name := range []string{"normal.ts", "huge.ts", "one-line.js", "large.bin"} {
		idx := -1
		for i, item := range a.entries {
			if item.name == name {
				idx = i
			}
		}
		if idx < 0 {
			t.Fatal("missing", name)
		}
		s := a.sidebarList()
		click := event{kind: evDown, button: 1, x: 44, y: s.origin() + idx*s.stride + s.stride/2}
		start = time.Now()
		a.mouse(click)
		a.render()
		first := time.Since(start)
		d := a.doc()
		if d == nil || a.activeName() != name || d.binary() != (name == "large.bin") {
			t.Fatal("failed to open", name)
		}
		horizontal := name == "one-line.js"
		// y=0 would scroll the tab strip.
		wheel := event{x: a.Width + 100, y: a.h / 2, dy: -1, shift: horizontal}
		undo := event{ctrl: true, key: "Z"}
		d.asciiColumn = d.binary()
		var overlap, earlyKeys, keys, frames timings
		var indexed time.Duration
		for i := 0; d.src.ready != nil; i++ {
			pump()
			before := time.Now()
			a.tick()
			if d.src.ready == nil {
				indexed = time.Since(start)
				break
			}
			switch i % 6 {
			case 0:
				a.typed("x")
			case 1:
				a.key(undo)
			default:
				a.scroll(wheel)
			}
			a.render()
			elapsed := time.Since(before)
			overlap = append(overlap, elapsed)
			if i%6 == 0 {
				earlyKeys = append(earlyKeys, elapsed)
			}
		}
		if d.dirty() {
			a.key(undo)
		}
		if !strings.HasSuffix(string(d.root.read(d.root.len()-40, d.root.len())), "endMarker") {
			t.Fatal("end of file", name)
		}
		a.key(event{ctrl: true, key: "End"})
		a.render()
		if !d.binary() && d.main().Head != d.root.len() || d.binary() && d.hexOffset() != d.root.len()-1 {
			t.Fatal("end navigation", name)
		}
		a.key(event{ctrl: true, key: "Home"})
		a.render()
		for i := 0; i < 20; i++ {
			pump()
			before := time.Now()
			a.typed("x")
			a.tick()
			a.render()
			keys = append(keys, time.Since(before))
			if !d.dirty() {
				t.Fatal("typing failed", name)
			}
			a.key(undo)
			a.tick()
			a.render()
		}
		if d.dirty() {
			t.Fatal("undo failed", name)
		}
		a.search.set("no_such_symbol")
		a.runSearch()
		last := time.Now()
		for i := 0; i < 180; i++ {
			pump()
			if a.output == nil {
				a.runSearch()
			}
			a.tick()
			wheel.dy = -1
			if i%90 >= 45 {
				wheel.dy = 1
			}
			a.scroll(wheel)
			a.render()
			now := time.Now()
			frames = append(frames, now.Sub(last))
			last = now
			if i == 44 && (horizontal && d.col <= 0 || !horizontal && d.row <= 0) {
				t.Fatal("document did not scroll", name)
			}
		}
		t.Logf("file=%s bytes=%d first_ms=%.3f index_ms=%.3f overlap=%d overlap_fps=%.2f overlap_p95=%.3f overlap_slow=%d overlap_keys=%d overlap_type_ms=%.3f type_ms=%.3f type_p95=%.3f fps=%.2f p95=%.3f slow=%d rss_kib=%d",
			name, d.root.len(), ms(first), ms(indexed), len(overlap), overlap.fps(), overlap.percentile(95), overlap.slow(), len(earlyKeys), earlyKeys.percentile(50), keys.percentile(50), keys.percentile(95), frames.fps(), frames.percentile(95), frames.slow(), residentKiB())
		a.clearSearch()
	}
}

type timings []time.Duration

func ms(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

func (v timings) percentile(p int) float64 {
	if len(v) == 0 {
		return 0
	}
	sort.Slice(v, func(i, j int) bool { return v[i] < v[j] })
	if p == 50 && len(v)%2 == 0 {
		return ms(v[len(v)/2-1]+v[len(v)/2]) / 2
	}
	return ms(v[(p*len(v)-1)/100])
}

func (v timings) fps() float64 {
	var elapsed time.Duration
	for _, d := range v {
		elapsed += d
	}
	if elapsed == 0 {
		return 0
	}
	return float64(len(v)) / elapsed.Seconds()
}

func (v timings) slow() int {
	n := 0
	for _, d := range v {
		if d > 25*time.Millisecond {
			n++
		}
	}
	return n
}

func residentKiB() int {
	b, _ := os.ReadFile("/proc/self/status")
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			var kib int
			fmt.Sscanf(line, "VmRSS: %d", &kib)
			return kib
		}
	}
	return 0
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
	must(os.WriteFile(filepath.Join(dir, "normal.ts"), []byte(strings.Repeat(line, 2000)+"endMarker"), 0600))
	// A sparse fixture exercises offsets above 4 GiB without allocating 5 GiB.
	f, err := os.Create(filepath.Join(dir, "large.bin"))
	must(err)
	_, err = f.WriteAt([]byte("endMarker"), 5<<30)
	must(err)
	must(f.Close())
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
