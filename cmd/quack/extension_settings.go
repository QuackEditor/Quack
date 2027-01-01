package main

import (
	"os"
	"slices"

	"github.com/QuackEditor/Quack/internal/registry"
	"golang.org/x/image/font"
)

// The Extensions group of Settings. The first controls load and install,
// then every extension has some of its own.
const (
	installMenuSetting setting = firstExtension + iota
	extensionFilter
	backListing
	installDetail
	uninstallDetail
	repoDetail
	issuesDetail
	copyCommitDetail
	firstInstalled
)

const (
	allowControl setting = iota
	removeControl
	updateControl
	permissionsControl
	detailsControl
	sourceControl
	expandControl
	extensionControls
)

const (
	extensionLine = 20
	extensionEnd  = 66 // controls and space below the card
)

type extensionWrap struct {
	face  font.Face
	text  string
	width int
}

// Settings measures its rows on every frame, so keep the wrapped lines.
func (a *app) wrapExtension(f *face, text string, width int) []string {
	x := &a.extensions
	key := extensionWrap{f.Face, text, width}
	lines, ok := x.wraps[key]
	if !ok {
		if x.wraps == nil || len(x.wraps) > 500 {
			x.wraps = make(map[extensionWrap][]string)
		}
		lines = a.wrapLabel(f, text, max(1, width))
		x.wraps[key] = lines
	}
	return lines
}

// The text of an extension in Settings, all of it.
type extensionLines struct {
	step        int
	name        []string
	about       string // beside the name, or empty if it is in the notes
	categories  []string
	badges      []box
	badgeHeight int
	notes       []string
	top         int // top padding
	extra       int // narrow window or changed permissions
	width       int
}

const (
	extensionButton = 136
	extensionGap    = 10 // between the name and the version
)

type extensionAction struct {
	label string
	id    setting
}

// The buttons of an extension, from the right.
func (a *app) extensionButtons(v *installedExtension) []extensionAction {
	list := []extensionAction{{"Permissions", permissionsControl}}
	if v.linked {
		return append([]extensionAction{{"Unload", removeControl}}, list...)
	}
	if v.source.URL != "" {
		e := a.extensions.catalog.byID[v.ID]
		if e.update(v) || !e.sameRepo(v) && !a.extensions.catalog.delisted[v.ID] {
			list = append([]extensionAction{{"Update", updateControl}}, list...)
		}
		return append([]extensionAction{{"Uninstall", removeControl}}, list...)
	}
	return list
}

// Pure data packs are available as soon as the user installs them.
func (a *app) canGrantExtension(v *installedExtension) bool {
	return a.session != nil && a.root != "" && !a.Restricted && a.desktopExtensions() && (v.Main != "" || len(v.LanguageServers) > 0)
}

func (a *app) extensionRow(v *installedExtension, c settingsColumn) (t extensionLines) {
	a.prepareMarkdownFonts()
	f := a.markdownFonts
	t.step = a.extensionPx(24)
	t.top, t.width = 14, c.w-126
	if a.canGrantExtension(v) {
		if c.w < 245+len(a.extensionButtons(v))*(extensionButton+c.gap()) {
			t.extra = 42
		}
		if a.Extensions[v.ID] != "" && !a.extensionAllowed(v) {
			t.extra += 20
		}
	}
	e := a.extensions.catalog.byID[v.ID]
	about := "v" + v.Version
	if e.update(v) {
		about += " · v" + e.Version + " available"
	} else if v.source.URL != "" && !e.sameRepo(v) {
		about += " · " + v.source.short()
	}
	t.name = a.wrapExtension(&f.strong, extensionText(v.Name, 1000), t.width)
	if last := t.name[len(t.name)-1]; a.width(&f.strong, last)+extensionGap+a.width(&f.meta, about) <= t.width {
		t.about, about = about, ""
	}
	source := "Unlisted"
	author, categories := v.Author, v.Categories
	if e.sameRepo(v) {
		source = ""
		author, categories = e.Author, e.Categories
	} else if a.extensions.catalog.delisted[v.ID] {
		source = "Delisted · review before use"
	}
	if v.source.URL != "" && !e.sameRepo(v) {
		if !registry.WebLink(v.source.URL) {
			source += " · " + v.source.URL
		}
	} else if v.linked {
		source = "Local folder · " + v.dir
	}
	for _, s := range []string{about, author, extensionText(v.Description, 10000), source} {
		if s != "" {
			t.notes = append(t.notes, a.wrapExtension(&f.body, s, t.width)...)
		}
	}
	t.categories = categories
	t.badges, _, t.badgeHeight = a.categoryPills(&f.meta, categories, c.x+78, c.y+t.top+(len(t.name)+len(t.notes))*t.step+4, t.width)
	if t.badgeHeight > 0 {
		t.badgeHeight += 4
	}
	return t
}

