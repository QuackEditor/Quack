package main

// The minimap texture and Git marks sample source rows. Interpolate within
// a tall band so a single-line bundle still has a usable scroll handle.
func (w wrapIndex) project(visual float64) float64 {
	base, sub := w.source(int(visual))
	height := w.view(base+1) - w.view(base)
	return float64(base) + (float64(sub)+visual-float64(int(visual)))/float64(height)
}

func (w wrapIndex) unproject(source float64) float64 {
	first := w.view(int(source))
	return float64(first) + (source-float64(int(source)))*float64(w.view(int(source)+1)-first)
}

func (a *app) editorThumb(s scrollList, offset int) (int, int) {
	if a.handlers != &wrappedEditor || !s.minimap || s.limit() == 0 {
		return s.thumbAt(offset)
	}
	idx := a.wrapGrid().index
	stride := float64(s.stride)
	limit := idx.project(float64(s.limit()) / stride)
	first := idx.project(float64(offset) / stride)
	last := idx.project(float64(offset+s.height) / stride)
	h := clamp(int(float64(s.height)*(last-first)/(limit+last-first)), minThumbH, s.height)
	return s.top() + int(float64(s.height-h)*min(limit, first)/limit), h
}
