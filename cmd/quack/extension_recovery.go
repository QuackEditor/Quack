package main

import (
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// The shared process cannot tell us which extension caused its exit.
type extensionRecovery struct {
	active, disabled map[string]bool
	restarted        time.Time
	paused, prompt   bool
	crashLog         string
}

func (a *app) startExtensionHost() {
	x := &a.extensions
	x.client = newExtensionClient()
	x.runs, x.loads, x.status = make(map[uint64]*extensionRun), make(map[uint64]viewLoad), nil
	x.watched, x.awaitFile = nil, false
	go x.client.run(extensionHost)
}

func (a *app) extensionsStopped(c *extensionClient, text string) {
	x := &a.extensions
	if x.client != c {
		return
	}
	var saved world
	a.saveWebViews(&saved)
	active := x.active
	for _, r := range x.runs {
		if r.picker != nil && a.picker == r.picker {
			a.finishCommands(false)
		}
		if r.stopFormat != nil {
			r.stopFormat()
		}
	}
	x.programs.stop(func(p *extensionProgram) bool { return p.run != nil })
	a.stopExtensions()
	x.active = active
	a.queueWebViews(&saved)
	if text == "" {
		text = "Extension host exited without a diagnostic."
	}
	if time.Since(x.restarted) >= time.Minute {
		x.crashLog = text
		a.restartExtensions()
		return
	}
	// Retain the last two stderr tails even after repeated manual retries.
	x.crashLog = x.crashLog[max(0, len(x.crashLog)-4096):] + "\n\n" + text
	x.paused, x.prompt = true, true
	a.notify(iconWarning, "Extension host stopped · "+extensionText(text, 200))
	if a.picker == nil && a.dialog == "" {
		a.extensionCrashMenu()
	}
}

func (a *app) restartExtensions() {
	if a.restricted() {
		return
	}
	x := &a.extensions
	x.paused, x.prompt = false, false
	x.restarted = time.Now()
	a.startExtensionHost()
	// Reload listeners even for extensions without visible views. Never
	// replay an interrupted command, which may already have changed files.
	active := x.active
	x.active = nil
	for _, ext := range x.installed {
		if active[ext.ID] && !x.disabled[ext.ID] && a.extensionAllowed(ext) {
			a.launchExtension(ext, ext.Name, extbridge.Reactivate, extbridge.Run{})
		}
	}
	if v := x.view; v != nil && v.ext != nil {
		if x.disabled[v.extension] {
			a.closeExtensionView()
		} else if a.extensionAllowed(v.ext) {
			a.refreshView(v)
		}
	}
	a.reopenWebViews()
	a.message("Restarting extension host…")
}

func (a *app) extensionCrashMenu() {
	x := &a.extensions
	x.prompt = false
	a.askMenu(choice(iconWarning, "Extension host keeps crashing", nil),
		choice(iconCheck, "Restart", a.restartExtensions),
		choice(iconDisable, "Disable and restart", a.disableAndRestart),
		choice(iconInfo, "View logs", func() {
			items := []menuAction{choice(iconBack, "Back", a.extensionCrashMenu)}
			for line := range strings.SplitSeq(x.crashLog, "\n") {
				if line = extensionText(line, 4096); line != "" {
					items = append(items, choice(iconInfo, line, nil))
				}
			}
			a.askMenu(choice(iconInfo, "Extension host logs", nil), items...)
		}),
		choice(iconBack, "Keep stopped", nil))
}

func (a *app) disableAndRestart() {
	x := &a.extensions
	var candidates []*installedExtension
	for _, ext := range x.installed {
		if ext.Main != "" && !x.disabled[ext.ID] {
			candidates = append(candidates, ext)
		}
	}
	selected := make(map[string]bool)
	var show func()
	show = func() {
		label := "Disable all and restart"
		if len(selected) > 0 && len(selected) < len(candidates) {
			label = fmt.Sprintf("Disable selected (%d) and restart", len(selected))
		}
		apply := choice(iconDisable, label, func() {
			if x.disabled == nil {
				x.disabled = make(map[string]bool)
			}
			maps.Copy(x.disabled, selected)
			a.restartExtensions()
		})
		apply.disabled = len(selected) == 0
		items := []menuAction{apply}
		if len(candidates) > 0 {
			all := len(selected) == len(candidates)
			items = append(items, checkChoice(all, "Select all", func() {
				clear(selected)
				if !all {
					for _, ext := range candidates {
						selected[ext.ID] = true
					}
				}
				show()
			}))
		}
		for _, ext := range candidates {
			note := ext.ID
			if x.active[ext.ID] {
				note = "Active · " + note
			}
			items = append(items, checkChoice(selected[ext.ID], ext.Name, func() {
				if selected[ext.ID] {
					delete(selected, ext.ID)
				} else {
					selected[ext.ID] = true
				}
				show()
			}).noted(note))
		}
		items = append(items, choice(iconBack, "Back", a.extensionCrashMenu))
		a.syncMenu(choice(iconWarning, "Disable until Extensions: Reload", nil), items...)
	}
	show()
}
