//go:build linux || quack

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"browser/gfx/text"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/gomono"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/webframe"
)

// Run with the real process boundary, offline renderer and frame lease.
func TestWebViewRenderer(t *testing.T) {
	testWebViewRenderer(t, 2, "")
}

func TestWebViewRendererResizeInFlight(t *testing.T) {
	var out bytes.Buffer
	p := &browserPane{id: 2, w: 200, h: 120, zoom: 1}
	r := &webRenderer{
		fonts: text.NewFontDBDirs(nil), panes: map[int]*browserPane{p.id: p},
		pixels: make([]byte, 200*120*4), wake: make(chan struct{}, 1), out: &out,
	}
	r.open(p, `<style>html { background: red }</style>`)
	defer p.page.Close()
	deadline := time.After(5 * time.Second)
	for !p.dirty.Load() {
		select {
		case <-r.wake:
		case <-deadline:
			t.Fatal("missing initial frame")
		}
	}
	// A larger request has overtaken the completed frame. Model this
	// without racing the next layout on the page goroutine.
	p.w, p.h = 350, 180
	r.paint()
	if !strings.Contains(out.String(), "frame 2 200 120\n") || r.leased[0] != p.id {
		t.Fatal("missing intermediate frame", out.String())
	}
	if last := r.pixels[len(r.pixels)-4:]; !bytes.Equal(last, []byte{255, 0, 0, 255}) {
		t.Fatal("last pixel of intermediate frame", last)
	}
}

func testWebViewRenderer(t *testing.T, id int, probe string) {
	if os.Getenv("QUACK_RENDER_TEST") == "1" {
		if err := runWebView(); err != nil {
			t.Fatal(err)
		}
		return
	}
	const manifest = `{"id":"test.embedded","name":"Panel","version":"1.0.0","api":7,"main":"main.ts","commands":{"show":{"title":"Show"}},"webviews":{"panel":{"entry":"panel.html","title":"Panel"}}}`
	html := `<style>body{margin:0}div{width:80px;font-size:2rem;height:40px;background:var(--quack-accent,lime)}.active{background:blue}</style>
 <div id="target"></div><input id="field">
 <textarea style="position:absolute;top:80px;left:0;width:70px;height:30px"></textarea>
 <span style="position:absolute;left:90px;top:0;font:16px/20px sans-serif">Sample</span>
 <button style="cursor:pointer;position:absolute;left:90px;top:80px;width:60px;height:30px">Pick</button>
 <script>
 ` + probe + `
 const button=document.querySelector('#target'),field=document.querySelector('#field')
 button.addEventListener('click',()=>{button.classList.add('active');field.focus();quack.postMessage("clicked")})
 field.oninput=()=>quack.postMessage(field.value)
 quack.onMessage(x=>{
   if(x==="request-focus"){
     field.blur()
     field.focus()
     return quack.postMessage([document.hasFocus(),document.activeElement===field,field.matches(":focus")])
   }
   if(x!=="metrics") return quack.postMessage(x)
   const root=getComputedStyle(document.documentElement)
   const child=getComputedStyle(button)
   quack.postMessage([root.fontSize,child.fontSize,child.fontFamily])
 })
 </script>`
	dir := extension(t, manifest, map[string]string{"panel.html": html})
	m, err := extbridge.ParseManifest([]byte(manifest))
	must(t, err)
	packet, err := webEntry(dir, m, json.RawMessage(`{"view":"panel"}`))
	must(t, err)
	var data struct{ HTML string }
	must(t, json.Unmarshal(packet, &data))
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestWebViewRenderer$")
	cmd.Env = append(os.Environ(), "QUACK_RENDER_TEST=1")
	pixels, release, err := webframe.Create(cmd)
	must(t, err)
	defer release()
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	must(t, err)
	out, err := cmd.StdoutPipe()
	must(t, err)
	must(t, cmd.Start())
	defer func() { in.Close(); cancel(); cmd.Wait() }()
	send := func(s string) { t.Helper(); _, err := fmt.Fprintln(in, id, s); must(t, err) }
	scan := bufio.NewScanner(out)
	next := func() string {
		t.Helper()
		if !scan.Scan() {
			t.Fatal("renderer stopped", scan.Err(), ctx.Err())
		}
		return scan.Text()
	}
	if s := next(); s != "ready" {
		t.Fatal(s)
	}
	// Even tab IDs and odd sidebar IDs use different halves of the mapping.
	frame := fmt.Sprintf("frame %d ", id)
	message := fmt.Sprintf("message %d ", id)
	off := id%2*extbridge.WebFrameBytes + 4*(20*200+20)
	send("size 200 120 1 1")
	theme := base64.StdEncoding.EncodeToString([]byte(`{"theme":{"accent":"#ff0000"}}`))
	send("html " + data.HTML + " " + theme)
	firstFrame := true
	wait := func(want string, color []byte) {
		t.Helper()
		for want != "" || color != nil {
			line := next()
			if line == frame+"200 120" {
				pixel := pixels[off : off+4]
				if firstFrame && !bytes.Equal(pixel, []byte{255, 0, 0, 255}) {
					t.Fatalf("first frame missed startup theme: %v", pixel)
				}
				firstFrame = false
				if bytes.Equal(color, pixel) {
					color = nil
				}
				send("ack")
			} else if raw, ok := strings.CutPrefix(line, message); ok {
				msg, err := base64.StdEncoding.DecodeString(raw)
				must(t, err)
				if string(msg) != want {
					t.Fatalf("expected %q, got %q", want, msg)
				}
				want = ""
			} else {
				t.Fatal(line)
			}
		}
	}
	wait("ready", []byte{255, 0, 0, 255})
	// A restored sidebar may select a field before Quack gives it focus.
	requestFocus := "message " + base64.StdEncoding.EncodeToString([]byte(`{"payload":"request-focus"}`))
	send(requestFocus)
	wait(`[false,true,false]`, nil)
	send("focus 1")
	send(requestFocus)
	wait(`[true,true,true]`, nil)
	// Cursor changes must reach the editor even without a new frame.
	for _, point := range []struct {
		x, y int
		name string
	}{
		{20, 95, "text"}, {105, 95, "pointer"}, {102, 10, "text"}, {190, 25, "default"},
	} {
		send(fmt.Sprintf("pointer 3 0 0 0 %d %d 0 0", point.x, point.y))
		for {
			line := next()
			if strings.HasPrefix(line, frame) {
				send("ack")
				continue
			}
			if line != fmt.Sprintf("cursor %d %s", id, point.name) {
				t.Fatalf("cursor at %d,%d = %q, want %s", point.x, point.y, line, point.name)
			}
			break
		}
	}
	send("pointer 1 256 1 1 20 20 0 0")
	send("pointer 2 0 1 1 20 20 0 0")
	wait(`"clicked"`, []byte{0, 0, 255, 255})
	send("text " + base64.StdEncoding.EncodeToString([]byte("λ")))
	wait(`"λ"`, nil)
	send("focus 0")
	send(requestFocus)
	wait(`[false,true,false]`, nil)
	send("focus 1")
	send("message " + base64.StdEncoding.EncodeToString([]byte(`{"payload":"ping"}`)))
	wait(`"ping"`, nil)
	// Theme updates must rescale rem units in an already loaded document.
	for _, tc := range []struct{ size, twice, font string }{
		{"12.5px", "25px", "sans-serif"},
		{"15px", "30px", "monospace"},
	} {
		theme := fmt.Sprintf(`{"theme":{"size":"%s","font":"%s"}}`, tc.size, tc.font)
		send("message " + base64.StdEncoding.EncodeToString([]byte(theme)))
		send("message " + base64.StdEncoding.EncodeToString([]byte(`{"payload":"metrics"}`)))
		wait(fmt.Sprintf(`["%s","%s","%s"]`, tc.size, tc.twice, tc.font), nil)
	}
	send("hide")
	send("size 300 180 1.5 1")
	for {
		line := next()
		if !strings.HasPrefix(line, frame) {
			t.Fatal(line)
		}
		send("ack")
		if line == frame+"300 180" {
			break
		}
	}
	send("edit SelectAll")
	send("copy")
	for {
		line := next()
		if strings.HasPrefix(line, frame) {
			send("ack")
			continue
		}
		if line != fmt.Sprintf("copy %d ", id)+base64.StdEncoding.EncodeToString([]byte("λ")) {
			t.Fatal(line)
		}
		break
	}
}

