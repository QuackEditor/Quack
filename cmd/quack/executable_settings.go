package main

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

func (a *app) toolMenu() {
	var all []string
	list := []menuAction{closeChoice(), choice(iconFolderOpen, "Search paths for extensions", func() { a.toolScope("", "Search paths for extensions", all, false) })}
	add := func(id, label string, names []string) {
		for _, name := range names {
			if toolpath.Valid(name) {
				all = append(all, name)
			}
		}
		item := choice(iconFolderOpen, label, func() { a.toolScope(id, label, names, false) })
		if strings.HasPrefix(id, "lsp:") {
			item.section = "Language servers"
		} else if id != "" {
			item.section = "Extensions"
		}
		list = append(list, item)
	}

	for _, group := range slices.Sorted(maps.Keys(builtinTools)) {
		name := builtinTools[group]
		add("lsp:"+group, name, []string{name})
	}
	for _, x := range a.extensions.installed {
		for _, s := range x.Servers() {
			add("lsp:"+s.Group, s.Title+" · "+x.Name, []string{s.Command[0]})
		}
	}

	for _, x := range a.extensions.installed {
		p := x.Permissions
		names := slices.Clone(p.Executables)
		for _, cmds := range []map[string][]string{p.Programs, p.Targets, p.Processes} {
			for _, cmd := range cmds {
				names = append(names, cmd[0])
			}
		}
		for _, f := range p.Formatters {
			names = append(names, f.Command[0])
		}
		for _, s := range x.Servers() {
			names = append(names, s.Command[0])
		}
		for _, acct := range p.Accounts {
			if len(acct.TokenCommand) > 0 {
				names = append(names, acct.TokenCommand[0])
			}
		}
		for id := range p.CustomPrograms {
			if args, err := splitCommand(a.Programs[programKey(x.ID, id)]); err == nil {
				names = append(names, args[0])
			}
		}
		if len(names) > 0 || len(p.CustomPrograms) > 0 {
			slices.Sort(names)
			add(x.ID, x.Name, slices.Compact(names))
		}
	}
	slices.Sort(all)
	all = slices.Compact(all)
	for _, key := range slices.Sorted(maps.Keys(a.ToolGrants)) {
		g := a.ToolGrants[key]
		title := "Project approvals · " + firstText(g.Extension, "Built-in") + " · " + g.Scope
		if a.workspace != nil && g.Project != a.root {
			title += " · " + g.Project
		}
		list = append(list, section(title, choice(iconClose, "Revoke "+g.Name+" · "+g.Location.Path, func() {
			if x := a.extensions.byID(g.Extension); x != nil {
				a.stopExtensionWorkers(x)
			}
			delete(a.ToolGrants, key)
			if remote, err := parseSSH(g.Project); err == nil {
				req := toolRequest{ext: a.extensions.byID(g.Extension), scope: g.Scope, name: g.Name}
				delete(a.HostTools, sessionID(remote.authority())+req.key())
			}
			a.checkpointSoon()
			if g.Extension != "" {
				a.stopExtensions()
			}
			if g.Extension == "" || strings.Contains(g.Scope, "/") {
				a.session.problems.update(&lspbridge.ProjectReport{Group: g.Scope, Reset: true})
				a.closeEmptyProblems()
			}
			a.stopLSP()
			a.toolMenu()
		}))...)
	}
	a.syncMenu(choice(iconKey, "Executables and search paths", nil), list...)
}

func (a *app) editTools(project bool, id string, change func(*toolpath.Config)) {
	src := a.globalTools()
	if project {
		src = a.ToolPaths
	}
	dst := maps.Clone(src)
	if dst == nil {
		dst = toolpath.Settings{}
	}
	cfg := dst[id]
	cfg.Overrides = maps.Clone(cfg.Overrides)
	cfg.Env = maps.Clone(cfg.Env)
	change(&cfg)
	dst[id] = cfg
	if project {
		a.ToolPaths = dst
		a.checkpointSoon()
	} else {
		old := a.prefs
		a.prefs.ToolPaths = &dst
		if err := a.savePreferences(old); err != nil {
			a.notify(iconWarning, err.Error())
		}
	}
	a.stopLSP()
	a.paint = true
}

func (a *app) setToolOverride(project bool, id, name, path string) {
	a.editTools(project, id, func(cfg *toolpath.Config) {
		if cfg.Overrides == nil {
			cfg.Overrides = map[string]string{}
		}
		if path == "" {
			delete(cfg.Overrides, toolpath.Key(name))
		} else {
			cfg.Overrides[toolpath.Key(name)] = path
		}
	})
}