func (t extensionLines) height() int {
	return t.top + max(54, (len(t.name)+len(t.notes))*t.step+t.badgeHeight) + extensionEnd + t.extra
}

func (a *app) extensionsTop() int { return a.filterHeight() + 20 }

func (a *app) extensionProblem(problem string, c settingsColumn) []string {
	return a.wrapExtension(&a.small, extensionText(problem, 1000), c.w-24)
}

func (a *app) extensionActionButton(b box, id setting, icon symbol, label string, kind actionKind) {
	fg := a.actionFace(b, actionRadius, kind, a.control(id, b), a.settings.pressed == id)
	a.iconLabel(b, icon, a.fitName(&a.ui, label, b.w-36), fg)
}

func (a *app) extensionsHeight(c settingsColumn) int {
	if a.settings != nil && a.settings.discovery.detail != "" {
		return a.listingDetails(c, false)
	}
	return a.extensionOverview(c, false)
}

func (a *app) extensionSettings(c settingsColumn) {
	if a.settings.discovery.detail != "" {
		a.listingDetails(c, true)
		return
	}
	a.extensionOverview(c, true)
}

// Keep the project switch and updates in view. The disclosure reveals
// the full description, source, permissions and removal actions.
func (a *app) installedSummary(c settingsColumn, i int, v *installedExtension, h int, update bool) {
	a.prepareMarkdownFonts()
	f := a.markdownFonts
	id := firstInstalled + setting(i)*extensionControls
	body := box{c.x, c.y, c.w, h - 6}
	mid := body.y + body.h/2
	if a.extensions.catalog.byID[v.ID].sameRepo(v) {
		a.extensionCard(body, id+detailsControl)
	} else {
		a.extensionCard(body, 0)
	}
	a.installedIcon(box{c.x + 14, mid - 20, 40, 40}, v)
	right := c.x + c.w - 96
	if a.canGrantExtension(v) {
		b := box{right, mid - 20, 52, 40}
		a.toggleSwitch(box{b.x + 8, mid - 10, 36, 20}, a.extensionAllowed(v), a.control(id, b), a.settings.pressed == id)
	}
	if update {
		right -= 116
		a.extensionActionButton(box{right, mid - 16, 108, 32}, id+updateControl, iconDownload, "Update", primaryAction)
	}
	left := c.x + 68
	width := right - left - 8
	y := mid - a.extensionPx(5)
	end := a.label(&f.strong, left, y, a.fitName(&f.strong, extensionText(v.Name, 1000), width), a.fg)
	if version := "v" + v.Version; end+extensionGap+a.width(&f.meta, version) <= left+width {
		a.label(&f.meta, end+extensionGap, y, version, a.dim)
	}
	note, color := extensionText(v.Description, 10000), a.dim
	if a.extensions.catalog.delisted[v.ID] {
		note, color = "Delisted · review before use", a.gold
	} else if a.canGrantExtension(v) && a.Extensions[v.ID] != "" && !a.extensionAllowed(v) {
		note, color = "Permissions changed · allow it again", a.gold
	}
	a.label(&f.body, left, y+a.extensionPx(22), a.fitName(&f.body, note, width), color)
	a.extensionDisclosure(c, mid, id+expandControl, iconDown)
}

func (a *app) extensionDisclosure(c settingsColumn, mid int, id setting, icon symbol) {
	b := box{c.x + c.w - 42, mid - 18, 36, 36}
	a.inlineIcon(b, icon, a.control(id, b), a.settings.pressed == id)
}

