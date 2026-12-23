package main

/*
#include <stdlib.h>
#include <ft2build.h>
#include FT_FREETYPE_H
#include FT_SIZES_H
#include FT_OUTLINE_H

// The high half of index selects a named instance of a variable font.
static FT_Face openLabel(const char *path, long index) {
	FT_Library lib;
	FT_Face face;
	if (FT_Init_FreeType(&lib)) return NULL;
	if (FT_New_Face(lib, path, index, &face)) {
		FT_Done_FreeType(lib);
		return NULL;
	}
	if (FT_IS_SCALABLE(face) && FT_Get_Char_Index(face, 'a')) return face;
	FT_Done_Face(face);
	FT_Done_FreeType(lib);
	return NULL;
}

// Older fonts leave the x-height out of their tables, so measure the letter.
static double labelXHeight(FT_Face face) {
	if (FT_Load_Char(face, 'x', FT_LOAD_NO_SCALE)) return 0;
	return (double)face->glyph->metrics.horiBearingY / face->units_per_EM;
}

static FT_Size labelSize(FT_Face face, long size) {
	FT_Size s;
	if (FT_New_Size(face, &s)) return NULL;
	FT_Activate_Size(s);
	if (!FT_Set_Char_Size(face, 0, size, 72, 72)) return s;
	FT_Done_Size(s);
	return NULL;
}

// Light hinting snaps stems vertically and leaves letter widths alone.
// Shift the outline by a fraction of a pixel, in 64ths, before drawing it.
static FT_GlyphSlot labelGlyph(FT_Size s, unsigned rune, int render, int shift) {
	FT_Face face = s->face;
	FT_UInt i = FT_Get_Char_Index(face, rune);
	if (!i || FT_Activate_Size(s) ||
		FT_Load_Glyph(face, i, FT_LOAD_TARGET_LIGHT | FT_LOAD_NO_BITMAP))
		return NULL;
	if (render) {
		if (face->glyph->format == FT_GLYPH_FORMAT_OUTLINE) FT_Outline_Translate(&face->glyph->outline, shift, 0);
		if (FT_Render_Glyph(face->glyph, FT_RENDER_MODE_LIGHT)) return NULL;
	}
	return face->glyph;
}

// The slot's own advance is rounded to a whole pixel.
static long labelAdvance(FT_GlyphSlot g) { return (g->linearHoriAdvance + 512) >> 10; }

static long labelUnits(FT_Size s, int units) { return FT_MulFix(units, s->metrics.y_scale); }
*/
import "C"

import (
	"image"
	"strconv"
	"unsafe"

	"golang.org/x/image/font"
	"golang.org/x/image/math/fixed"
)

// labelFont draws interface text from any weight of a static or variable
// font. The Go rasterizer reads only a variable font's default weight.
type labelFont struct {
	face   C.FT_Face
	adjust float64
}

// Opening a variable font costs about a millisecond, so every label size
// shares one face per weight. The loader opens them before the first frame
// and hands them to the rendering thread. They last as long as the app.
var labelFonts = make(map[string]*labelFont)

func openLabelFont(path string, index int) *labelFont {
	key := strconv.Itoa(index) + ":" + path
	if f := labelFonts[key]; f != nil {
		return f
	}
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	face := C.openLabel(name, C.long(index))
	if face == nil {
		return nil
	}
	// Labels were laid out for faces with an x-height near 0.52 em. Fit larger
	// designs to it so the same rows hold about as much text.
	f := &labelFont{face, 1}
	if x := float64(C.labelXHeight(face)); x > 0.52 {
		f.adjust = max(0.9, 0.52/x)
	}
	labelFonts[key] = f
	return f
}

type labelFace struct{ size C.FT_Size }

func (f *labelFont) sized(px int) *labelFace {
	size := C.labelSize(f.face, C.long(float64(px)*f.adjust*64+0.5))
	if size == nil {
		return nil
	}
	return &labelFace{size}
}

func (f *labelFace) Close() error {
	C.FT_Done_Size(f.size)
	return nil
}

func (f *labelFace) Glyph(dot fixed.Point26_6, r rune) (image.Rectangle, image.Image, image.Point, fixed.Int26_6, bool) {
	g := C.labelGlyph(f.size, C.uint(r), 1, C.int(dot.X&63))
	if g == nil {
		return image.Rectangle{}, nil, image.Point{}, 0, false
	}
	b := g.bitmap
	w, h, pitch := int(b.width), int(b.rows), int(b.pitch)
	mask := image.NewAlpha(image.Rect(0, 0, w, h))
	if w > 0 && h > 0 {
		if b.pixel_mode != C.FT_PIXEL_MODE_GRAY || pitch < w {
			return image.Rectangle{}, nil, image.Point{}, 0, false
		}
		// FreeType reuses this buffer for the next glyph.
		pixels := unsafe.Slice((*byte)(b.buffer), pitch*h)
		for y := 0; y < h; y++ {
			copy(mask.Pix[y*mask.Stride:][:w], pixels[y*pitch:])
		}
	}
	at := image.Pt(dot.X.Floor()+int(g.bitmap_left), dot.Y.Round()-int(g.bitmap_top))
	return mask.Rect.Add(at), mask, image.Point{}, fixed.Int26_6(C.labelAdvance(g)), true
}

func (f *labelFace) GlyphBounds(r rune) (fixed.Rectangle26_6, fixed.Int26_6, bool) {
	g := C.labelGlyph(f.size, C.uint(r), 0, 0)
	if g == nil {
		return fixed.Rectangle26_6{}, 0, false
	}
	m := g.metrics
	left, top := fixed.Int26_6(m.horiBearingX), -fixed.Int26_6(m.horiBearingY)
	return fixed.Rectangle26_6{
		Min: fixed.Point26_6{X: left, Y: top},
		Max: fixed.Point26_6{X: left + fixed.Int26_6(m.width), Y: top + fixed.Int26_6(m.height)},
	}, fixed.Int26_6(C.labelAdvance(g)), true
}

func (f *labelFace) GlyphAdvance(r rune) (fixed.Int26_6, bool) {
	g := C.labelGlyph(f.size, C.uint(r), 0, 0)
	if g == nil {
		return 0, false
	}
	return fixed.Int26_6(C.labelAdvance(g)), true
}

func (f *labelFace) Kern(_, _ rune) fixed.Int26_6 { return 0 }

func (f *labelFace) Metrics() font.Metrics {
	face := f.size.face
	units := func(n C.short) fixed.Int26_6 { return fixed.Int26_6(C.labelUnits(f.size, C.int(n))) }
	return font.Metrics{Height: units(face.height), Ascent: units(face.ascender), Descent: -units(face.descender)}
}
