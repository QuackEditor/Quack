package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Only the release job writes this tree. Keep its search index, scripts and
// styles together so a directory refresh cannot change a released handbook.
func generateHandbook(root, source, revision string) error {
	guides, err := readCollection(source, "/docs/", "https://github.com/QuackEditor/Quack/blob/"+revision+"/docs/user/")
	if err != nil {
		return err
	}
	assets := map[string][]byte{}
	tmpl, err := siteTemplate("/docs/", assets)
	if err != nil {
		return err
	}
	home, err := os.ReadFile(filepath.Join(root, "index.html"))
	if err != nil {
		return err
	}
	navigation, support, err := siteNavigation(root, home, tmpl, false)
	if err != nil {
		return err
	}
	var index []docResult
	for _, d := range guides {
		index = append(index, d.Search...)
	}
	assets["search.json"], err = json.Marshal(index)
	if err != nil {
		return err
	}
	for _, d := range guides {
		p := page{
			Title: d.Title + " · Quack Docs", Description: d.Description,
			URL: "https://quackeditor.com" + d.URL, Doc: d,
			Navigation: navigation, Support: support,
			ShareURL: "https://quackeditor.com/assets/share.jpg", ShareAlt: "Quack code editor",
		}
		var buf bytes.Buffer
		if err := tmpl.Execute(&buf, p); err != nil {
			return err
		}
		name := strings.TrimPrefix(d.URL, d.Root) + "index.html"
		assets[name] = buf.Bytes()
	}
	images, err := os.ReadDir(filepath.Join(source, "images"))
	if err != nil {
		return err
	}
	for _, img := range images {
		if !screenshot.MatchString("images/"+img.Name()) || !img.Type().IsRegular() {
			return fmt.Errorf("unexpected screenshot %s", img.Name())
		}
	}
	dir := filepath.Join(root, "docs")
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	for name, data := range assets {
		dest := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, data, 0644); err != nil {
			return err
		}
	}
	return os.CopyFS(filepath.Join(dir, "images"), os.DirFS(filepath.Join(source, "images")))
}
