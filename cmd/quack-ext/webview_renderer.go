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

	"browser/engine"
	"browser/gfx/text"
	"browser/js"
	"browser/netload"
	"browser/platform"
	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/webframe"
)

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
	cursor    atomic.Pointer[platform.Cursor]
	indicator atomic.Pointer[engine.ScrollIndicator]
}

type webRenderer struct {
	fonts    *text.FontDB
	files    webframe.Fonts
	fallback webframe.Fallback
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
	pixels, release, err := webframe.Open()
	if err != nil {
		return err
	}
	defer release()
	return renderViews(os.Stdin, os.Stdout, pixels)
}

// Renderer-wide commands come from the editor, outside the page message
// protocol. They carry only the files chosen by Quack's font resolver.
func (r *webRenderer) fontCommand(op, arg string) error {
	switch op {
	case "fonts":
		if err := json.Unmarshal([]byte(arg), &r.files); err != nil {
			return err
		}
		files := append([]string{r.files.Sans, r.files.Bold, r.files.Mono, r.fallback.Emoji}, r.fallback.Paths...)
		r.fonts.SetSystemFontFiles(files, map[string]string{
			"system-ui": r.files.Sans, "sans-serif": r.files.Sans,
			"monospace": r.files.Mono, "emoji": r.fallback.Emoji,
		})
	case "fallback":
		// The editor sends the fallback policy once before the first font list.
		if err := json.Unmarshal([]byte(arg), &r.fallback); err != nil {
			return err
		}
		if r.fallback.Resolve {
			// FontDB serializes misses under its lock. Never block layout.
			tried := make(map[rune]bool)
			r.fonts.SetMissingGlyphHandler(func(ch rune) {
				if len(tried) < webframe.MaxFallbacks && !tried[ch>>8] {
					tried[ch>>8] = true
					select {
					case r.messages <- "missing " + strconv.Itoa(int(ch)):
					default:
					}
				}
			})
		}
		return nil
	case "glyph":
		var path string
		if err := json.Unmarshal([]byte(arg), &path); err != nil {
			return err
		}
		if !r.fonts.AddFallbackFile(path) {
			return nil
		}
		r.fallback.Paths = append(r.fallback.Paths, path)
	default:
		return errors.New("invalid WebView renderer command")
	}
	for _, p := range r.panes {
		if p.page != nil {
			p.page.FontsChanged()
		}
	}
	return nil
}

func renderViews(in io.Reader, out io.Writer, pixels []byte) error {
	r := &webRenderer{
		fonts: text.NewFontDBDirs(nil), panes: make(map[int]*browserPane), pixels: pixels, out: out,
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

// Cursor changes can arrive without a frame, or while a frame is leased.
func (r *webRenderer) notify() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

// A frame stays leased until the editor uploads it, even across a close
// or a tab move. Coalesce intermediate frames in Ombrine's compositor.
func (r *webRenderer) paint() {
	for id, p := range r.panes {
		if cursor := p.cursor.Swap(nil); cursor != nil {
			fmt.Fprintln(r.out, "cursor", id, *cursor)
		}
		slot := id % 2
		if p.hidden || r.leased[slot] != 0 || !p.dirty.Swap(false) {
			continue
		}
		// During a drag the requested size can change faster than layout.
		// Publish the completed frame at its own dimensions.
		var w, h int
		p.page.ReadFrame(func(img *image.RGBA, _ image.Rectangle) {
			if img == nil {
				return
			}
			w, h = img.Rect.Dx(), img.Rect.Dy()
			if w <= 0 || h <= 0 || w > extbridge.WebFrameBytes/4/h {
				return
			}
			dst := r.pixels[slot*extbridge.WebFrameBytes:]
			for y := 0; y < h; y++ {
				copy(dst[y*w*4:][:w*4], img.Pix[y*img.Stride:])
			}
			r.leased[slot] = id
		})
		if r.leased[slot] == id {
			// Pair the latest scroll position with the frame that displays it.
			if s := p.indicator.Swap(nil); s != nil {
				fmt.Fprintln(r.out, "frame", id, w, h, s.Rect.Min.X, s.Rect.Min.Y, s.Rect.Dx(), s.Rect.Dy(), s.V[0], s.V[1], s.H[0], s.H[1])
			} else {
				fmt.Fprintln(r.out, "frame", id, w, h)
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
		Width: p.w, Height: p.h, DPR: p.zoom, Fonts: r.fonts, Loader: loader, Embedded: doc,
		Clipboard: localPage{}, ScriptingEnabled: true, ScriptTimeLimit: time.Second,
		Sandbox:           engine.Sandbox{On: true, Allow: "allow-scripts"},
		OverlayScrollbars: true,
		OnScrollIndicator: func(s engine.ScrollIndicator) { p.indicator.Store(&s) },
		OnCursor: func(c platform.Cursor) {
			p.cursor.Store(&c)
			r.notify()
		},
		OnFrame: func(*image.RGBA, image.Rectangle) {
			p.dirty.Store(true)
			r.notify()
		}})
}

func (r *webRenderer) command(line string) error {
	raw, rest, _ := strings.Cut(line, " ")
	id, err := strconv.Atoi(raw)
	if err != nil || id < 0 {
		return errors.New("invalid WebView id")
	}
	op, arg, _ := strings.Cut(rest, " ")
	if id == 0 {
		return r.fontCommand(op, arg)
	}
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
			body, theme, _ := strings.Cut(arg, " ")
			b, err := base64.StdEncoding.DecodeString(body)
			if err != nil {
				return err
			}
			if _, err := base64.StdEncoding.DecodeString(theme); err != nil {
				return err
			}
			r.open(p, webDocument(string(b), theme))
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
			p.page.Eval(webDispatch(arg))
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
				p.key("a", "", webAccelerator())
			case "Undo":
				p.key("z", "", webAccelerator())
			case "Redo":
				p.key("Z", "", webAccelerator()|platform.ModShift)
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

// Quack uses the same shortcut flag for Command on macOS and Ctrl elsewhere.
func webAccelerator() platform.Mods {
	if runtime.GOOS == "darwin" {
		return platform.ModMeta
	}
	return platform.ModCtrl
}

func webMods(flags int) platform.Mods {
	var mods platform.Mods
	if flags&1 != 0 {
		mods |= webAccelerator()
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
