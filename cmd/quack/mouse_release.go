package main

// A release can move or remove whatever was under the pointer. Once the
// frame showing its result is drawn, replay the pointer as motion so hover
// and cursor come from the new layout, then draw again.
func (a *app) trackRelease(e event) {
	switch e.kind {
	case evUp:
		a.paint = true
	case evMouse:
		if a.released.kind == 0 {
			return
		}
	case evDown, evKey, evText:
		a.released = event{}
		return
	case evWindow:
		if e.button == focusLost || e.button == mouseLeave {
			a.released = event{}
		}
		return
	default:
		return
	}
	e.kind, e.button, e.clicks, e.settled = evMouse, 0, 0, true
	a.released = e
}

// Return the pending motion once the release itself is on screen.
func (a *app) settleRelease() (event, bool) {
	e := a.released
	if e.kind == 0 || a.paint {
		return event{}, false
	}
	a.released = event{}
	a.paint = true
	return e, true
}
