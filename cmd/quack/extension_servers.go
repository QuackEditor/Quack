package main

import (
	"maps"
	"reflect"
	"slices"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Language servers of extensions come from quack.json alone. quack-lsp runs
// them like its own, so they never start quack-ext.
type extensionServer struct {
	*lspbridge.Server
	ext *installedExtension
}

// The first extension gets a file that several want, so installing another one
// changes nothing.
func (s *extensionScan) addServers(x *installedExtension) {
	if s.servers == nil {
		s.servers = make(map[string]*extensionServer)
	}
	for _, text := range x.ServerConflicts() {
		s.problems = append(s.problems, x.ID+" · "+text)
	}
	for _, v := range x.Servers() {
		for _, id := range slices.Sorted(maps.Keys(v.Languages)) {
			for _, key := range v.Languages[id] {
				if old := s.servers[key]; old == nil {
					s.servers[key] = &extensionServer{v, x}
				} else if old.ext != x {
					s.problems = append(s.problems, x.ID+" · "+old.ext.Name+" already has a language server for "+key)
				}
			}
		}
	}
}

// Nil if Quack has its own server for this file, or none.
func (a *app) serverFor(name string) *extensionServer {
	if len(a.extensions.servers) == 0 || !a.desktopExtensions() {
		return nil
	}
	if language, _ := lspbridge.Language(name); language != "" {
		return nil
	}
	for _, key := range lspbridge.Keys(name) {
		if v := a.extensions.servers[key]; v != nil {
			return v
		}
	}
	return nil
}

func (a *app) language(name string) (language, group string) {
	if v := a.serverFor(name); v != nil {
		return v.Language(name)
	}
	return lspbridge.Language(name)
}

func (a *app) serverRequest() toolRequest {
	name := a.activeName()
	if v := a.serverFor(name); v != nil {
		return toolRequest{root: a.languageRoot(), ext: v.ext, name: v.Command[0], scope: v.Group}
	}
	_, group := lspbridge.Language(name)
	return toolRequest{root: a.languageRoot(), name: builtinTools[group], scope: group}
}

func (a *app) serverApproved() bool {
	r := a.serverRequest()
	return r.name != "" && (r.ext == nil || a.extensionAllowed(r.ext)) && a.hasServerGrant(r)
}

func (a *app) reviewServer() {
	if a.blockRestricted() {
		return
	}
	r := a.serverRequest()
	if r.name == "" {
		return
	}
	if r.ext != nil && !a.extensionAllowed(r.ext) {
		a.askExtension(r.ext, a.reviewServer)
		return
	}
	if r.ext == nil {
		if a.askedServers == nil {
			a.askedServers = map[string]bool{}
		}
		a.askedServers[r.scope] = true
	}
	if s := a.activeRemoteServer(); s != nil {
		a.reviewRemoteTool(s, r)
		return
	}
	a.reviewTool(a.tool(r.ext, r.name, r.scope), func(ok bool) {
		if ok {
			a.stopLSP()
		}
	})
}

// serveWith remembers whose server runs next, to stop it with its approval.
func (a *app) serveWith(name string) *lspbridge.Server {
	a.extensions.serving = a.serverFor(name)
	if v := a.extensions.serving; v != nil {
		if a.extensions.served == nil {
			a.extensions.served = make(map[string]*extensionServer)
		}
		a.extensions.served[v.Group] = v
		return v.Server
	}
	return nil
}

// checkServers stops a server that was removed, changed or is no longer
// allowed. The next look at one of its files starts the new one.
func (a *app) checkServers() {
	// A later snapshot may fail before the helper receives a new request.
	for _, old := range a.extensions.served {
		a.checkServer(old)
	}
}

func (a *app) checkServer(old *extensionServer) {
	for _, v := range a.extensions.servers {
		if v.Group == old.Group && v.ext.grant() == old.ext.grant() && reflect.DeepEqual(v.Server, old.Server) && a.extensionAllowed(v.ext) {
			return
		}
	}
	a.extensions.serving = nil
	a.stopLSP()
	if a.session != nil && a.session.problems.files != nil {
		a.session.problems.update(&lspbridge.ProjectReport{Group: old.Group, Reset: true})
		a.closeEmptyProblems()
	}
	a.paint = true
}
