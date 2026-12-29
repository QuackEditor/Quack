package main

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/url"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"browser/engine"
	"browser/gfx/text"
	"browser/js"
	"browser/netload"
	"browser/platform"
	"github.com/QuackEditor/Quack/internal/extbridge"
	"golang.org/x/sys/unix"
)

// The renderer runs in its own quack-ext process. It only needs the editor
// pipes and the shared frames. Deny new sockets on every Go thread, including
// for speculative loads and browser APIs outside the resource loader.
func offlineRenderer() error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if err := unix.Prctl(unix.PR_SET_NO_NEW_PRIVS, 1, 0, 0, 0); err != nil {
		return err
	}
	filter := []unix.SockFilter{
		{Code: unix.BPF_LD | unix.BPF_W | unix.BPF_ABS, K: 0},
		{Code: unix.BPF_JMP | unix.BPF_JEQ | unix.BPF_K, K: unix.SYS_SOCKET, Jf: 1},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ERRNO | uint32(unix.EPERM)},
		{Code: unix.BPF_RET | unix.BPF_K, K: unix.SECCOMP_RET_ALLOW},
	}
	prog := unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}
	result, _, errno := unix.Syscall(unix.SYS_SECCOMP, unix.SECCOMP_SET_MODE_FILTER, unix.SECCOMP_FILTER_FLAG_TSYNC, uintptr(unsafe.Pointer(&prog)))
	runtime.KeepAlive(filter)
	if errno != 0 {
		return errno
	}
	if result != 0 {
		return errors.New("cannot restrict WebView network access")
	}
	return nil
}

type localPage struct{}

func (localPage) Block(_ context.Context, _ *netload.Request, u *url.URL, _ netload.BlockKind) bool {
	return u.Scheme != "data" && u.Scheme != "blob"
}

func (localPage) ReadClipboard() (string, error) { return "", os.ErrPermission }
func (localPage) WriteClipboard(string) error    { return os.ErrPermission }

type browserPane struct {
	id, w, h  int
	zoom      float64
	hidden    bool
	page      *engine.Page
	dirty     atomic.Bool
	indicator atomic.Pointer[engine.ScrollIndicator]
}

type webRenderer struct {
	panes    map[int]*browserPane
	leased   [2]int
	pixels   []byte
	wake     chan struct{}
	messages chan string
	overflow chan struct{}
	out      io.Writer
}

func runWebView() error {
	text.SmallTextContrast = 0 // Use linear glyph coverage like Quack's native UI.
	debug.SetMemoryLimit(512 << 20)
	js.SetProcessMemoryLimit(512 << 20)
	if err := offlineRenderer(); err != nil {
		return err
	}
	pixels, err := unix.Mmap(3, 0, 2*extbridge.WebFrameBytes, unix.PROT_READ|unix.PROT_WRITE, unix.MAP_SHARED)
	if err != nil {
		return err
	}
	defer unix.Munmap(pixels)
	return renderViews(os.Stdin, os.Stdout, pixels)
}

func renderViews(in io.Reader, out io.Writer, pixels []byte) error {
	r := &webRenderer{
		panes: make(map[int]*browserPane), pixels: pixels, out: out,
		wake: make(chan struct{}, 1), messages: make(chan string, 128), overflow: make(chan struct{}, 1),
	}
	defer func() {
		for _, p := range r.panes {
			if p.page != nil {
				p.page.Close()
			}
		}
	}()
	lines := make(chan string)
	done := make(chan struct{})
	defer close(done)
	go func() {
		defer close(lines)
		scan := bufio.NewScanner(in)
		scan.Buffer(nil, 2<<20)
		for scan.Scan() {
			select {
			case lines <- scan.Text():
			case <-done:
				return
			}
		}
	}()
	fmt.Fprintln(out, "ready")
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				return nil
			}
			if err := r.command(line); err != nil {
				return err
			}
		case msg := <-r.messages:
			fmt.Fprintln(out, msg)
		case <-r.overflow:
			return errors.New("WebView message queue full")
		case <-r.wake:
		}
		r.paint()
	}
}

// A frame stays leased until the editor uploads it, even across a close
// or a tab move. Coalesce intermediate frames in Ombrine's compositor.
func (r *webRenderer) paint() {
	for id, p := range r.panes {
		slot := id % 2
		if p.hidden || r.leased[slot] != 0 || !p.dirty.Swap(false) {
			continue
		}
		p.page.ReadFrame(func(img *image.RGBA, _ image.Rectangle) {
			if img == nil || img.Rect.Dx() != p.w || img.Rect.Dy() != p.h {
				return
			}
			dst := r.pixels[slot*extbridge.WebFrameBytes:]
			for y := 0; y < p.h; y++ {
				copy(dst[y*p.w*4:][:p.w*4], img.Pix[y*img.Stride:])
			}
			r.leased[slot] = id
		})
		if r.leased[slot] == id {
			// Pair the latest scroll position with the frame that displays it.
			if s := p.indicator.Swap(nil); s != nil {
				fmt.Fprintln(r.out, "frame", id, p.w, p.h, s.Rect.Min.X, s.Rect.Min.Y, s.Rect.Dx(), s.Rect.Dy(), s.V[0], s.V[1], s.H[0], s.H[1])
			} else {
				fmt.Fprintln(r.out, "frame", id, p.w, p.h)
			}
		}
	}
}

