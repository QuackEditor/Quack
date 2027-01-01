package main

import (
	"maps"
	"path/filepath"
	"strings"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/localfile"
	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

var builtinTools = map[string]string{"go": "gopls", "rust": "rust-analyzer", "python": "pyright-langserver", "cpp": "clangd", "typescript": "typescript-language-server"}

type toolGrant struct {
	Shared                                          bool `json:",omitempty"`
	Project, Extension, Source, Rights, Name, Scope string
	Location                                        toolpath.Location
	Node                                            toolpath.Location `json:",omitzero"`
}

// Workers only see immutable snapshots. Keep dynamic arguments separate
// even when a fixed command happens to have the same ID.
type toolRequest struct {
	shared            bool
	server            *remoteServer
	ext               *installedExtension // nil for built-in language servers
	root, name, scope string
	lookup            toolpath.Lookup
	approved          toolpath.Location
	node              toolpath.Location
}

func (a *app) globalTools() toolpath.Settings {
	if a.prefs.ToolPaths != nil {
		return *a.prefs.ToolPaths
	}
	return nil
}

func (a *app) lookup(ext, group, name string) toolpath.Lookup {
	return toolpath.Merge(a.globalTools(), a.ToolPaths, ext, group, name)
}

func (r toolRequest) group() string {
	if r.ext == nil || strings.Contains(r.scope, "/") {
		return r.scope
	}
	return ""
}

func (r toolRequest) extensionID() string {
	if r.ext == nil {
		return ""
	}
	return r.ext.ID
}

func (r toolRequest) settingsID() string {
	if r.group() != "" {
		return "lsp:" + r.group()
	}
	return r.extensionID()
}

func (r toolRequest) key() string { return r.extensionID() + " " + r.scope + " " + r.name }

func (r toolRequest) usesProjectCompiler(loc toolpath.Location) bool {
	if r.ext != nil || r.scope != "typescript" {
		return false
	}
	base := strings.ToLower(filepath.Base(loc.Path))
	return base != "tsc" && base != "tsc.exe"
}

func (r toolRequest) grant(loc toolpath.Location) toolGrant {
	if r.ext == nil {
		g := toolGrant{Project: r.root, Name: r.name, Scope: r.scope, Location: loc}
		if r.usesProjectCompiler(loc) {
			// Earlier approvals covered only the bridge's own compiler.
			g.Rights = "project-typescript-node"
			g.Node = r.node
		}
		return g
	}
	source := r.ext.source.URL
	if source == "" {
		source = r.ext.dir
	}
	return toolGrant{r.shared, r.root, r.ext.ID, source, r.ext.grant(), r.name, r.scope, loc, toolpath.Location{}}
}

func (a *app) tool(x *installedExtension, name, scope string) toolRequest {
	r := toolRequest{ext: x, root: a.root, name: name, scope: scope}
	if a.workspace != nil && scope == "process" && x != nil {
		r.root = a.webProcessRoot()
	} else if a.workspace != nil && (x == nil || a.serverRequest().scope == scope && a.serverRequest().ext == x) {
		r.root = a.languageRoot()
	}
	return a.boundTool(r)
}
func (a *app) boundTool(r toolRequest) toolRequest {
	r.lookup = a.lookup(r.extensionID(), r.group(), r.name)
	g, ok := a.projectGrant(r)
	r.node, r.shared = g.Node, g.Shared
	if !a.restricted() && ok && g == r.grant(g.Location) && (r.ext == nil || a.extensionAllowed(r.ext)) {
		r.approved = g.Location
	}
	return r
}

func (r toolRequest) resolve() (toolpath.Location, error) {
	if strings.HasPrefix(r.root, "ssh:") {
		return toolpath.Location{}, errToolDenied
	}
	name := r.name
	if r.ext == nil && r.scope == "typescript" {
		name = lspbridge.TypeScriptCommand(r.root, r.lookup)
	}
	return r.lookup.Resolve(r.root, name)
}

func (r toolRequest) authorized() (string, error) {
	loc, err := r.resolve()
	if err != nil {
		return "", extbridge.Errorf(extbridge.NotFound, err.Error())
	}
	if loc != r.approved {
		return "", extbridge.Errorf(extbridge.PermissionDenied, "Review "+r.name+" in Preferences → Git & tools")
	}
	return loc.Path, nil
}

// Called on every frame. The helper verifies the actual path before use.
func (a *app) hasServerGrant(r toolRequest) bool {
	g, ok := a.projectGrant(r)
	r.node = g.Node
	return !a.restricted() && ok && g == r.grant(g.Location)
}

func (a *app) clearToolGrants(id string) {
	maps.DeleteFunc(a.HostTools, func(_ string, g toolGrant) bool { return g.Extension == id })
	maps.DeleteFunc(a.ToolGrants, func(_ string, g toolGrant) bool { return g.Extension == id })
}

func (a *app) rememberTool(r toolRequest, loc toolpath.Location) {
	if a.ToolGrants == nil {
		a.ToolGrants = make(map[string]toolGrant)
	}
	if r.scope == "process" && r.approved.Path != "" && loc != r.approved {
		a.stopExtensionWorkers(r.ext)
	}
	a.ToolGrants[a.toolGrantKey(r)] = r.grant(loc)
	a.checkpointSoon()
	a.paint = true
}

// Share the existing one-at-a-time picker worker. Filesystem operations
// (including network mounts) must never block the render loop.
func (a *app) toolWork(work func() func(), cancel func()) {
	x := &a.extensions
	if x.chosen != nil {
		cancel()
		return
	}
	ch := make(chan func(*app), 1)
	x.chosen, x.stopChoice = ch, func() {}
	go func() {
		done := work()
		ch <- func(*app) {
			if a.picker != nil {
				cancel()
				return
			}
			done()
		}
		postWake()
	}()
}

func (a *app) reviewTool(r toolRequest, done func(bool)) {
	if r.server != nil {
		a.askRemoteTool(r.server, r, done)
		return
	}
	if strings.HasPrefix(r.root, "ssh:") {
		done(false)
		return
	}
	cancel := func() { done(false) }
	a.toolWork(func() func() {
		loc, local, err := r.discover(r.group() != "")
		if r.usesProjectCompiler(loc) {
			r.node, _ = r.lookup.Node(r.root)
		}
		return func() { a.askTool(r, loc, local, err, done) }
	}, cancel)
}

// WebView programs run on the desktop. Never use a workspace descriptor
// as a directory or silently substitute another folder for an SSH project.
func (a *app) webProcessRoot() string {
	if a.workspace == nil {
		return a.root
	}
	f := a.activeFolder()
	if f.ssh != nil || f.restricted {
		return ""
	}
	return f.Path
}

func (a *app) processFolders() []string {
	var roots []string
	for _, f := range a.workspace.folders {
		if f.ssh == nil && !f.restricted {
			roots = append(roots, f.Path)
		}
	}
	return roots
}

// Store explicit grants for today's folders. New folders never inherit them.
func (a *app) shareProcess(r toolRequest, loc toolpath.Location) {
	r.shared = true
	for _, root := range a.processFolders() {
		r.root = root
		g, _ := a.projectGrant(r)
		r.approved = g.Location
		a.rememberTool(r, loc)
	}
}

// Individually approved processes do not share their directories.
func (a *app) processRoots(r toolRequest) []string {
	if a.workspace == nil {
		return nil
	}
	roots := []string{r.root}
	if r.shared {
		for _, root := range a.processFolders() {
			if root == roots[0] {
				continue
			}
			r.root = root
			if g, ok := a.projectGrant(r); ok && g == r.grant(r.approved) {
				roots = append(roots, root)
			}
		}
	}
	return roots
}

func (a *app) currentToolRoot(r toolRequest) bool {
	if r.scope == "process" && r.ext != nil && a.workspace != nil {
		return r.root != "" && r.root == a.webProcessRoot()
	}
	return a.root == r.root || a.workspace != nil && a.languageRoot() == r.root
}

func (a *app) askTool(r toolRequest, loc toolpath.Location, local []toolpath.Location, err error, done func(bool)) {
	valid := func() bool {
		if a.remote != nil || !a.currentToolRoot(r) {
			return false
		}
		if r.ext == nil {
			_, group := lspbridge.Language(a.activeName())
			return a.lspSupported() && group == r.scope
		}
		return a.extensions.byID(r.ext.ID) == r.ext && a.extensionAllowed(r.ext)
	}
	deny := func() { done(false) }
	if !valid() {
		deny()
		return
	}
	// A user can edit a different override back to the approved executable.
	// Still confirm and save that choice before retrying the launch.
	current := a.tool(r.ext, r.name, r.scope)
	if len(local) == 0 && err == nil && current.approved == loc && current.node == r.node && current.lookup.Override == r.lookup.Override {
		done(true)
		return
	}
	if !a.undisturbed() {
		deny()
		return
	}
	list := []menuAction{choice(iconClose, "Deny", deny)}
	if a.workspace != nil && r.scope == "process" {
		list = append(list, choice(iconFolder, r.root, nil))
	}
	label := r.name
	if r.ext == nil && r.scope == "typescript" {
		if len(local) > 0 {
			label = "TypeScript"
		} else if loc.Path != "" {
			label = filepath.Base(loc.Path)
		}
	}
	if r.scope == "arguments" {
		label += " with arbitrary arguments"
	}
	set := func(path string) {
		if !valid() || !filepath.IsAbs(toolpath.Expand(path)) {
			a.message("Select an absolute executable path")
			deny()
			return
		}
		r.lookup.Override = path
		a.reviewTool(r, done)
	}
	if len(local) > 0 {
		list = append(list, projectChoices(local, set)...)
		if err == nil {
			list = append(list, section("Outside this project", choice(iconRight, loc.Path, func() { a.askTool(r, loc, nil, nil, done) }))...)
		}
	} else if err == nil {
		allow := func(shared bool) func() {
			return func() {
				if !valid() {
					deny()
					return
				}
				if r.lookup.Override != "" && r.lookup.Override != a.lookup(r.extensionID(), r.group(), r.name).Override {
					a.setToolOverride(true, r.settingsID(), r.name, r.lookup.Override)
				}
				if shared {
					a.shareProcess(r, loc)
				} else {
					r.shared = false
					a.rememberTool(r, loc)
				}
				done(true)
			}
		}
		if r.scope == "process" && a.workspace != nil && len(a.processFolders()) > 1 {
			list = append(list, choice(iconCheck, "Allow for this folder", allow(false)), choice(iconCheck, "Allow for all local folders", allow(true)))
		} else {
			list = append(list, choice(iconCheck, "Allow for this project", allow(false)))
		}
	}
	list = append(list, choice(iconFolderOpen, "Browse…", func() { a.browseTool("", set, deny) }))
	if len(local) > 0 {
		list = append(list, choice(iconRight, "Enter path…", func() { a.askText("Executable", "", set); a.picker.cancel = deny }))
		a.askMenu(choice(iconFolderOpen, "Choose executable for "+label, nil), list...)
		a.picker.cancel = deny
		return
	}
	path := loc.Path
	if err != nil {
		path = r.lookup.Override
		list = append(list, section("Unavailable", choice(iconWarning, err.Error(), deny))...)
	}
	edit := "Enter path…"
	if path != "" {
		edit = "Edit " + path
	}
	list = append(list, section("Executable", choice(iconRight, edit, func() { a.askText("Executable", path, set); a.picker.cancel = deny }))...)
	if loc.Target != "" && loc.Target != path {
		list = append(list, section("Resolves to", choice(iconRight, loc.Target, deny))...)
	}
	warning := "This can run arbitrary code with your user privileges."
	if r.group() != "" {
		warning = "This server can run code from this project. Only allow projects you trust."
	}
	if err == nil && r.usesProjectCompiler(loc) {
		if r.node.Path != "" {
			list = append(list, section("Node for whole project diagnostics", choice(iconRight, r.node.Path, nil))...)
			if r.node.Target != r.node.Path {
				list = append(list, choice(iconRight, r.node.Target, nil))
			}
		}
		warning += " Whole project diagnostics can also run this project's node_modules/typescript/lib/typescript.js."
	}
	list = append(list, section("Runs with your full access", choice(iconWarning, warning, deny))...)
	owner := "Quack"
	if r.ext != nil {
		owner = r.ext.Name
	}
	a.askMenu(choice(iconWarning, owner+" wants to run "+label, nil), list...)
	a.picker.cancel = deny
}

func firstText(v, alt string) string {
	if v != "" {
		return v
	}
	return alt
}

var errToolDenied = extbridge.Errorf(extbridge.PermissionDenied, "Executable denied for this project")

// Resolve before prompting. Recheck in the worker after pending saves.
func (c *extensionClient) authorize(a *app, call uint64, r toolRequest, done func(toolRequest, error)) {
	c.worker(call, func() {
		loc, local, err := r.discover(false)
		c.post(func(a *app) {
			if a.extensions.client != c || !a.currentToolRoot(r) || !a.extensionAllowed(r.ext) {
				done(r, errToolDenied)
				return
			}
			a.askTool(r, loc, local, err, func(ok bool) {
				if !ok || c.ctx.Err() != nil {
					if err != nil {
						done(r, extbridge.Errorf(extbridge.NotFound, err.Error()))
						return
					}
					done(r, errToolDenied)
					return
				}
				done(a.tool(r.ext, r.name, r.scope), nil)
			})
		})
	})
}

func (a *app) workerAddress(x *installedExtension, id string) string {
	return a.workerAddressAt(x, id, a.webProcessRoot())
}

// Revocation also covers workers started before switching folders.
func (a *app) workerAddresses(x *installedExtension, id string) []string {
	if a.workspace == nil {
		return []string{a.workerAddress(x, id)}
	}
	var addresses []string
	for _, f := range a.workspace.folders {
		if f.ssh == nil {
			addresses = append(addresses, a.workerAddressAt(x, id, f.Path))
		}
	}
	return addresses
}

func (a *app) workerAddressAt(x *installedExtension, id, root string) string {
	name := x.Permissions.Processes[id][0]
	// Stopping an existing worker still needs its original location after
	// launching tools has been disabled.
	r := toolRequest{root: root, ext: x, name: name, scope: "process"}
	loc := a.ToolGrants[a.toolGrantKey(r)].Location
	if a.workspace != nil {
		id += "\x00" + root
	}
	return backgroundAddress(a.root, x, id+"\x00"+loc.Path+"\x00"+loc.Target)
}

// A user may open Quack's own private data as a project. Document editing
// permissions must not turn into write access to executable settings.
func (a *app) privateToolFile() bool {
	t := a.current()
	if t == nil || t.Untitled {
		return false
	}
	return a.privateToolPath(t.Name)
}

func (a *app) privateToolPath(name string) bool {
	path := a.absolutePath(name)
	if path == "" {
		return true
	}
	if r := a.remoteFor(name); r != nil {
		return r.server == nil
	}
	// Save follows symlinks, including aliases with unrelated filenames.
	if resolved, e := filepath.EvalSymlinks(path); e == nil {
		path = resolved
	}
	base := strings.ToLower(filepath.Base(path))
	cfg, _ := settingsPath()
	state, _ := localfile.StateHome()
	dir := filepath.Dir(path)
	for _, appName := range stateNames {
		parent := filepath.Join(filepath.Dir(filepath.Dir(cfg)), appName)
		for _, home := range []string{parent, filepath.Join(state, appName)} {
			private := filepath.Join(home, "extensions")
			if real, err := filepath.EvalSymlinks(private); err == nil {
				private = real
			}
			if rel, err := filepath.Rel(strings.ToLower(private), strings.ToLower(path)); err == nil && filepath.IsLocal(rel) {
				return true
			}
		}
		if base != "settings.json" && base != "session.json" && base != "extensions.json" {
			continue
		}
		if base == "session.json" {
			if len(filepath.Base(dir)) != sessionIDLength {
				continue
			}
			parent = filepath.Join(state, appName, filepath.Base(dir))
		}
		if real, e := filepath.EvalSymlinks(parent); e == nil {
			parent = real
		}
		if strings.EqualFold(dir, parent) {
			return true
		}
	}
	return false
}
