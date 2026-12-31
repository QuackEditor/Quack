package extbridge

import (
	"strings"
	"testing"
)

func TestViewIcons(t *testing.T) {
	const base = `{"id":"pond.tools","name":"Tools","version":"1.0.0","api":11,"main":"main.ts","views":{"tree":{"title":"List","icon":"`
	for _, name := range []string{"flask", "assets/sidebar.png", "../x.png", "https://example.test/x.png", "unknown", "icon.svg"} {
		manifest := base + name + `"}}}`
		_, err := ParseManifest([]byte(manifest))
		if (err == nil) != (name == "flask" || name == "assets/sidebar.png") {
			t.Error(name, err)
		}
		if _, err := ParseManifest([]byte(strings.Replace(manifest, "11", "10", 1))); err == nil {
			t.Error("allowed in API 10", name)
		}
	}
}

func TestListingMetadata(t *testing.T) {
	const base = `{"id":"pond.tools","name":"Tools","version":"1.0.0","api":1,"main":"main.ts","commands":{"swim":{"title":"Swim"}}`
	const details = `,"author":"Pond","license":"MIT","categories":["Git"],"icon":"assets/icon.png","screenshots":["preview.jpg"]}`
	m, err := ParseManifest([]byte(base + details))
	if err != nil || m.Author != "Pond" || m.Icon != "assets/icon.png" || m.Categories[0] != "Git" || m.License != "MIT" || m.Screenshots[0] != "preview.jpg" {
		t.Fatal(m, err)
	}
	three := base + `,"screenshots":["1.png","2.png","3.png"]}`
	if _, err := ParseManifest([]byte(three)); err != nil {
		t.Fatal(err)
	}
	four := base + `,"screenshots":["1.png","2.png","3.png","4.png"]}`
	if _, err := ParseManifest([]byte(four)); err == nil {
		t.Fatal("accepted a fourth screenshot")
	}
	if m, err := parseManifest([]byte(four), true); err != nil || len(m.Screenshots) != 3 {
		t.Fatal("lost existing install", m, err)
	}
	for _, bad := range []string{`,"icon":"../other.png"}`, `,"screenshots":["https://example.test/track"]}`, `,"categories":[""]}`, `,"author":"A\nB"}`, `,"author":"A\u202eB"}`, `,"licence":"MIT"}`, `,"license":"` + strings.Repeat("x", 121) + `"}`, `}{}`} {
		if _, err := ParseManifest([]byte(base + bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestCommandMenuIcons(t *testing.T) {
	const base = `{"id":"pond.tools","name":"Tools","version":"1.0.0","api":11,"main":"main.ts","commands":{"run":{"title":"Run","menus":["tab","file"],"icon":"flask"}}}`
	m, err := ParseManifest([]byte(base))
	if err != nil || m.Commands["run"].Icon != "flask" {
		t.Fatal(m, err)
	}
	for _, bad := range []string{strings.Replace(base, "flask", "unknown", 1), strings.Replace(base, "flask", "assets/menu.png", 1), strings.Replace(base, `"menus":["tab","file"],`, "", 1)} {
		if _, err := ParseManifest([]byte(bad)); err == nil {
			t.Fatal("accepted invalid menu icon", bad)
		}
	}
}

func TestSidebarCommand(t *testing.T) {
	const base = `{"id":"pond.tools","name":"Tools","version":"1.0.0","api":14,"main":"main.ts","commands":{"chat":{"title":"Chat","sidebar":true}}`
	const view = `,"webviews":{"panel":{"title":"Panel","entry":"panel.html"}}}`
	if m, err := ParseManifest([]byte(base + view)); err != nil || !m.Commands["chat"].Sidebar {
		t.Fatal(m, err)
	}
	for _, bad := range []string{base + "}", strings.Replace(base+view, "14", "13", 1), strings.Replace(base+view, "true", "1", 1)} {
		if _, err := ParseManifest([]byte(bad)); err == nil {
			t.Fatal("accepted invalid sidebar command", bad)
		}
	}
}

func TestWebViewIcons(t *testing.T) {
	const base = `{"id":"pond.tools","name":"Tools","version":"1.0.0","api":16,"main":"main.ts","commands":{"show":{"title":"Show"}},"webviews":{"chat":{"title":"Chat","entry":"chat.html","icon":"`
	for _, name := range []string{"branch", "assets/chat.png", "../chat.png", "https://example.test/a.png", "unknown", "bad.svg"} {
		data := base + name + `"}}}`
		_, err := ParseManifest([]byte(data))
		if (err == nil) != (name == "branch" || name == "assets/chat.png") {
			t.Error(name, err)
		}
		if _, err := ParseManifest([]byte(strings.Replace(data, "16", "15", 1))); err == nil {
			t.Error("allowed in API 15", name)
		}
	}
}
