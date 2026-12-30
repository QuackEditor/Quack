package toolpath

import (
	"path/filepath"
	"runtime"
	"strings"
)

// Project returns choices for the picker only. These directories never enter
// PATH or Resolve, even if a tool with the same name was approved elsewhere.
func Project(root, name string) []Location {
	if !filepath.IsAbs(root) {
		return nil
	}
	var locations []Location
	add := func(path string) {
		for _, suffix := range suffixes(path) {
			if loc, err := inspect(filepath.Join(root, path+suffix)); err == nil {
				locations = append(locations, loc)
				return
			}
		}
	}
	if path, ok := strings.CutPrefix(name, "./"); ok && filepath.IsLocal(path) {
		add(path)
		return locations
	}
	if !Valid(name) {
		return nil
	}
	add(filepath.Join("node_modules", ".bin", name))
	bin := "bin"
	if runtime.GOOS == "windows" {
		bin = "Scripts"
	}
	for _, dir := range []string{".venv", "venv"} {
		add(filepath.Join(dir, bin, name))
	}
	add(filepath.Join("vendor", "bin", name))
	add(filepath.Join("bin", name))
	switch name {
	case "gradle", "gradlew":
		add("gradlew")
	case "mvn", "mvnw":
		add("mvnw")
	}
	return locations
}
