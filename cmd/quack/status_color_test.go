package main

import (
	"path/filepath"
	"testing"
)

func TestStatusColorContrast(t *testing.T) {
	colors := append([]ink(nil), statusSwatches[:]...)
	for hue := range 360 {
		bg := rainbow(projectHues[:], hue, 360)
		if contrast(bg, 0xffffff) < 6 {
			t.Fatalf("automatic color #%06X is too light", bg)
		}
		colors = append(colors, bg)
	}
	for i := range themes {
		for _, bg := range colors {
			p := readableStatus(&themes[i], bg)
			for _, fg := range []ink{p.fg, p.dim, p.muted, p.blue, p.teal, p.purple, p.green, p.gold, p.red, p.gitNew, p.gitChanged} {
				if p.top != bg || contrast(fg, bg) < 4.5 || contrast(fg, p.hover) < 4.5 {
					t.Fatalf("%s: #%06X on #%06X (hover #%06X)", p.name, fg, bg, p.hover)
				}
			}
		}
	}
}

func TestStatusColorPicker(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := previewApp(t)
	a.w, a.h = 540, 300
	prepareStatusPainter(a)
	theme := a.palette
	if a.statusColorMode() != "Off" || a.statusPalette() != theme {
		t.Fatal("color should be opt-in")
	}
	a.toggleSettings()
	a.changeSetting(autoStatusColor)
	a.toggleSettings()
	p, err := loadPreferences()
	must(t, err)
	auto := projectColor(filepath.Base(a.root))
	if !p.AutoStatusColor || a.statusPalette().top != auto {
		t.Fatal("missing automatic project color")
	}
	open := func() statusMenuLayout {
		a.drawStatus()
		b := a.status.color
		if b.w == 0 || b.x+b.w != a.status.keyboard.x || a.palette != theme {
			t.Fatal("expected palette button immediately left of keyboard and unchanged editor theme")
		}
		a.clickAt(b.x+10, b.y+10)
		a.drawStatus()
		l := a.statusLayout()
		if a.status.menu != statusColor || l.panel.y < 0 || l.panel.x+l.panel.w > a.w || l.panel.y+l.panel.h > a.contentBottom() {
			t.Fatal("picker missing or out of bounds", l.panel)
		}
		return l
	}
	layout := open()
	mode := layout.buttons[colorMode]
	for _, enabled := range []bool{false, true} {
		a.clickAt(mode.x+5, mode.y+5)
		p, err := loadPreferences()
		must(t, err)
		want := theme.top
		if enabled {
			want = auto
		}
		if p.AutoStatusColor != enabled || a.status.menu != statusColor || a.statusPalette().top != want {
			t.Fatalf("picker toggle failed for automatic=%t", enabled)
		}
	}
	grid := layout.buttons[colorGrid]
	a.mouse(event{kind: evMouse, x: grid.x + 2, y: grid.y + 2})
	if a.statusPalette().top != statusSwatches[0] || a.StatusColor != nil {
		t.Fatal("preview should not change the project")
	}
	press(a, "Escape", 0)
	if a.statusPalette().top != auto {
		t.Fatal("preview survived Escape")
	}
	a.open("a.go")
	grid = open().buttons[colorGrid]
	a.clickAt(grid.x+grid.w-1, grid.y+grid.h-1)
	if a.status.menu != 0 || a.StatusColor == nil || *a.StatusColor != 0 {
		t.Fatal("black must be a valid manual color")
	}
	reopen := func() {
		root := a.root
		a.session.close()
		s, err := openSession(root)
		must(t, err)
		a.session = s
		a.activate(s.Active)
	}
	reopen()
	if a.statusColorMode() != "Manual" || a.statusPalette().top != 0 {
		t.Fatal("picked color should switch to manual and survive reopening")
	}
	mode = open().buttons[colorMode]
	a.clickAt(mode.x+5, mode.y+5)
	if a.statusColorMode() != "Automatic" || a.statusPalette().top != auto {
		t.Fatal("automatic should take priority over a saved color")
	}
	a.clickAt(mode.x+5, mode.y+5)
	if a.statusColorMode() != "Manual" || a.statusPalette().top != 0 {
		t.Fatal("disabling automatic should restore the saved color")
	}
	press(a, "Left", 0)
	press(a, "Space", 0)
	a.typed(" ")
	checkText(t, a, "hello world\n")
	if a.statusPalette().top != statusSwatches[len(statusSwatches)-2] {
		t.Fatal("keyboard choice did not stick")
	}
	reset := open().buttons[colorReset]
	a.clickAt(reset.x+5, reset.y+5)
	must(t, a.persist())
	reopen()
	if a.statusColorMode() != "Off" || a.statusPalette().top != theme.top {
		t.Fatal("reset did not restore theme color")
	}
}

func TestStatusColorByName(t *testing.T) {
	a := scrollApp()
	prepareStatusPainter(a)
	a.prefs.AutoStatusColor = true
	a.root = filepath.Join("work", "ocean")
	ocean := a.statusPalette().top
	a.root = filepath.Join("work", "forest")
	if a.statusPalette().top == ocean {
		t.Fatal("distinct example names should have different colors")
	}
	a.root = filepath.Join("another", "ocean")
	if a.statusPalette().top != ocean {
		t.Fatal("the parent directory changed the color")
	}
	a.root = "ssh://example/remote/ocean"
	a.remote = &sshProject{root: "/remote/ocean", title: "ocean · SSH · example"}
	if a.statusPalette().top != ocean {
		t.Fatal("the SSH host changed the color")
	}
}
