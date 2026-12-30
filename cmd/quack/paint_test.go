package main

import (
	"bytes"
	"image"
	"testing"
)

func TestStartupAtlas(t *testing.T) {
	p := &painter{staging: make([]byte, 0, 3*1024)}
	mask := []byte{1, 2, 3, 4, 5, 6}
	p.cachePixels(2, 3, mask)
	clear(mask) // OpenType can reuse the same storage for the next glyph.
	tile := image.NewNRGBA(image.Rect(0, 0, 1, 2))
	copy(tile.Pix, []byte{7, 8, 9, 10, 11, 12, 13, 14})
	if at := p.cacheRGBA(tile); at != (box{1025, 0, 1, 2}) {
		t.Fatalf("misaligned color glyph at %v", at)
	}
	want := make([]byte, 3*1024)
	copy(want, []byte{1, 2, 0, 0, 7, 8, 9, 10})
	copy(want[1024:], []byte{3, 4, 0, 0, 11, 12, 13, 14})
	copy(want[2048:], []byte{5, 6})
	if !bytes.Equal(p.staging, want) {
		t.Fatal("staging changed glyph pixels or lost a row")
	}
	if p.stagePixels(box{9, 0, 1, 4}, []byte{9, 9, 9, 9}) || !bytes.Equal(p.staging, want) {
		t.Fatal("overflow should leave the pending upload intact")
	}
}
