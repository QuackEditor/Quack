package main

import (
	"context"
	"io"
	"strconv"
	"strings"
	"testing"
)

func TestWebViewArchive(t *testing.T) {
	b := webArchive{size: 3, digest: "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"}
	for _, data := range []string{"abc", "ab", "abd", "abcd"} {
		if err := b.verify(io.Discard, strings.NewReader(data)); (err == nil) != (data == "abc") {
			t.Errorf("verification of %q returned %v", data, err)
		}
	}
}

func TestWebViewAddress(t *testing.T) {
	for _, s := range []string{"http://127.0.0.1:8080", "https://example.com/chat?q=42", "http://[::1]:3000/"} {
		if !validWebURI(s) {
			t.Errorf("rejected %s", s)
		}
	}
	for _, s := range []string{"https://", "file:///tmp/test", "javascript:alert(1)", "https://user@example.com", "http://localhost/\ncommand", "data:text/plain,test", "https://:8080"} {
		if validWebURI(s) {
			t.Errorf("accepted %q", s)
		}
	}
}

// Use the real tab and input paths with an in-memory transport. This test
// must never contact GitHub, create a GL texture, or launch a browser.
func TestWebViewPanes(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	a.scale = 1
	a.h = 700
	src, d := a.current(), a.doc()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v := &a.web
	client := &webClient{ctx: ctx, cancel: cancel, in: make(chan webEvent, 8), out: make(chan string, 32)}
	v.client, v.state = client, "ready"
	a.openWeb(webTab)
	a.openWeb(webTab)
	a.openWeb(webSide)
	a.reserveWebSide()
	a.layoutWeb()
	a.resolvePageTabs()
	tabID := strconv.Itoa(v.panes[webTab].id)
	sideID := strconv.Itoa(v.panes[webSide].id)
	if len(a.Tabs) != 2 || a.page() == nil || !a.page().web || a.doc() != nil || v.client != client {
		t.Fatal("expected one web tab and a shared helper")
	}
	if tabs, active := a.checkpointTabs(); len(tabs) != 1 || tabs[active] != src {
		t.Fatal("WebView leaked into the saved session")
	}
	if v.width < 230 || v.panes[webTab].area.x+v.panes[webTab].area.w != a.w || v.panes[webSide].area.x != a.w+1 {
		t.Fatal("panes overlap")
	}
	a.activate(0)
	a.layoutWeb()
	if a.doc() != d || v.panes[webTab].area.w != 0 || v.panes[webSide].area.w == 0 {
		t.Fatal("switching tabs did not preserve the sidebar")
	}
	a.focusWeb(webSide)
	a.typed("prompt\n")
	press(a, "Return", shift)
	if d.dirty() {
		t.Fatal("web input changed the editor")
	}
	var lines []string
	for len(client.out) > 0 {
		lines = append(lines, <-client.out)
	}
	got := strings.Join(lines, "\n")
	for _, want := range []string{tabID + " hide", sideID + " text cHJvbXB0Cg==", sideID + " key 36 65293 2"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q", want)
		}
	}
	a.openWeb(webSide)
	if ctx.Err() != nil || a.focus != "code" {
		t.Fatal("closing the sidebar also closed the tab or retained focus")
	}
	a.typed("x")
	if !d.dirty() {
		t.Fatal("editor input did not resume")
	}
	a.openWeb(webSide)
	client.in <- webEvent{line: "uri " + sideID + " aHR0cDovL2xvY2FsaG9zdA=="}
	client.in <- webEvent{line: "frame " + sideID + " 2 2"}
	a.pollWeb()
	if v.panes[webSide].uri != "" || v.state != "ready" {
		t.Fatal("stale frame or address used by the new sidebar")
	}
	a.removeTab(1, false)
	a.closeWeb(webSide)
	if ctx.Err() == nil || v.client != nil {
		t.Fatal("last close left the host running")
	}
}
