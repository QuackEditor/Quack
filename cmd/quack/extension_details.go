package main

import (
	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/registry"
)

const firstReadmeLink setting = firstExtension + 1<<18
const expandedScreenshot setting = firstReadmeLink - 1
const firstScreenshot setting = expandedScreenshot - extbridge.MaxScreenshots

func (a *app) extensionLinkURL(id setting) string {
	if id >= firstInstalled && id < firstListing && (id-firstInstalled)%extensionControls == sourceControl {
		i := int((id - firstInstalled) / extensionControls)
		if i < len(a.extensions.installed) {
			v := a.extensions.installed[i]
			if !a.extensions.catalog.byID[v.ID].sameRepo(v) && registry.WebLink(v.source.URL) {
				return v.source.URL
			}
		}
		return ""
	}
	d := &a.settings.discovery
	e := a.extensions.catalog.byID[d.detail]
	switch id {
	case repoDetail:
		return e.WebURL()
	case issuesDetail:
		return e.Issues
	}
	if i := int(id - firstReadmeLink); d.readme != nil && i >= 0 && i < len(d.readme.links) {
		return d.readme.links[i].url
	}
	return ""
}

func (a *app) detailLink(x, y int, id setting, label string) int {
	font := &a.markdownFonts.strong
	w := a.width(font, label)
	b := box{x, y, w + 24, a.extensionPx(26)}
	if a.control(id, b) {
		a.fill(x, y+a.extensionPx(18)+3, w, 1, a.blue)
	}
	a.label(font, x, y+a.extensionPx(18), label, a.blue)
	a.icon(iconExternal, x+w+13, y+b.h/2, a.blue)
	return x + b.w + 18
}

func (a *app) listingDetails(c settingsColumn, paint bool) int {
	d := &a.settings.discovery
	e, ok := a.extensions.catalog.byID[d.detail]
	if !ok {
		if paint {
			a.text(c.x, c.y+21, "Listing unavailable", a.dim)
			a.extensionActionButton(box{c.x + c.w - 110, c.y, 110, 32}, backListing, iconBack, "Back", plainAction)
		}
		return 48
	}
	top := c.y
	c.y += a.listingCard(c, e, 0, paint)
	if len(e.Screenshots) > 0 {
		if paint {
			a.label(&a.markdownFonts.minor, c.x, c.y+24+a.extensionPx(18), "Screenshots", a.fg)
		}
		c.y += 36 + a.extensionPx(24)
		c.y += a.screenshotGallery(c, e, paint) + 18
	}
	if e.ReadmeMarkdown != "" && d.lines == nil {
		if d.loading == nil {
			d.loading = loadReadme(a.extensions.catalog.ctx, e.Entry)
		}
		return c.y - top
	}
	if e.ReadmeMarkdown != "" || e.Readme != "" {
		if d.lines == nil {
			d.lines = e.PlainReadmeLines()
		}
		c.y += 16
		if l := d.readme; l == nil || l.fonts != a.markdownFonts || l.width != c.w || l.palette != a.palette || a.imagesReady(l) {
			d.readme = a.layoutMarkdown(e.BindReadmeImages(d.lines), c.w)
		}
		if paint {
			hot := 0
			for i, link := range d.readme.links {
				if a.control(firstReadmeLink+setting(i), box{c.x + link.x, c.y + link.y, link.w, link.h}) {
					hot = i + 1
				}
			}
			a.drawMarkdown(d.readme, c.x, c.y, cursor{}, hot)
		}
		c.y += d.readme.height
	}
	return c.y - top
}

// Reserve three columns even for a single thumbnail. On narrow windows,
// wrap the gallery and start each row below its tallest image.
func (a *app) screenshotGallery(c settingsColumn, e listing, paint bool) int {
	const gap = 12
	cols := clamp((c.w+gap)/(170+gap), 1, extbridge.MaxScreenshots)
	width := max(1, (c.w-(cols-1)*gap)/cols)
	top, row := c.y, 0
	shots := e.Screenshots
	zoom := a.settings.discovery.zoom
	for i, hash := range shots {
		if i > 0 && i%cols == 0 {
			c.y += row + gap
			row = 0
		}
		thumb := c
		thumb.x, thumb.w = c.x+i%cols*(width+gap), width
		h := a.listingScreenshot(e, hash, thumb, false)
		row = max(row, h)
		if paint {
			id := firstScreenshot + setting(i)
			b := box{thumb.x, thumb.y, width, h}
			if a.control(id, b) || zoom == id {
				a.focusRing(b, 0)
			}
			a.listingScreenshot(e, hash, thumb, true)
		}
	}
	c.y += row
	if i := int(zoom - firstScreenshot); i >= 0 && i < len(shots) {
		c.y += gap
		h := a.listingScreenshot(e, shots[i], c, paint)
		if paint {
			a.control(expandedScreenshot, box{c.x, c.y, c.w, h})
		}
		c.y += h
	}
	return c.y - top
}

