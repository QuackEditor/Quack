package main

type readmeFonts struct {
	body, strong, italic, code, meta face
	title, section, minor            face
}

func (p *painter) prepareReadmeFonts() {
	if p.readmeFonts != nil {
		return
	}
	p.readmeFonts = &readmeFonts{
		body:    newFace(p.systemFonts.sans, p.px(16)),
		meta:    newFace(p.systemFonts.sans, p.px(14)),
		strong:  p.systemFonts.strongFace(p.px(16)),
		italic:  newFace(p.systemFonts.sans, p.px(16)),
		code:    newFace(p.systemFonts.mono, p.scale.fontPixels(14.5)),
		title:   p.systemFonts.strongFace(p.px(30)),
		section: p.systemFonts.strongFace(p.px(22)),
		minor:   p.systemFonts.strongFace(p.px(18)),
	}
}

func (f *readmeFonts) faces() []*face {
	return []*face{&f.meta, &f.body, &f.strong, &f.italic, &f.code, &f.title, &f.section, &f.minor}
}
