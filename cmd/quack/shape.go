package main

/*
#cgo pkg-config: harfbuzz freetype2
#include <stdlib.h>
#include <string.h>
#include <hb-ft.h>

typedef struct {
	FT_Library lib;
	FT_Face face;
	hb_font_t *font;
	hb_buffer_t *buf;
} FontRun;

// Query face metadata without reading every installed font into Go memory.
static int monoFace(const char *path) {
 FT_Library lib;
 FT_Face face;
 if (FT_Init_FreeType(&lib)) return 0;
 int mono=0;
 if (!FT_New_Face(lib,path,0,&face)) {
  mono=FT_IS_FIXED_WIDTH(face) && !(face->style_flags & (FT_STYLE_FLAG_BOLD|FT_STYLE_FLAG_ITALIC));
  FT_Done_Face(face);
 }
 FT_Done_FreeType(lib);
 return mono;
}

// The family name of an upright, regular text font. Free the result.
static char *regularFamily(const char *path) {
 FT_Library lib;
 FT_Face face;
 if (FT_Init_FreeType(&lib)) return NULL;
 char *name=NULL;
 if (!FT_New_Face(lib,path,0,&face)) {
  const char *style=face->style_name;
  if (FT_IS_SCALABLE(face) && face->family_name && FT_Get_Char_Index(face,'A') &&
   (!style || !strcmp(style,"Regular") || !strcmp(style,"Book") || !strcmp(style,"Roman")))
   name=strdup(face->family_name);
  FT_Done_Face(face);
 }
 FT_Done_FreeType(lib);
 return name;
}

static void freeRun(FontRun *r) {
	if (!r) return;
	if (r->buf) hb_buffer_destroy(r->buf);
	if (r->font) hb_font_destroy(r->font);
	if (r->face) FT_Done_Face(r->face);
	if (r->lib) FT_Done_FreeType(r->lib);
	free(r);
}

static FontRun *newRun(const char *path, double px) {
	FontRun *r = calloc(1, sizeof(FontRun));
	if (!r) return NULL;
	if (FT_Init_FreeType(&r->lib) || FT_New_Face(r->lib, path, 0, &r->face)) goto fail;
	if (FT_Set_Char_Size(r->face, 0, (FT_F26Dot6)(px * 64), 72, 72)) {
		// Bitmap emoji fonts ship a fixed strike. Scale it once in the atlas.
		if (!r->face->num_fixed_sizes || FT_Select_Size(r->face, 0)) goto fail;
	}
	r->font = hb_ft_font_create_referenced(r->face);
	hb_ft_font_set_load_flags(r->font, FT_LOAD_DEFAULT | FT_LOAD_COLOR);
	r->buf = hb_buffer_create();
	return r;
fail:
	freeRun(r);
	return NULL;
}

static unsigned shapeRun(FontRun *r, const char *s, int len, int kind) {
	hb_buffer_reset(r->buf);
	hb_buffer_add_utf8(r->buf, s, len, 0, len);
	if (kind == 2) {
		hb_buffer_guess_segment_properties(r->buf);
	} else {
		hb_buffer_set_direction(r->buf, HB_DIRECTION_LTR);
		hb_buffer_set_script(r->buf, kind ? HB_SCRIPT_COMMON : HB_SCRIPT_LATIN);
	}
	hb_shape(r->font, r->buf, NULL, 0);
	unsigned n;
	hb_glyph_info_t *info = hb_buffer_get_glyph_infos(r->buf, &n);
	// A font can substitute contextual glyphs without changing glyph count.
	// Keep unmodified punctuation on the ordinary per-character path.
	if (!kind && n == (unsigned)len) {
		for (unsigned i=0; i<n; i++)
			if (info[i].codepoint != FT_Get_Char_Index(r->face, s[i])) return n;
		return 0;
	}
	return n;
}

static FT_GlyphSlot runGlyph(FontRun *r, unsigned i) {
	hb_glyph_info_t *info = hb_buffer_get_glyph_infos(r->buf, NULL);
	if (!info[i].codepoint || FT_Load_Glyph(r->face, info[i].codepoint, FT_LOAD_RENDER | FT_LOAD_COLOR))
		return NULL;
	return r->face->glyph;
}
*/
import "C"

import (
	"image"
	"image/draw"
	"os"
	"strings"
	"unsafe"

	xdraw "golang.org/x/image/draw"
)

// Faces are private to the rendering thread. Only cache misses enter C.
type runFont struct {
	face  *C.FontRun
	tried bool
}

func (f *runFont) close() {
	if f.face != nil {
		C.freeRun(f.face)
	}
	*f = runFont{}
}

func (f *runFont) open(path string, px float64) {
	f.tried = true
	if path == "" {
		return
	}
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	f.face = C.newRun(name, C.double(px))
}

const (
	shapeOperator = iota
	shapeEmoji
	shapeCluster
)

