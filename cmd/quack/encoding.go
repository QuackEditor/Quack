package main

// The BOM is part of the draft, not of the text. Changing it marks the
// file as unsaved and leaves offsets and undo alone.
func (a *app) pickEncoding() {
	d := a.doc()
	a.choices("File encoding", []string{"UTF-8", "UTF-8 with BOM"}, func(i int) {
		bom := i == 1
		if a.doc() != d || d.bom == bom {
			return
		}
		d.bom = bom
		a.editDone()
	})
	if d.bom {
		a.picker.selected = 1
	}
}