// A zero card ID is the expanded, non-clickable card on the detail page.
func (a *app) listingCard(c settingsColumn, e listing, id setting, paint bool) int {
	a.prepareMarkdownFonts()
	f := a.markdownFonts
	detail := id == 0
	px := a.extensionPx
	metaStep, bodyStep := px(21), px(24)
	pad, iconSize, step, titleFont := 16, 48, px(26), &f.section
	action := id + 1
	if detail {
		pad, iconSize, step, titleFont = 20, 60, px(36), &f.title
		action = installDetail
	}
	x, y, width := c.x+pad, c.y+pad, c.w-2*pad
	button := box{x + width - listingButtonWidth, y, listingButtonWidth, 32}
	titleX := x + iconSize + 12
	titleW := button.x - titleX - 12
	stacked := titleW < 190
	if stacked {
		titleW = x + width - titleX
	}
	title := a.wrapExtension(titleFont, e.Name, titleW)
	meta := a.wrapExtension(&f.meta, e.CardByline(detail), titleW)
	headerH := max(iconSize, len(title)*step+len(meta)*metaStep+3)
	if stacked {
		button.y = y + headerH + 12
	}
	if detail {
		headerH = max(headerH, button.y-y+72)
	} else if !stacked {
		button.y += (headerH - button.h) / 2
	} else {
		headerH = button.y - y + button.h
	}
	descY := y + headerH + 12
	var description []string
	if e.Description != "" {
		description = a.wrapExtension(&f.body, e.Description, width)
		if !detail && len(description) > 2 {
			description = []string{description[0], a.fitLabel(&f.body, description[1]+" "+description[2]+"…", width, ellipsisEnd)}
		}
	}
	tagsY := descY + len(description)*bodyStep
	if len(description) > 0 && (detail || len(e.Categories) > 0) {
		tagsY += 12
	}
	badges, right, h := a.categoryPills(&f.meta, e.Categories, x, tagsY, width)
	bottom := tagsY + h
	if len(description) == 0 && h == 0 && !detail {
		bottom -= 12
	}
	var infoX int
	var stats []string
	if detail {
		info := e.CardStats()
		infoX = x + width - a.width(&f.meta, info)
		if h >= metaStep && right+6 <= infoX {
			stats = []string{info}
		} else {
			infoX = x
			stats = a.wrapExtension(&f.meta, info, width)
			if h > 0 {
				bottom += 10
			}
			bottom += metaStep * len(stats)
		}
	}
	footerY := bottom + 30
	footerH := max(26, px(26))
	var provenance string
	var provenanceW int
	var tight bool
	height := bottom + pad - c.y
	if detail {
		provenance = e.provenance() + " · " + e.Commit[:min(10, len(e.Commit))]
		provenanceW = a.width(&f.meta, provenance)
		links := a.width(&f.strong, "Repository") + 42
		if e.Issues != "" {
			links += a.width(&f.strong, "Issues") + 42
		}
		tight = width < links+26+provenanceW
		height = footerY + footerH + pad - c.y
		if tight {
			height += footerH + 6
		}
	}
	if !paint {
		return height
	}
	card := box{c.x, c.y, c.w, height}
	if !detail && (c.y+height < a.barHeight() || c.y > a.h) {
		s := a.settings
		s.controls = append(s.controls, settingControl{card, id})
		if extbridge.Supports(e.API) {
			s.controls = append(s.controls, settingControl{button, action})
		}
		return height
	}
	a.extensionCard(card, id)
	tile := box{x, y, iconSize, iconSize}
	a.rounded(tile, 12, a.bg.mix(a.fg, 24))
	a.listingImage(tile, e.source, e.Icon)
	baseline := y + step - px(5)
	for _, line := range title {
		a.label(titleFont, titleX, baseline, line, a.fg)
		baseline += step
	}
	baseline = y + len(title)*step + px(19)
	for _, line := range meta {
		a.label(&f.meta, titleX, baseline, line, a.dim)
		baseline += metaStep
	}
	if detail && a.listingAction(e) == "Installed" {
		a.extensionActionButton(button, uninstallDetail, iconTrash, "Uninstall", dangerAction)
	} else {
		a.listingButton(e, action, button)
	}
	for i, line := range description {
		a.label(&f.body, x, descY+px(18)+i*bodyStep, line, a.fg)
	}
	a.drawCategoryPills(&f.meta, e.Categories, badges)
	if !detail {
		return height
	}
	button.y += 40
	a.extensionActionButton(button, backListing, iconBack, "Back", plainAction)
	for i, line := range stats {
		a.label(&f.meta, infoX, bottom-px(6)-(len(stats)-1-i)*metaStep, line, a.dim)
	}
	a.topLine(x, footerY-14, width, a.border)
	linkY := footerY + (footerH-px(26))/2
	next := a.detailLink(x, linkY, repoDetail, "Repository")
	if e.Issues != "" {
		a.detailLink(next, linkY, issuesDetail, "Issues")
	}
	at, baseline := x+width-provenanceW-26, footerY+footerH/2+px(5)
	if tight {
		at, baseline = x, baseline+footerH+6
	}
	fg, icon := a.dim, iconClipboard
	if a.control(copyCommitDetail, box{at, baseline - px(5) - footerH/2, provenanceW + 26, footerH}) {
		fg = a.blue
	}
	if a.settings.discovery.copied == e.Commit {
		icon, fg = iconCheck, a.teal
	}
	a.label(&f.meta, at, baseline, provenance, fg)
	a.icon(icon, at+provenanceW+15, baseline-px(5), fg)
	return height
}

func (a *app) categoryPills(font *face, categories []string, x, y, width int) ([]box, int, int) {
	var badges []box
	right, h := x, 0
	height := a.extensionPx(25)
	for _, category := range categories {
		w := min(width, a.width(font, category)+20)
		if right+w > x+width {
			y += height + 7
			right = x
		}
		badges = append(badges, box{right, y, w, height})
		right += w + 7
		h = y - badges[0].y + height
	}
	return badges, right, h
}

func (a *app) drawCategoryPills(font *face, categories []string, badges []box) {
	for i, b := range badges {
		a.rounded(b, a.extensionPx(10), a.teal.opacity(25))
		a.label(font, b.x+10, b.y+a.extensionPx(17), a.fitName(font, categories[i], b.w-20), a.teal)
	}
}
