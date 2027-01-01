package main

import (
	"slices"
	"strconv"
	"strings"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/markup"
)

const (
	firstListing       setting = firstExtension + 1<<17
	listingButtonWidth         = 124
)

type discoveryPage struct {
	expanded string
	detail   string
	copied   string
	back     position
	lines    markup.Document
	zoom     setting // expanded gallery thumbnail
	loading  <-chan markup.Document
	readme   *markdownLayout
}

func (s *settingsPage) browsing() bool {
	return s.group == extensionsSettings && s.discovery.detail == ""
}

func (a *app) showListing(id string) {
	s := a.settings
	a.stopScroll()
	if id == "" {
		s.scroll = s.discovery.back
	} else {
		s.discovery.back, s.scroll = s.scroll, 0
	}
	s.focus = 0
	s.controls = nil
	s.discovery = discoveryPage{detail: id, expanded: s.discovery.expanded, back: s.discovery.back}
	a.paint = true
}

func (a *app) listingAction(e listing) string {
	if !extbridge.Supports(e.API) {
		return "Incompatible"
	}
	if v := a.extensions.byID(e.ID); v != nil {
		if !e.sameRepo(v) {
			return "Other source"
		}
		if e.update(v) {
			return "Update"
		}
		return "Installed"
	}
	return "Install"
}

func (a *app) installListing(e listing) {
	want := e.Entry
	switch a.listingAction(e) {
	case "Update":
		want.Repository = a.extensions.byID(e.ID).source.URL
	case "Install":
	default:
		return
	}
	a.installVersion(want)
}

func (a *app) listingButton(e listing, id setting, b box) {
	label := a.listingAction(e)
	if label != "Install" && label != "Update" {
		a.noteRight(b.x+b.w, b.y+b.h/2+5, label, a.dim)
		return
	}
	a.extensionActionButton(b, id, iconDownload, label, primaryAction)
}

type extensionGroup int

const (
	availableUpdate extensionGroup = iota
	alreadyInstalled
	notInstalled
)

type extensionMatch struct {
	group extensionGroup
	index int // stable index into installed or catalog.entries, independent of the filter
}

func (row extensionMatch) focus(a *app) setting {
	if row.group == notInstalled {
		return firstListing + 2*setting(row.index)
	}
	id := firstInstalled + setting(row.index)*extensionControls
	if row.group == availableUpdate {
		return id + updateControl
	}
	v := a.extensions.installed[row.index]
	if a.extensions.catalog.byID[v.ID].sameRepo(v) {
		return id + detailsControl
	}
	return id + expandControl
}

func (a *app) matchingListings() []extensionMatch {
	x := &a.extensions
	var words []string
	if a.settings != nil {
		words = strings.Fields(strings.ToLower(a.settings.keys.filter.text))
	}
	matches := func(text string) bool {
		return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
	}
	rows := make([]extensionMatch, 0, len(x.installed)+len(x.catalog.entries))
	var installed []extensionMatch
	seen := make(map[string]bool, len(x.installed))
	for i, v := range x.installed {
		seen[v.ID] = true
		e := x.catalog.byID[v.ID]
		if len(words) > 0 {
			search := strings.ToLower(strings.Join([]string{v.Name, v.ID, v.Author, v.Description, v.source.URL, strings.Join(v.Categories, " ")}, " "))
			if e.sameRepo(v) {
				search += " " + e.search
			}
			if !matches(search) {
				continue
			}
		}
		if e.update(v) {
			rows = append(rows, extensionMatch{availableUpdate, i})
		} else {
			installed = append(installed, extensionMatch{alreadyInstalled, i})
		}
	}
	rows = append(rows, installed...)
	for i := range x.catalog.entries {
		e := &x.catalog.entries[i]
		if !seen[e.ID] && matches(e.search) {
			rows = append(rows, extensionMatch{notInstalled, i})
		}
	}
	return rows
}

