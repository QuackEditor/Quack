package main

import (
	"slices"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestInstalledThemeLabels(t *testing.T) {
	var scan extensionScan
	add := func(id string) {
		scan.addThemes(&installedExtension{Manifest: &extbridge.Manifest{
			ID: id, Name: "Ocean",
			Themes: map[string]extbridge.Theme{"deep-blue": {Name: "Deep Blue", Base: "Nord"}},
		}})
	}
	add("pond.ocean")
	const id = "pond.ocean/deep-blue"
	const label = "Ocean: Deep Blue"
	if got := scan.themeChoices(); !slices.Equal(got, []fontChoice{{label, id}}) {
		t.Fatal(got)
	}
	p := preferences{Theme: id, Pack: savedTheme{ID: id, Name: "Deep Blue"}}
	if !scan.updateTheme(&p) || p.Pack.Name != label || p.Theme != id {
		t.Fatal("refreshing the saved label changed the selection", p)
	}
	add("wave.ocean")
	if got := scan.themeChoices(); !slices.Equal(got, []fontChoice{
		{label + " · " + id, id},
		{label + " · wave.ocean/deep-blue", "wave.ocean/deep-blue"},
	}) {
		t.Fatal(got)
	}
}