func (a *app) toolScope(id, label string, names []string, project bool) {
	settings := a.globalTools()
	scope, other := "Global", "This project"
	if project {
		settings = a.ToolPaths
		scope, other = other, scope
	}
	cfg := settings[id]
	again := func() { a.toolScope(id, label, names, project) }
	edit := func(hint, value string, submit func(string)) {
		a.askText(hint, value, func(s string) {
			if s == value {
				again()
				return
			}
			submit(s)
		})
		a.picker.allowEmpty = true
		a.picker.cancel = again
	}
	list := []menuAction{choice(iconBack, "All executables", a.toolMenu), choice(iconRight, "Edit · "+other, func() { a.toolScope(id, label, names, !project) })}
	paths := strings.Join(cfg.Paths, string(os.PathListSeparator))
	list = append(list, choice(iconFolderOpen, "Search paths · "+firstText(paths, "Default"), func() {
		edit("Absolute folders separated by "+string(os.PathListSeparator), paths, func(s string) {
			var dirs []string
			if s != "" {
				dirs = filepath.SplitList(s)
			}
			for _, d := range dirs {
				if !filepath.IsAbs(toolpath.Expand(d)) {
					a.message("Use absolute paths or ~/")
					again()
					return
				}
			}
			a.editTools(project, id, func(c *toolpath.Config) { c.Paths = dirs })
			again()
		})
	}))
	group, server := strings.CutPrefix(id, "lsp:")
	ext := id
	if server {
		ext, _, _ = strings.Cut(group, "/")
		if !strings.Contains(group, "/") {
			ext = ""
		}
		var pairs []string
		for _, k := range slices.Sorted(maps.Keys(cfg.Env)) {
			pairs = append(pairs, k+"="+cfg.Env[k])
		}
		list = append(list, choice(iconRight, "Environment · "+firstText(strings.Join(pairs, "; "), "Inherited"), func() {
			edit("Environment · NAME=value; NAME=value", strings.Join(pairs, "; "), func(s string) {
				env := map[string]string{}
				if s != "" {
					for _, pair := range strings.Split(s, ";") {
						k, v, ok := strings.Cut(strings.TrimSpace(pair), "=")
						if !ok || k == "" || toolpath.Key(k) == "PATH" {
							a.message("Use NAME=value. Set PATH with Search paths.")
							again()
							return
						}
						env[toolpath.Key(k)] = v
					}
				}
				a.editTools(project, id, func(c *toolpath.Config) { c.Env = env })
				again()
			})
		}))
	} else {
		group = ""
	}
	for _, name := range names {
		list = append(list, choice(iconRight, name+" · "+firstText(cfg.Overrides[toolpath.Key(name)], "Automatic"), func() {
			if strings.HasPrefix(name, "./") && !project {
				a.toolScope(id, label, names, true)
				return
			}
			lookup := a.lookup(ext, group, name)
			root := a.root
			a.toolWork(func() func() {
				command := name
				if group == "typescript" {
					command = lspbridge.TypeScriptCommand(root, lookup)
				}
				loc, err := lookup.Resolve(root, command)
				local := projectToolsFor(root, group, name)
				return func() {
					path := loc.Path
					if err != nil {
						path = err.Error()
					}
					set := func(s string) {
						if s != "" && !filepath.IsAbs(toolpath.Expand(s)) {
							a.message("Select an absolute path")
							again()
							return
						}
						a.setToolOverride(project, id, name, s)
						again()
					}
					items := []menuAction{choice(iconBack, "Back", again)}
					items = append(items, projectChoices(local, func(path string) {
						a.setToolOverride(true, id, name, path)
						a.toolScope(id, label, names, true)
					})...)
					items = append(items,
						choice(iconFolderOpen, "Browse…", func() { a.browseTool("", set, again) }),
						choice(iconRight, "Enter path…", func() { edit("Executable", firstText(lookup.Override, loc.Path), set) }),
						choice(iconClose, "Reset to automatic", func() { set("") }),
						choice(iconRight, "Current project · "+path, again))
					a.askMenu(choice(iconKey, scope+" · "+name, nil), items...)
					a.picker.cancel = again
				}
			}, again)
		}))
	}
	a.syncMenu(choice(iconKey, label+" · "+scope, nil), list...)
	a.picker.cancel = a.toolMenu
}

// Read only the directory the user opens, including symlinks and hidden folders.
func (a *app) browseTool(dir string, set func(string), cancel func()) {
	if dir == "" {
		dir, _ = os.UserHomeDir()
	}
	a.toolWork(func() func() {
		entries, err := os.ReadDir(dir)
		list := []menuAction{choice(iconBack, "Parent folder", func() { a.browseTool(filepath.Dir(dir), set, cancel) }), choice(iconRight, "Go to folder…", func() {
			a.askText("Folder", dir, func(p string) {
				if !filepath.IsAbs(toolpath.Expand(p)) {
					cancel()
					return
				}
				a.browseTool(toolpath.Expand(p), set, cancel)
			})
			a.picker.cancel = cancel
		})}
		for _, e := range entries {
			path := filepath.Join(dir, e.Name())
			folder := e.IsDir()
			if e.Type()&os.ModeSymlink != 0 {
				if info, e := os.Stat(path); e == nil {
					folder = info.IsDir()
				}
			}
			if folder {
				list = append(list, choice(iconFolder, e.Name(), func() { a.browseTool(path, set, cancel) }))
			} else {
				list = append(list, choice(iconRight, e.Name(), func() { set(path) }))
			}
		}
		return func() {
			if err != nil {
				a.message(err.Error())
				cancel()
				return
			}
			a.syncMenu(choice(iconFolderOpen, dir, nil), list...)
			a.picker.cancel = cancel
		}
	}, cancel)
}
