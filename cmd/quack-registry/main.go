// quack-registry is a build tool, never shipped with the editor. Its inputs
// are data on stdin. It never checks out an extension, loads JS or runs tsc.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"
	"path/filepath"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/markdown"
	"github.com/QuackEditor/Quack/internal/registry"
	"golang.org/x/image/draw"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("expected manifest, readme, icon, screenshot, screenshot2x, validate, docs, handbook or site")
	}
	if args[0] == "handbook" {
		if len(args) != 4 {
			return errors.New("usage: handbook <gh-pages> <docs-folder> <revision>")
		}
		return generateHandbook(args[1], args[2], args[3])
	}
	if args[0] == "docs" {
		if len(args) != 2 {
			return errors.New("usage: docs <docs-folder>")
		}
		_, err := readDocs(args[1])
		return err
	}
	b, err := io.ReadAll(io.LimitReader(os.Stdin, registry.MaxBytes+1))
	if err != nil {
		return err
	}
	switch args[0] {
	case "manifest":
		m, err := extbridge.ParseManifest(b)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(m)
	case "readme":
		if len(b) > registry.MaxReadme {
			return errors.New("README exceeds 64 KiB")
		}
		text := markdown.Page(string(b)).IndexText()
		_, err = io.WriteString(os.Stdout, text)
		return err
	case "icon":
		return thumbnail(b, 128, os.Stdout)
	case "screenshot":
		return thumbnail(b, registry.MaxScreenshot, os.Stdout)
	case "screenshot2x":
		return thumbnail(b, 2*registry.MaxScreenshot, os.Stdout)
	case "validate", "site":
		idx, err := registry.Parse(b)
		if err != nil {
			return err
		}
		if args[0] == "validate" {
			return nil
		}
		if len(args) < 2 || len(args) > 4 {
			return errors.New("usage: site <gh-pages> [image-source [docs-folder]]")
		}
		var source, docs string
		if len(args) >= 3 {
			source = args[2]
		}
		if len(args) == 4 {
			docs = args[3]
		}
		if err := generateSite(idx, args[1], source, docs); err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(args[1], "extensions", "registry.json"), b, 0644)
	}
	return errors.New("unknown command")
}

// Only re-encoded raster data can be served from the Pages origin.
func thumbnail(data []byte, limit int, w io.Writer) error {
	c, kind, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || kind != "png" && kind != "jpeg" || c.Width < 1 || c.Height < 1 || c.Width > 8192 || c.Height > 8192 || c.Width*c.Height > 16<<20 {
		return errors.New("invalid or oversized PNG/JPEG")
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return err
	}
	if n := max(c.Width, c.Height); n > limit {
		// Keep the fallback at the same logical size as its 2x source.
		if limit == registry.MaxScreenshot {
			limit = min(limit, (n+1)/2)
		}
		dst := image.NewNRGBA(image.Rect(0, 0, max(1, c.Width*limit/n), max(1, c.Height*limit/n)))
		draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
		src = dst
	}
	return png.Encode(w, src)
}
