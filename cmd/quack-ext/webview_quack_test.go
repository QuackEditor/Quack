//go:build quack

package main

import (
	"errors"
	"net/url"
	"testing"

	"browser/imagecodec"
	"browser/netload"
)

func TestWebViewRendererAPIs(t *testing.T) {
	// Report any unexpected API over the real bridge before the click reply.
	testWebViewRenderer(t, 3, `
 const exposed = [
 ...["WebSocket","EventSource","Worker","indexedDB","caches",
 "WebAssembly","WebGLRenderingContext","WebGL2RenderingContext","Audio","MediaStream","MediaSource","VideoFrame",
 "VideoDecoder","AudioContext","RTCPeerConnection","MediaRecorder",
 "speechSynthesis","Notification"].filter(k=>k in window),
 ...["serviceWorker","mediaDevices","mediaCapabilities","mediaSession","requestMIDIAccess","getGamepads",
 "geolocation","hid","usb","serial","gpu","getBattery"].filter(k=>k in navigator)
 ]
 // Media tags still participate in DOM and CSS layout.
 for(const tag of ["video","audio"]) {
   const node = document.createElement(tag)
   for(const method of ["play","load","captureStream","canPlayType"])
     if(method in node) exposed.push(tag+"."+method)
 }
 for(const id of ["webgl","webgl2","experimental-webgl"]) {
   if(document.createElement("canvas").getContext(id)!==null) exposed.push(id)
   if(typeof OffscreenCanvas!=="undefined" && new OffscreenCanvas(2,2).getContext(id==="experimental-webgl"?"webgl":id)!==null) exposed.push("offscreen "+id)
 }
 if(!document.createElement("canvas").getContext("2d")) exposed.push("missing Canvas 2D")
 if(exposed.length) quack.postMessage(exposed)
 `)
}

// Test the loader without the renderer process's additional socket filter.
func TestWebViewOfflineLoader(t *testing.T) {
	l := netload.NewLoader()
	if l.Jar != nil || l.Cache != nil || l.HSTS != nil {
		t.Fatal("unexpected browser state")
	}
	for _, raw := range []string{"https://example.invalid/", "http://example.invalid/", "file:///missing", "custom:entry"} {
		u, err := url.Parse(raw)
		must(t, err)
		_, _, err = l.FetchStream(t.Context(), netload.Request{URL: u})
		if !errors.Is(err, netload.ErrBlockedByClient) {
			t.Fatalf("%s: %v", raw, err)
		}
	}
	u, err := url.Parse("data:image/gif;base64,R0lGODlhAQABAIAAAAAAAP///ywAAAAAAQABAAACAUwAOw==")
	must(t, err)
	r, err := l.Fetch(t.Context(), netload.Request{URL: u})
	must(t, err)
	img, _, err := imagecodec.DecodeBytes(r.Body, imagecodec.Options{})
	must(t, err)
	if img.Bounds().Dx() != 1 || img.Bounds().Dy() != 1 {
		t.Fatal(img.Bounds())
	}
	if imagecodec.Sniff([]byte("\x00\x00\x00\x14ftypavif\x00\x00\x00\x00avif")) != "" {
		t.Fatal("AVIF decoder enabled")
	}
}
