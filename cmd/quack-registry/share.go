package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"

	"golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

func shareImageURL(url string, data []byte) string {
	return fmt.Sprintf("%sshare.jpg?v=%.8x", url, sha256.Sum256(data))
}

func (p *page) writeShareImage(dir string, mirrored bool) error {
	var data []byte
	var err error
	if p.Detail == nil {
		data, err = site.ReadFile("site/directory-share.jpg")
	} else {
		data, err = p.extensionImage(dir, mirrored)
	}
	if err != nil {
		return fmt.Errorf("share image for %s: %w", p.Title, err)
	}
	p.ShareURL = shareImageURL(p.URL, data)
	return os.WriteFile(filepath.Join(dir, p.Path, "share.jpg"), data, 0644)
}

// Keep the wordmark, icon and title centered for clients that crop the card.
// Only use PNGs from the verified mirror, never a URL from a manifest.
func (p page) extensionImage(dir string, mirrored bool) ([]byte, error) {
	background, err := site.ReadFile("site/directory-pond.jpg")
	if err != nil {
		return nil, err
	}
	pond, err := jpeg.Decode(bytes.NewReader(background))
	if err != nil {
		return nil, err
	}
	card := image.NewRGBA(pond.Bounds())
	draw.Draw(card, card.Bounds(), pond, image.Point{}, draw.Src)

	var data []byte
	if mirrored && p.Detail.Icon != "" {
		data, err = os.ReadFile(filepath.Join(dir, "images", p.Detail.Icon+".png"))
	} else {
		data, err = site.ReadFile("site/extension-piece.png")
	}
	if err != nil {
		return nil, err
	}
	icon, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	w, h := icon.Bounds().Dx(), icon.Bounds().Dy()
	size := max(w, h)
	w, h = max(1, w*240/size), max(1, h*240/size)
	x, y := 600-w/2, 300-h/2
	draw.CatmullRom.Scale(card, image.Rect(x, y, x+w, y+h), icon, icon.Bounds(), draw.Over, nil)
	if err := drawTitle(card, p.Detail.Name, p.Detail.ID); err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	err = jpeg.Encode(&buf, card, &jpeg.Options{Quality: 93})
	return buf.Bytes(), err
}

func drawTitle(card *image.RGBA, title, id string) error {
	f, err := opentype.Parse(gobold.TTF)
	if err != nil {
		return err
	}
	// The ID is always ASCII. Use it if the bundled font lacks a name's script.
	for _, r := range title {
		if glyph, _ := f.GlyphIndex(nil, r); glyph == 0 {
			title = id
			break
		}
	}
	for size := 72; ; {
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72})
		if err != nil {
			return err
		}
		width := font.MeasureString(face, title).Ceil()
		if width <= 1060 {
			ink := image.NewUniform(color.RGBA{0xf2, 0xf4, 0xfb, 0xff})
			d := font.Drawer{Dst: card, Src: ink, Face: face, Dot: fixed.P((card.Bounds().Dx()-width)/2, 505+size/3)}
			d.DrawString(title)
			return face.Close()
		}
		face.Close()
		size = size * 1060 / width
	}
}