func (r *webRenderer) open(p *browserPane, html string) {
	loader := netload.NewLoader()
	loader.FilePolicy = func(*netload.Request) bool { return false }
	loader.Blocker = localPage{}
	doc := &engine.EmbeddedDocument{HTML: html, MemoryLimit: 128 << 20, StorageNamespace: strconv.Itoa(p.id)}
	doc.Message = func(s string) {
		if len(s) > 64<<10 {
			return
		}
		line := fmt.Sprintf("message %d %s", p.id, base64.StdEncoding.EncodeToString([]byte(s)))
		select {
		case r.messages <- line:
		default:
			select {
			case r.overflow <- struct{}{}:
			default:
			}
		}
	}
	p.page = engine.NewPage(engine.Config{
		Width: p.w, Height: p.h, DPR: p.zoom, Loader: loader, Embedded: doc,
		Clipboard: localPage{}, ScriptingEnabled: true, ScriptTimeLimit: time.Second,
		Sandbox:           engine.Sandbox{On: true, Allow: "allow-scripts"},
		OverlayScrollbars: true,
		OnScrollIndicator: func(s engine.ScrollIndicator) { p.indicator.Store(&s) },
		OnFrame: func(*image.RGBA, image.Rectangle) {
			p.dirty.Store(true)
			select {
			case r.wake <- struct{}{}:
			default:
			}
		}})
}

func (r *webRenderer) command(line string) error {
	raw, rest, _ := strings.Cut(line, " ")
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return errors.New("invalid WebView id")
	}
	op, arg, _ := strings.Cut(rest, " ")
	p := r.panes[id]
	switch op {
	case "ack":
		if r.leased[id%2] == id {
			r.leased[id%2] = 0
		}
	case "size":
		var w, h int
		var z float64
		if _, err := fmt.Sscan(arg, &w, &h, &z); err != nil || w <= 0 || h <= 0 || w > extbridge.WebFrameBytes/4/h || !(z > 0 && z <= 16) {
			return errors.New("invalid WebView size")
		}
		if p == nil {
			p = &browserPane{id: id}
			r.panes[id] = p
		}
		if p.page != nil {
			if p.hidden {
				p.page.SetVisible(true)
			}
			if p.zoom != z {
				p.page.SetZoom(z)
			}
			p.page.SendInput(platform.ResizeEvent{W: w, H: h})
		}
		p.w, p.h, p.zoom, p.hidden = w, h, z, false
	case "html":
		if p != nil && p.page == nil {
			b, err := base64.StdEncoding.DecodeString(arg)
			if err != nil {
				return err
			}
			r.open(p, string(b))
		}
	case "close":
		delete(r.panes, id)
		if p != nil && p.page != nil {
			p.page.Close()
		}
	default:
		if p == nil || p.page == nil {
			return nil
		}
		switch op {
		case "hide":
			p.hidden = true
			p.page.SetVisible(false)
		case "focus":
			p.page.SendInput(platform.FocusEvent{Focused: arg == "1"})
		case "message":
			if _, err := base64.StdEncoding.DecodeString(arg); err != nil {
				return err
			}
			p.page.Eval("window.dispatchEvent(new CustomEvent('quack',{detail:" + strconv.Quote(arg) + "}))")
		case "copy":
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			raw, err := p.page.AgentEval(ctx, `(()=>{const e=document.activeElement;return e && typeof e.selectionStart==='number'?e.value.slice(e.selectionStart,e.selectionEnd):String(getSelection())})()`, nil, 2<<20)
			var s string
			if err == nil && json.Unmarshal([]byte(raw), &s) == nil && s != "" && len(s) <= extbridge.MaxText {
				fmt.Fprintln(r.out, "copy", id, base64.StdEncoding.EncodeToString([]byte(s)))
			}
		case "text":
			text, err := base64.StdEncoding.DecodeString(arg)
			if err != nil {
				return err
			}
			key := string(text)
			if len([]rune(key)) > 1 {
				key = "Unidentified"
			}
			p.key(key, string(text), 0)
		case "edit":
			switch arg {
			case "SelectAll":
				p.key("a", "", platform.ModCtrl)
			case "Undo":
				p.key("z", "", platform.ModCtrl)
			case "Redo":
				p.key("Z", "", platform.ModCtrl|platform.ModShift)
			}
		case "key":
			name, flags, _ := strings.Cut(arg, " ")
			mods, _ := strconv.Atoi(flags)
			p.key(name, "", webMods(mods))
		case "pointer":
			p.pointer(arg)
		}
	}
	return nil
}

func webMods(flags int) platform.Mods {
	var mods platform.Mods
	if flags&1 != 0 {
		mods |= platform.ModCtrl
	}
	if flags&2 != 0 {
		mods |= platform.ModShift
	}
	if flags&4 != 0 {
		mods |= platform.ModAlt
	}
	return mods
}

func (p *browserPane) key(key, text string, mods platform.Mods) {
	e := platform.KeyEvent{Key: key, Code: key, Text: text, Mods: mods, Down: true}
	p.page.SendInput(e)
	e.Down = false
	e.Text = ""
	p.page.SendInput(e)
}

func (p *browserPane) pointer(arg string) {
	var kind, flags, button, clicks, x, y int
	var dx, dy float64
	if _, err := fmt.Sscan(arg, &kind, &flags, &button, &clicks, &x, &y, &dx, &dy); err != nil {
		return
	}
	mods := webMods(flags)
	if kind == 6 {
		p.page.SendInput(platform.WheelEvent{X: x, Y: y, DX: dx, DY: dy, Mods: mods, Precise: flags&8 != 0})
		return
	}
	kinds := [...]platform.MouseKind{0, platform.MouseDown, platform.MouseUp, platform.MouseMove, platform.MouseEnter, platform.MouseLeave}
	if kind < 1 || kind >= len(kinds) {
		return
	}
	buttons := (flags >> 8) & 7
	buttons = buttons&1 | (buttons&2)<<1 | (buttons&4)>>1
	p.page.SendInput(platform.MouseEvent{Kind: kinds[kind], X: x, Y: y, Mods: mods, Button: max(0, button-1), Buttons: buttons})
}
