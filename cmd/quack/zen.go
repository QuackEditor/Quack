package main

// Zen changes the viewport only. The session keeps its panel and tab state.
func (a *app) canZen() bool {
	if a.session == nil || a.settings != nil || a.welcome != nil || a.revision != nil {
		return false
	}
	d := a.doc()
	return d != nil && !d.binary()
}

func (a *app) zenMargin() int {
	return max(min(16, a.w/4), (a.w-100*a.cw)/2)
}

func (a *app) toggleZenMode() {
	if !a.canZen() {
		return
	}
	a.blurSearch()
	follow := a.caretInViewport(a.doc())
	a.stopScroll()
	a.focus = "code"
	a.zen = !a.zen
	a.w = a.windowWidth()
	a.layoutSidebars()
	a.bindEditor()
	if follow {
		a.reveal()
	}
	a.paint = true
}
