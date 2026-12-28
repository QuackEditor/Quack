package main

import "math"

type markdownFonts struct {
	body, strong, italic, code, meta face
	title, section, minor            face
}

// Extension typography and line boxes use a 16-unit paragraph as their base.
func (a *app) extensionPx(n int) int {
	return int(math.Round(a.prefs.InterfaceSize * float64(n) / 16))
}

func (a *app) prepareMarkdownFonts() {
	p := a.painter
	if p.markdownFonts != nil {
		return
	}
	px := func(n float64) float64 {
		return p.scale.fontPixels(math.Round(a.prefs.InterfaceSize*n/8) / 2)
	}
	p.markdownFonts = &markdownFonts{
		body:    newFace(p.systemFonts.sans, px(16)),
		meta:    newFace(p.systemFonts.sans, px(14)),
		strong:  p.systemFonts.strongFacePixels(px(16)),
		italic:  newFace(p.systemFonts.sans, px(16)),
		code:    newFace(p.systemFonts.mono, px(14.5)),
		title:   p.systemFonts.strongFacePixels(px(30)),
		section: p.systemFonts.strongFacePixels(px(22)),
		minor:   p.systemFonts.strongFacePixels(px(18)),
	}
}

func (f *markdownFonts) faces() []*face {
	return []*face{&f.meta, &f.body, &f.strong, &f.italic, &f.code, &f.title, &f.section, &f.minor}
}