func (f *runFont) shape(text string, kind int) int {
	if f.face == nil || text == "" {
		return 0
	}
	return int(C.shapeRun(f.face, (*C.char)(unsafe.Pointer(unsafe.StringData(text))), C.int(len(text)), C.int(kind)))
}

// Honor advances and offsets for contextual alternates as well as many-to-one
// ligatures. The resulting mask is fitted to the original operator's grid.
func (f *runFont) operator(text string, width, px int) (*image.Alpha, int) {
	return f.mask(text, width, px, shapeOperator)
}

func (f *runFont) mask(text string, width, px, kind int) (*image.Alpha, int) {
	n := f.shape(text, kind)
	if n == 0 || width <= 0 || width > 1024 {
		return nil, 0
	}
	pos := unsafe.Slice(C.hb_buffer_get_glyph_positions(f.face.buf, nil), n)
	advance := 0
	for _, p := range pos {
		advance += int(p.x_advance)
	}
	if advance <= 0 {
		return nil, 0
	}
	// Position marks relative to their base at the native advance, then
	// fit the complete cluster into its grid cells.
	target := width
	if kind == shapeCluster {
		width = max(width, (advance+63)/64)
	}
	dst := image.NewAlpha(image.Rect(0, 0, width, px*2))
	pen, baseline := 0, px+px/4
	var bounds image.Rectangle
	for i, p := range pos {
		g := C.runGlyph(f.face, C.uint(i))
		if g == nil {
			return nil, 0
		}
		b := g.bitmap
		x := (pen*width+advance/2)/advance + int(p.x_offset)/64 + int(g.bitmap_left)
		if kind == shapeCluster {
			x = (width-(advance+32)/64)/2 + (pen+int(p.x_offset)+32)/64 + int(g.bitmap_left)
		}
		y := baseline - int(g.bitmap_top) - int(p.y_offset)/64
		pen += int(p.x_advance)
		if b.width == 0 || b.rows == 0 {
			continue
		}
		if b.pixel_mode != C.FT_PIXEL_MODE_GRAY || int(b.pitch) < int(b.width) {
			return nil, 0
		}
		src := image.Alpha{Pix: unsafe.Slice((*byte)(b.buffer), int(b.pitch)*int(b.rows)), Stride: int(b.pitch), Rect: image.Rect(0, 0, int(b.width), int(b.rows))}
		rect := src.Rect.Add(image.Pt(x, y))
		draw.Draw(dst, rect, &src, image.Point{}, draw.Over)
		bounds = bounds.Union(rect.Intersect(dst.Rect))
	}
	if bounds.Empty() {
		return nil, 0
	}
	mask := dst.SubImage(image.Rect(0, bounds.Min.Y, width, bounds.Max.Y)).(*image.Alpha)
	if target < width {
		fitted := image.NewAlpha(image.Rect(0, 0, target, mask.Rect.Dy()))
		xdraw.ApproxBiLinear.Scale(fitted, fitted.Rect, mask, mask.Rect, draw.Src, nil)
		mask = fitted
	}
	return mask, bounds.Min.Y - baseline
}

func nativeMonospace(path string) bool {
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	return C.monoFace(name) != 0
}

// Hidden system families, such as the parts of San Francisco, start with a dot.
func nativeInterfaceFont(path string) string {
	name := C.CString(path)
	defer C.free(unsafe.Pointer(name))
	family := C.regularFamily(name)
	defer C.free(unsafe.Pointer(family))
	if s := C.GoString(family); !strings.HasPrefix(s, ".") {
		return s
	}
	return ""
}

func emojiPath() string {
	const noto = "/usr/share/fonts/truetype/noto/NotoColorEmoji.ttf"
	if _, err := os.Stat(noto); err == nil {
		return noto
	}
	return matchFont("emoji")
}

func (f *runFont) emoji(text string, size int) *image.NRGBA {
	n := f.shape(text, shapeEmoji)
	for i := 0; i < n; i++ {
		g := C.runGlyph(f.face, C.uint(i))
		if g == nil {
			continue
		}
		b := g.bitmap
		w, h := int(b.width), int(b.rows)
		if w == 0 || h == 0 || b.pixel_mode != C.FT_PIXEL_MODE_BGRA || int(b.pitch) < 4*w {
			continue
		}
		// FreeType supplies premultiplied BGRA, the GL blend uses straight RGBA.
		src := image.NewRGBA(image.Rect(0, 0, w, h))
		for y := 0; y < h; y++ {
			row := unsafe.Slice((*byte)(b.buffer), int(b.pitch)*h)[y*int(b.pitch):]
			for j := 0; j < w*4; j += 4 {
				p := src.Pix[y*src.Stride+j:]
				p[0], p[1], p[2], p[3] = row[j+2], row[j+1], row[j], row[j+3]
			}
		}
		extent := max(w, h)
		dst := image.NewNRGBA(image.Rect(0, 0, max(1, w*size/extent), max(1, h*size/extent)))
		xdraw.CatmullRom.Scale(dst, dst.Rect, src, src.Rect, draw.Src, nil)
		return dst
	}
	return nil
}