func (a *app) installedRow(c settingsColumn, i int, v *installedExtension, t extensionLines, update bool) {
	id := firstInstalled + setting(i)*extensionControls
	var details setting
	if a.extensions.catalog.byID[v.ID].sameRepo(v) {
		details = id + detailsControl
	}
	a.extensionCard(box{c.x, c.y, c.w, t.height() - 12}, details)
	a.extensionDisclosure(c, c.y+27, id+expandControl, iconUp)
	a.installedIcon(box{c.x + 14, c.y + t.top, 50, 50}, v)
	f := a.markdownFonts
	left, y := c.x+78, c.y+t.top+a.extensionPx(18)
	end := left
	for _, line := range t.name {
		end = a.label(&f.strong, left, y, line, a.fg)
		y += t.step
	}
	accent := a.dim
	if update {
		accent = a.teal
	}
	a.label(&f.meta, end+extensionGap, y-t.step, t.about, accent)
	for _, line := range t.notes {
		a.label(&f.body, left, y, line, a.dim)
		y += t.step
	}
	if a.extensionLinkURL(id+sourceControl) != "" {
		a.detailLink(left+a.width(&f.body, t.notes[len(t.notes)-1])+16, y-t.step-a.extensionPx(18), id+sourceControl, "Repository")
	}
	a.drawCategoryPills(&f.meta, t.categories, t.badges)
	actions := a.extensionButtons(v)
	width := min(extensionButton, (c.w-28+c.gap())/len(actions)-c.gap())
	bottom := c.y + t.height() - 56
	b := box{c.x + c.w - 14 - width, bottom, width, 32}
	for _, action := range actions {
		icon, kind := iconKey, plainAction
		switch action.id {
		case removeControl:
			icon, kind = iconTrash, dangerAction
			if v.linked {
				icon, kind = iconClose, plainAction
			}
		case updateControl:
			icon, kind = iconDownload, chosenAction(update)
		}
		a.extensionActionButton(b, id+action.id, icon, action.label, kind)
		b.x -= width + c.gap()
	}
	if a.canGrantExtension(v) {
		on := a.extensionAllowed(v)
		top := bottom - 4 - t.extra
		b := box{c.x + 14, top, 205, 40}
		a.toggleSwitch(box{b.x, b.y + 10, 36, 20}, on, a.control(id, b), a.settings.pressed == id)
		a.text(b.x+46, top+25, "Allow in this project", a.fg)
		if saved := a.Extensions[v.ID]; saved != "" && !on {
			a.note(c.x+14, top+48, "It has changed · Allow it again", a.gold)
		}
	}
}

func (a *app) changeExtensionSetting(id setting) {
	s := a.settings
	c := &a.extensions.catalog
	if id >= firstScreenshot && id < firstReadmeLink {
		if id == expandedScreenshot || s.discovery.zoom == id {
			s.discovery.zoom = 0
		} else {
			s.discovery.zoom = id
		}
		s.controls = nil
		a.paint = true
		return
	}
	if address := a.extensionLinkURL(id); address != "" {
		a.openWebLink(address)
		return
	}
	if id >= firstListing {
		i := int(id-firstListing) / 2
		if i < len(c.entries) {
			e := c.entries[i]
			if (id-firstListing)%2 == 0 {
				a.showListing(e.ID)
			} else {
				a.installListing(e)
			}
		}
		return
	}
	switch id {
	case extensionFilter:
		return
	case backListing:
		a.showListing("")
		return
	case installDetail:
		if e, ok := c.byID[s.discovery.detail]; ok {
			a.installListing(e)
		}
		return
	case copyCommitDetail:
		if e, ok := c.byID[s.discovery.detail]; ok {
			if copyText(e.Commit) {
				s.discovery.copied = e.Commit
				a.paint = true
			} else {
				a.copyFailed("the commit ID")
			}
		}
		return
	case installMenuSetting:
		a.syncMenu(menuAction{icon: iconPlus, label: "Install an extension"},
			choice(iconFolderOpen, "Load folder", a.chooseExtensionFolder),
			choice(iconBranch, "Install from Git", a.askExtensionAddress))
		return
	case uninstallDetail:
		v := a.extensions.byID(s.discovery.detail)
		if c.byID[s.discovery.detail].sameRepo(v) {
			a.askUninstall(v)
		}
		return
	}
	if id < firstInstalled {
		return
	}
	i := int((id - firstInstalled) / extensionControls)
	if i >= len(a.extensions.installed) {
		return
	}
	x := a.extensions.installed[i]
	switch (id - firstInstalled) % extensionControls {
	case expandControl:
		if s.discovery.expanded == x.ID {
			s.discovery.expanded = ""
		} else {
			s.discovery.expanded = x.ID
		}
		s.controls = nil
		a.paint = true
	case permissionsControl:
		a.showPermissions(x)
		return
	case detailsControl:
		a.showListing(x.ID)
		return
	case updateControl:
		if c.delisted[x.ID] {
			a.message("This extension was delisted")
			return
		}
		if e := c.byID[x.ID]; e.sameRepo(x) {
			if e.update(x) {
				a.installListing(e)
			} else {
				a.message("No compatible registered update")
			}
		} else {
			a.installVersion(registry.Entry{Repository: x.source.URL, ID: x.ID})
		}
		return
	case removeControl:
		if x.linked {
			a.removeExtensionFolder(x.dir)
			return
		}
		a.askUninstall(x)
	case allowControl:
		if a.extensionAllowed(x) {
			a.disallowExtension(x)
		} else {
			a.askExtension(x, func() {})
		}
	}
}

