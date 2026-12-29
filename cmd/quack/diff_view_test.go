package main

import (
	"slices"
	"testing"
	"time"
)

func TestDiffViews(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a, p := stackedApp()
	pick := func(view diffView) {
		t.Helper()
		b := a.diffViewBox(view)
		a.mouse(event{kind: evDown, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
		a.mouse(event{kind: evUp, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
		a.bindEditor()
		if got := a.currentDiffView(); got != view {
			t.Fatal("picked", view, "got", got)
		}
	}
	// A choice the window wouldn't make sticks at every size.
	pick(splitView)
	if p.stacked || a.prefs.DiffLayout != splitLayout {
		t.Fatal("narrow window ignored Split", a.prefs.DiffLayout)
	}
	// Picking its default hands the layout back to the window.
	pick(unifiedView)
	if a.prefs.DiffLayout != "" {
		t.Fatal("default stayed pinned", a.prefs.DiffLayout)
	}
	a.w = 1700
	a.bindEditor()
	if a.currentDiffView() != splitView {
		t.Fatal("wide window kept one column")
	}
	pick(unifiedView)
	pick(gutterView)
	if !a.prefs.GitGutter || a.prefs.DiffLayout != unifiedLayout {
		t.Fatal("Gutter forgot the layout", a.prefs.DiffLayout)
	}
	pick(splitView)
	if a.prefs.GitGutter || a.prefs.DiffLayout != "" {
		t.Fatal("Split left Gutter on", a.prefs.DiffLayout)
	}
}

func TestStageButton(t *testing.T) {
	a := gitTreeApp(t)
	a.h = 600
	a.toggleGitView()
	work, staged := a.sidebarPanes()
	for _, pane := range []sidebarPane{work, staged} {
		buttons := 0
		for i := 0; i < pane.count; i++ {
			e := a.entries[pane.first+i]
			b := a.stageBox(pane.scrollList, i)
			if pane.index(b.y) != i || pane.index(b.y+b.h-1) != i {
				t.Fatal("button leaves its row", i, b)
			}
			if a.canStageRow(e) {
				buttons++
			} else if !e.dir {
				t.Fatal("no button for", e.name)
			}
		}
		if buttons == 0 {
			t.Fatal("no files to stage or unstage")
		}
	}
	// The second half of a double-click lands on the next file.
	for i := 0; i < work.count; i++ {
		if a.canStageRow(a.entries[work.first+i]) {
			b := a.stageBox(work.scrollList, i)
			a.mouse(event{kind: evDown, button: 1, clicks: 2, x: b.x + 4, y: b.y + 4})
			if a.gitJob != nil || a.pendingStage != nil {
				t.Fatal("double-click staged another file")
			}
			break
		}
	}
	a.git.paths["conflict"] = gitMark{kind: gitConflict}
	if a.canStageRow(entry{name: "conflict"}) {
		t.Fatal("offered to stage a conflict")
	}
}

func TestGuestTab(t *testing.T) {
	a := scrollApp()
	prepareStatusPainter(a)
	a.files, a.italic = a.small, a.small
	for _, w := range []int{520, 960, 1600} {
		a.w = w
		space := a.w - a.Width - 150
		a.review = nil
		if a.layoutGuest(space); a.guest.w != 0 {
			t.Fatal("guest tab over an open file", a.guest)
		}
		a.review = &gitReview{item: entry{name: "docs/guide.md", staged: true}, cancel: func() {}}
		a.layoutGuest(space)
		a.animateTabs(a.tabRow.last.Add(tabResizeTime))
		end := a.layoutGuest(space)
		if a.guest.w == 0 || a.guest.x < a.Width || a.guest.x+a.guest.w != a.Width+end || end > space {
			t.Fatal("guest tab out of place", w, a.guest, end, space)
		}
	}
	b := a.guestClose()
	a.guestPress(event{kind: evDown, button: 1, x: b.x + 4, y: b.y + 4})
	if a.review != nil || len(a.Tabs) != 1 {
		t.Fatal("closing the guest left it open or closed a real tab")
	}
}

func TestGuestTabCollapse(t *testing.T) {
	const space = 500
	a := tabApp(t, space)
	prepareStatusPainter(a)
	a.files, a.italic = a.small, a.small
	a.w = a.Width + 700
	r := &a.tabRow
	for _, reopen := range []bool{false, true} {
		a.review = &gitReview{item: entry{name: "docs/guide.md", staged: true}, cancel: func() {}}
		a.layoutGuest(space)
		opened := r.last
		a.animateTabs(opened.Add(tabResizeTime / 2))
		a.layoutGuest(space)
		half := a.guest.w
		a.animateTabs(opened.Add(tabResizeTime))
		a.layoutGuest(space)
		open := a.guest
		if half <= tabOverlap || half >= open.w {
			t.Fatal("guest did not expand smoothly", half, open)
		}
		b := a.guestClose()
		a.guestPress(event{kind: evDown, button: 1, x: b.x + 4, y: b.y + 4})
		a.layoutGuest(space)
		if a.guest.w != 0 || r.guest.box != open || r.last.IsZero() {
			t.Fatal("guest did not start collapsing in place", open, r.guest)
		}
		start := r.guest.start
		a.animateTabs(start.Add(tabResizeTime / 2))
		end := a.layoutGuest(space)
		if g := r.guest; g.w <= tabOverlap || g.w >= open.w || g.x+g.w != a.Width+end || r.last.IsZero() {
			t.Fatal("guest did not collapse smoothly", open, g)
		}
		a.drawClosingGuest()
		if reopen {
			a.review = &gitReview{item: entry{name: "docs/guide.md", staged: true}, cancel: func() {}}
			if a.layoutGuest(space); a.guest != open || !r.guest.start.IsZero() {
				t.Fatal("reopened guest kept collapsing", a.guest)
			}
			continue
		}
		for i := 0; i < 20 && !r.last.IsZero(); i++ {
			a.animateTabs(r.last.Add(50 * time.Millisecond))
			end = a.layoutGuest(space)
		}
		if r.guest != (closingGuest{}) || !r.last.IsZero() || end != r.extent {
			t.Fatal("collapse did not settle", r.guest)
		}
	}
}

func TestCommitLayout(t *testing.T) {
	a := gitTreeApp(t)
	prepareStatusPainter(a)
	a.files = a.small
	a.toggleGitView()
	for _, w := range []int{180, 240, 280, 320} {
		for h := 260; h < 900; h += 40 {
			a.Width, a.h = w, h
			for _, text := range []string{"", "one line", "a\nb\nc\nd\ne\nf\ng\nh"} {
				a.commit.set(text)
				l := a.commitLayout()
				bottom := a.contentBottom()
				if l.field.y-13+l.height != bottom || l.button.y+l.button.h > bottom || l.button.x+l.button.w > w {
					t.Fatal("commit controls leave the sidebar", w, h, l)
				}
				if l.button.x < l.field.x+l.field.w {
					t.Fatal("button covers the message", w, h, l)
				}
				if f, b := l.frame, l.button; b.x < f.x || b.y < f.y || b.x+b.w >= f.x+f.w || b.y+b.h >= f.y+f.h {
					t.Fatal("button leaves the frame", w, h, l)
				}
				if h == 860 && l.visible < 2 {
					t.Fatal("tall window kept the message on one line", w, h, l)
				}
			}
		}
	}
	// Scrolling a message shorter than its field stays put.
	a.commit.set("short")
	l := a.commitLayout()
	a.mouse(event{kind: evWheel, x: l.field.x + 4, y: l.field.y + 4, dy: -3})
	if a.commit.top != 0 {
		t.Fatal("scrolled past a short message", a.commit.top)
	}
}

// Switching views must not change the heading or its buttons.
func TestComparisonHeadings(t *testing.T) {
	a := gitTreeApp(t)
	prepareStatusPainter(a)
	a.w, a.h = 1000, 500
	a.review = &gitReview{item: entry{name: "a.go", staged: true}, reviewData: reviewData{lines: []reviewLine{{sign: ' '}}}}
	overviewGlyphs(a)
	for _, dpi := range []scale{1, 1.25, 1.5, 163.0 / 96, 2} {
		a.scale = dpi
		a.list = nil
		a.full()
		close := a.revisionClose()
		a.mx, a.my = close.x+3, close.y+3
		a.drawReview()
		bottom := a.barHeight() + revisionBar
		x, y := a.px(a.Width), a.px(bottom)
		line := quad{uint16(x), uint16(y - 1), uint16(a.px(a.w) - x), 1, -1, 0, a.border}
		face := a.drawRect(close)
		hover := quad{uint16(face.x), uint16(face.y), uint16(face.w), uint16(face.h), -1, 0, a.toolHover()}
		hoverIndex := slices.Index(a.list, hover)
		if a.reviewList().header != bottom || face.y+face.h != y || hoverIndex < 0 || slices.Index(a.list, line) <= hoverIndex {
			t.Fatalf("scale %v: expected full-height hover with a one-pixel divider painted over it", dpi)
		}
	}
	for view := range diffViews {
		b := a.diffViewBox(diffView(view))
		if !a.overHeadingButton(b.x+3, b.y+3) || a.overHeadingButton(a.Width+20, b.y+3) {
			t.Fatal("wrong pointer over the view buttons", view)
		}
	}
	a.review.lines = nil
	if b := a.diffViewBar(); a.overHeadingButton(b.x+3, b.y+3) {
		t.Fatal("pointer over hidden buttons")
	}
}

func TestDiffViewsFillHeading(t *testing.T) {
	a := scrollApp()
	x := a.diffViewBar().x
	for view := range diffViews {
		b := a.diffViewBox(diffView(view))
		if b.x != x || b.y != a.barHeight() || b.h != revisionBar {
			t.Fatal("margin around a view button", view, b)
		}
		x += b.w
	}
	if c := a.revisionClose(); x != c.x || c.x+c.w != a.w || c.h != revisionBar {
		t.Fatal("margin before the close button", x)
	}
}
