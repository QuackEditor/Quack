package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/QuackEditor/Quack/internal/toolpath"
)

// Only TypeScript 7 and newer support running tsc itself as the server.
// Inspect bounded metadata, never run a project's compiler to get its version.
func nativeTypeScript(root string) bool {
	path := filepath.Join(root, "node_modules", "typescript", "package.json")
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var pkg struct{ Name, Version string }
	if json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&pkg) != nil || pkg.Name != "typescript" {
		return false
	}
	major, _, _ := strings.Cut(pkg.Version, ".")
	n, err := strconv.Atoi(major)
	return err == nil && n >= 7
}

func projectToolsFor(root, group, name string) []toolpath.Location {
	choices := toolpath.Project(root, name)
	if group == "typescript" && filepath.IsAbs(root) && nativeTypeScript(root) {
		tsc := toolpath.Project(root, "./node_modules/.bin/tsc")
		if len(tsc) == 0 {
			tsc = toolpath.Project(root, "./node_modules/typescript/bin/tsc")
		}
		choices = append(tsc, choices...)
	}
	return choices
}

func (r toolRequest) discover(retry bool) (toolpath.Location, []toolpath.Location, error) {
	loc, err := r.resolve()
	if r.lookup.Override != "" || (!retry && err == nil && loc == r.approved) {
		return loc, nil, err
	}
	return loc, projectToolsFor(r.root, r.group(), r.name), err
}

func projectChoices(locations []toolpath.Location, selectPath func(string)) []menuAction {
	var list []menuAction
	for _, loc := range locations {
		list = append(list, choice(iconRight, loc.Path, func() { selectPath(loc.Path) }))
	}
	return section("In this project", list...)
}
