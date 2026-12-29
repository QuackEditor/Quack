//go:build quack

package main

import "testing"

func TestWebViewRendererAPIs(t *testing.T) {
	// Report any unexpected API over the real bridge before the click reply.
	testWebViewRenderer(t, `
 const exposed = [
 ...["Audio","MediaStream","MediaSource","VideoFrame",
 "VideoDecoder","AudioContext","RTCPeerConnection","MediaRecorder",
 "speechSynthesis","Notification"].filter(k=>k in window),
 ...["mediaDevices","mediaCapabilities","requestMIDIAccess","getGamepads",
 "geolocation","hid","usb","serial","gpu","getBattery"].filter(k=>k in navigator)
 ]
 // Media tags still participate in DOM and CSS layout.
 for(const tag of ["video","audio"]) {
   const node = document.createElement(tag)
   for(const method of ["play","load","captureStream","canPlayType"])
     if(method in node) exposed.push(tag+"."+method)
 }
 if(exposed.length) quack.postMessage(exposed)
 `)
}
