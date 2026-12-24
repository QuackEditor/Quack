package main

import "bytes"

// saveEdit holds both sides of a change so that it can be applied to the
// original file, or taken back out of the saved one, without the other file.
type saveEdit struct {
	At       int // in the original file
	Old, New []byte
}

// Larger edits would delay the moment a save appears. Those saves can still
// be undone after a crash, but not rebuilt.
const (
	maxSaveEdits     = 4096
	maxSaveEditBytes = 256 << 10
)

// saveEdits returns nil if nothing changed or the changes exceed the limits.
func saveEdits(base, now *tree) []saveEdit {
	var edits []saveEdit
	size := 0
	if !compare(base, now, func(a, x, b, y int, _ []byte) bool {
		if size += x - a + y - b; size > maxSaveEditBytes || len(edits) == maxSaveEdits {
			return false
		}
		if e := (saveEdit{a, base.read(a, x), now.read(b, y)}); !bytes.Equal(e.Old, e.New) {
			edits = append(edits, e)
		}
		return true
	}) {
		return nil
	}
	return edits
}

// replaySaved recovers a draft based on the file as it was before a save that
// a crash interrupted. The save is on disk now, and the draft may repeat it.
func (d *document) replaySaved(edits []saveEdit, log []delta) bool {
	var ops []change
	shift := 0
	for _, e := range edits {
		a := e.At + shift
		if !bytes.Equal(d.root.read(a, a+len(e.New)), e.New) {
			return false
		}
		ops = append(ops, change{a, a + len(e.New), string(e.Old)})
		shift += len(e.New) - len(e.Old)
	}
	d.apply(ops, false)
	d.undo = nil
	d.recover(log, true)
	same := compare(d.saved, d.root, func(a, x, b, y int, _ []byte) bool {
		return x-a == y-b && x-a <= maxSaveEditBytes && bytes.Equal(d.saved.read(a, x), d.root.read(b, y))
	})
	if same {
		d.root = d.saved
	}
	return true
}