func (a *app) extensionToolbar(c settingsColumn, count int) {
	s := a.settings
	k := &s.keys
	h := a.filterHeight()
	install := box{c.x + c.w - 134, c.y, 134, h}
	field := box{c.x, c.y, c.w - 134 - c.gap(), h}
	k.filterTop = s.top() - 8
	k.filterBox = box{field.x + 36, field.y + 3, field.w - 84, field.h - 6}
	a.control(extensionFilter, field)
	focused := s.focus == extensionFilter && a.picker == nil
	edge := a.border
	if focused {
		edge = a.blue
	}
	a.well(field, actionRadius, edge, focused)
	a.icon(iconSearch, field.x+19, field.y+h/2, a.dim)
	a.inputBox(&k.filter, k.filterBox, "Search extensions", focused)
	a.noteRight(field.x+field.w-14, field.y+h/2+4, strconv.Itoa(count), a.dim)
	a.extensionActionButton(install, installMenuSetting, iconPlus, "Install…", plainAction)
}

// Measurement and painting walk the same ordered rows. Search and scroll
// never change which installed package a permission or uninstall action targets.
func (a *app) extensionOverview(c settingsColumn, paint bool) int {
	top := c.y
	rows := a.matchingListings()
	x := &a.extensions
	if paint {
		a.extensionToolbar(c, len(rows))
	}
	c.y += a.extensionsTop()
	note := ""
	switch {
	case !a.desktopExtensions():
		note = "Extensions are unavailable in SSH projects"
	case x.catalog.unavailable:
		note = "Official registry unavailable"
		if len(x.catalog.entries) > 0 {
			note += " · showing cached listings"
		}
	}
	if note != "" {
		if paint {
			a.note(c.x, c.y+12, note, a.dim)
		}
		c.y += 28
	}
	for _, problem := range x.problems {
		if paint {
			a.badge(c.x+8, c.y, 8, iconWarning, a.red)
		}
		for _, line := range a.extensionProblem(problem, c) {
			if paint {
				a.note(c.x+24, c.y+4, line, a.red)
			}
			c.y += extensionLine
		}
	}
	if len(rows) == 0 {
		if paint && !x.catalog.refreshing {
			a.text(c.x, c.y+24, "No matching extensions", a.dim)
		}
		return c.y - top + 48
	}
	for n, row := range rows {
		if n == 0 || rows[n-1].group != row.group {
			if n != 0 {
				c.y += 12
			}
			if paint {
				title := [...]string{"Updates", "Installed", "Available"}[row.group]
				a.prepareMarkdownFonts()
				left := a.label(&a.markdownFonts.section, c.x, c.y+a.extensionPx(21), title, a.fg) + 12
				if row.group != notInstalled && a.session != nil && a.root != "" && a.desktopExtensions() {
					end := a.noteRight(c.x+c.w-14, c.y+a.extensionPx(20), "Allow in this project", a.dim)
					if left < end-12 {
						a.topLine(left, c.y+a.extensionPx(14), end-left-12, a.border)
					}
				} else if left < c.x+c.w {
					a.topLine(left, c.y+a.extensionPx(14), c.x+c.w-left, a.border)
				}
			}
			c.y += a.extensionPx(28) + 10
		}
		if row.group == notInstalled {
			c.y += a.listingCard(c, x.catalog.entries[row.index], row.focus(a), paint) + 12
		} else {
			v := x.installed[row.index]
			if a.settings == nil || a.settings.discovery.expanded != v.ID {
				h := max(66, a.extensionPx(46)+19)
				if paint {
					a.installedSummary(c, row.index, v, h, row.group == availableUpdate)
				}
				c.y += h
				continue
			}
			t := a.extensionRow(v, c)
			if paint {
				a.installedRow(c, row.index, v, t, row.group == availableUpdate)
			}
			c.y += t.height()
		}
	}
	return c.y - top
}

func (a *app) extensionCard(card box, id setting) {
	shade := uint8(13)
	if id != 0 && a.control(id, card) {
		shade = 22
		if a.settings.pressed == id {
			shade = 28
		}
	}
	a.rounded(card, 12, a.bg.mix(a.fg, shade))
}
