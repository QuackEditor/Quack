package main

import (
	_ "embed"

	"golang.org/x/image/font/opentype"
)

// Static weight instances of the directory's assets/fonts/nunito.woff2.
// Parse only on opening a listing, and keep the editor's code font for code.
//
//go:embed fonts/nunito-600.ttf
var readmeRegular []byte

//go:embed fonts/nunito-900.ttf
var readmeBlack []byte

type readmeFonts struct {
	body, strong, italic, code, meta face
	title, section, minor            face
}

func (p *painter) prepareReadmeFonts() {
	if p.readmeFonts != nil {
		return
	}
	regular, err := opentype.Parse(readmeRegular)
	if err != nil {
		panic(err)
	}
	black, err := opentype.Parse(readmeBlack)
	if err != nil {
		panic(err)
	}
	p.readmeFonts = &readmeFonts{
		body:    newFace(regular, p.px(16)),
		meta:    newFace(regular, p.px(14)),
		strong:  newFace(black, p.px(16)),
		italic:  newFace(regular, p.px(16)),
		code:    newFace(p.systemFonts.mono, p.scale.fontPixels(14.5)),
		title:   newFace(black, p.px(30)),
		section: newFace(black, p.px(22)),
		minor:   newFace(black, p.px(18)),
	}
}

func (f *readmeFonts) faces() []*face {
	return []*face{&f.meta, &f.body, &f.strong, &f.italic, &f.code, &f.title, &f.section, &f.minor}
}