func (a *app) manageExtensions() {
	if a.settings == nil {
		a.toggleSettings()
	}
	a.showSettings(extensionsSettings)
}

func (a *app) extensionAllowed(x *installedExtension) bool {
	return !a.restricted() && a.Extensions[x.ID] == x.grant()
}

func (a *app) allowExtension(x *installedExtension) {
	if a.Extensions == nil {
		a.Extensions = make(map[string]string)
	}
	a.Extensions[x.ID] = x.grant()
	a.startStatusFeeds(x)
	a.checkpointSoon()
	a.paint = true
}

func (a *app) stopExtensionWorkers(x *installedExtension) {
	a.removeFeeds(func(key statusSource) bool { return key.ext == x })
	for id := range x.Permissions.BackgroundProcesses {
		for _, address := range a.workerAddresses(x, id) {
			a.stopWorker(x, address)
		}
	}
}

// Other projects have their own approval, but none can keep an extension that
// is removed or replaced.
func (a *app) stopAllWorkers(x *installedExtension) {
	a.stopExtensionWorkers(x)
	for _, address := range recordedBackgrounds(x) {
		a.stopWorker(x, address)
	}
}

func (a *app) stopWorker(x *installedExtension, address string) {
	paths := []string{backgroundStatusPath(x, address), backgroundRecord(x, address)}
	a.extensions.webWorkers.Go(func() {
		stopBackground(address)
		for _, path := range paths {
			if path != "" {
				os.Remove(path)
			}
		}
	})
}

func (a *app) disallowExtension(x *installedExtension) {
	a.stopExtensionWorkers(x)
	a.clearToolGrants(x.ID)
	delete(a.Extensions, x.ID)
	delete(a.RunSaves, x.ID)
	if a.HintProvider == x.ID {
		a.HintProvider = ""
		a.cancelHints()
	}
	for ext, id := range a.FormatOnSave {
		if id == x.ID {
			delete(a.FormatOnSave, ext)
		}
	}
	a.checkpointSoon()
	if v := a.extensions.view; v != nil && v.extension == x.ID {
		a.closeExtensionView()
	}
	if p := a.extensions.page; p != nil && p.extension == x.ID {
		a.closePage()
	}
	a.resolvePageTabs()
	a.checkServers()
	a.stopExtensions() // it may be running, and the others start again on use
	a.paint = true
}

func (a *app) removeExtensionFolder(dir string) {
	for _, x := range a.extensions.installed {
		if x.dir != dir {
			continue
		}
		remove := choice(iconTrash, "Unload "+x.Name, func() {
			a.stopAllWorkers(x)
			a.disallowExtension(x)
			a.changeExtensions("Could not unload the extension", "", x.ID, func() error {
				if err := forgetExtension(x.ID); err != nil {
					return err
				}
				return saveExtensionConfig(func(config *extensionConfig) error {
					config.Folders = slices.DeleteFunc(config.Folders, func(s string) bool { return s == dir })
					return nil
				})
			})
		})
		a.askMenu(choice(iconWarning, "Unload "+x.Name+"?", nil), cancelChoice(), remove.risky(), choice(iconRight, "Deletes stored data and logins. Keeps the source folder.", nil))
		return
	}
}