func TestWebViewExplicitFonts(t *testing.T) {
	dir := t.TempDir()
	mono := filepath.Join(dir, "chosen [1].ttf")
	bold := filepath.Join(dir, "other.ttf")
	must(t, os.WriteFile(mono, gomono.TTF, 0600))
	must(t, os.WriteFile(bold, gobold.TTF, 0600))
	r := &webRenderer{fonts: text.NewFontDBDirs(nil), messages: make(chan string, 8)}
	send := func(op string, v any) {
		t.Helper()
		must(t, r.command("0 "+op+" "+string(extbridge.Data(v))))
	}
	send("fallback", webframe.Fallback{Resolve: true})
	send("fonts", webframe.Fonts{Sans: mono})
	doc := r.fonts.NewDocumentDB()
	match := func() text.Face { return doc.Match([]string{"system-ui"}, 400, text.StyleNormal, 100) }
	if f := match(); f.Family() != "Go Mono" || doc.HasLocalFont("Go Bold") {
		t.Fatal("expected only the selected file", f.Family())
	}
	text.Shape(match(), 16, "漢字", text.ShapeOptions{})
	if len(r.messages) == 0 {
		t.Fatal("missing host fallback request")
	}
	if msg := <-r.messages; msg != fmt.Sprintf("missing %d", '漢') {
		t.Fatal(msg)
	}
	send("glyph", bold)
	if !doc.HasLocalFont("Go Bold") {
		t.Fatal("missing host fallback")
	}
	gen := doc.Generation()
	send("glyph", bold)
	if doc.Generation() != gen {
		t.Fatal("reloaded duplicate fallback")
	}
	send("fonts", webframe.Fonts{Sans: bold})
	if match().Family() != "Go" || !doc.HasLocalFont("Go Bold") {
		t.Fatal("font change did not reach open document")
	}
}
