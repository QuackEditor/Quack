package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/toolpath"
)

func TestWorkspaceImportPermissions(t *testing.T) {
	a := workspaceFixture(t)
	const remote = "ssh://dev@test.invalid:2200/srv/api"
	// Use real session field names. None of these private fields belong
	// to the portable format, even when the file is opened directly.
	manifest := `{
		"folders":[{"path":"left/api"},{"path":"` + remote + `","name":"API"}],
		"WorkspaceSSH":{"` + remote + `":true},
		"FolderKeys":{"trusted":"` + remote + `"},
		"WorkspaceLayout":{"folders":[{"path":"right/api"}]},
		"ToolGrants":{"tool":{}}, "HostTools":{"tool":{}},
		"TerminalClipboard":true, "Tabs":[{"Name":"private"}]
	}`
	must(t, os.WriteFile(a.root, []byte(manifest), 0600))
	result := openWelcomeFolder(t.Context(), a.root)
	must(t, result.err)
	s := result.session
	defer s.close()
	if len(s.workspace.folders) != 2 || s.workspace.folders[0].Path != a.workspace.folders[0].Path ||
		s.WorkspaceLayout != nil || len(s.WorkspaceSSH) != 0 || s.FolderKeys["trusted"] != "" ||
		len(s.ToolGrants) != 0 || len(s.HostTools) != 0 || s.TerminalClipboard || len(s.Tabs) != 0 {
		t.Fatal("imported private session state")
	}
	f := s.workspace.folders[1]
	if f.Path != remote || f.ssh == nil || f.ssh.controlDir != "" {
		t.Fatal("expected disconnected SSH folder")
	}
	if _, _, _, err := s.fileTarget(filepath.Join(f.key, "note")); err == nil {
		t.Fatal("import granted file access")
	}

	for _, bad := range []string{"ssh://dev:secret@test.invalid/srv/api", remote + "?token=secret", remote + "#secret"} {
		must(t, os.WriteFile(a.root, []byte(strings.ReplaceAll(manifest, remote, bad)), 0600))
		config, err := readWorkspace(a.root)
		must(t, err)
		if err = a.initWorkspace(config); err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatal("accepted credentials or disclosed them in the import error")
		}
	}
}

func TestWorkspaceRemoteReplacement(t *testing.T) {
	root, raw := sshFixture(t)
	t.Setenv("HOME", t.TempDir())
	must(t, os.WriteFile(filepath.Join(root, "note"), []byte("base"), 0600))
	manifest := filepath.Join(t.TempDir(), "team"+workspaceExt)
	open := func(user string) *session {
		t.Helper()
		url := strings.Replace(raw, "test.invalid", user+"@test.invalid", 1)
		config := workspaceFile{Folders: []workspaceLocation{{Path: url, Name: "API"}}}
		must(t, config.export(manifest))
		result := openWelcomeFolder(t.Context(), manifest)
		must(t, result.err)
		return result.session
	}
	s := open("dev")
	f := s.workspace.folders[0]
	s.WorkspaceSSH = map[string]bool{f.Path: true}
	name := filepath.Join(f.key, "note")
	s.Tabs = []*tab{{Name: name}}
	must(t, s.loadTab(s.current()))
	s.doc().typeText("private ", false)
	must(t, s.persist())
	cache := s.offlinePath(name, s.current().SSHRevision)
	s.close()
	for _, path := range []string{cache, filepath.Dir(cache)} {
		info, err := os.Stat(path)
		must(t, err)
		if info.Mode().Perm()&0077 != 0 {
			t.Fatal("offline data accessible to other users", info.Mode())
		}
	}

	// Same label, host, path, file and revision. Only the account changed.
	must(t, os.Remove(manifest))
	next := open("other")
	defer next.close()
	other := next.workspace.folders[0]
	if other.key == f.key || next.WorkspaceSSH[other.Path] || len(next.sharedRoots()) != 0 {
		t.Fatal("replacement inherited folder identity or connection consent")
	}
	if next.current() == nil || !next.current().dirty() || next.current().offline != "" || next.loadTab(next.current()) == nil {
		t.Fatal("retained draft was lost or attached to the replacement")
	}
	next.WorkspaceSSH[other.Path] = true
	fresh := &tab{Name: filepath.Join(other.key, "note")}
	next.Tabs = append(next.Tabs, fresh)
	must(t, next.loadTab(fresh))
	if fresh.dirty() || contents(fresh.doc.root) != "base" || next.offlinePath(fresh.Name, fresh.SSHRevision) == cache {
		t.Fatal("replacement accessed the previous account's draft or cache")
	}
}

func TestWorkspaceFolderPermissions(t *testing.T) {
	a := workspaceFixture(t)
	parent, err := openRestrictedProject(filepath.Dir(a.workspace.folders[0].Path))
	must(t, err)
	parent.close()
	must(t, a.initWorkspace(a.workspaceConfig()))
	left, right, remote := a.workspace.folders[0], a.workspace.folders[1], a.workspace.folders[2]
	if !left.restricted || !slices.Equal(a.processFolders(), []string{right.Path}) {
		t.Fatal("desktop process roots included a restricted or SSH folder")
	}
	rel := filepath.Join("src", "config.go")
	drafts := map[string]*tree{}
	var recent []string
	for _, f := range a.workspace.folders {
		drafts[filepath.Join(f.key, rel)] = tiny(f.key)
		recent = append(recent, filepath.Join(f.key, rel))
	}
	check := func(f *workspaceFolder, files, tools bool) {
		t.Helper()
		name := filepath.Join(f.key, rel)
		if _, _, _, err := a.fileTarget(name); (err == nil) != files {
			t.Fatalf("%s editor file access: %v", f.key, err)
		}
		root, path, r, err := a.extensionFileTarget(name)
		if (err == nil) != tools || tools && (root != f.Path || path != rel || r != f.ssh) {
			t.Fatalf("%s extension file target: %q %q %v", f.key, root, path, err)
		}
		req, err := a.extensionTool(nil, "gopls", "go", name)
		repo, ok := a.repoFor(f)
		if (err == nil) != tools || ok != tools {
			t.Fatalf("%s tool access: %v, Git access: %v", f.key, err, ok)
		}
		jobs := a.folderQueries(drafts, recent, matchOptions{Folder: f.key}, false, true)
		if !tools {
			if len(jobs) != 0 {
				t.Fatalf("extension search included %s", f.key)
			}
			return
		}
		var server *remoteServer
		if f.ssh != nil {
			server = f.ssh.server
		}
		if req.root != f.Path || req.server != server || repo.root != f.Path || repo.server != server {
			t.Fatalf("%s tool or Git request routed to another folder", f.key)
		}
		if len(jobs) != 1 || jobs[0].remote != f.ssh || jobs[0].root != f.Path ||
			len(jobs[0].drafts) != 1 || jobs[0].drafts[rel] != drafts[name] || !slices.Equal(jobs[0].recent, []string{rel}) {
			t.Fatalf("extension search crossed folder boundaries for %s", f.key)
		}
	}
	check(left, true, false)
	check(right, true, true)
	check(remote, false, false)
	a.WorkspaceSSH = map[string]bool{remote.Path: true}
	check(remote, true, false)
	remote.ssh.server = &remoteServer{project: remote.ssh}
	check(remote, true, true)
	delete(a.WorkspaceSSH, remote.Path)
	check(remote, false, false)
}

func TestWorkspaceRemoteToolGrants(t *testing.T) {
	a := workspaceFixture(t)
	r := a.workspace.folders[2].ssh
	q := toolRequest{root: r.url, name: "gopls", scope: "go"}
	loc := toolpath.Location{Path: "/bin/gopls", Target: "/tools/gopls"}
	a.rememberTool(q, loc)
	check := func(req toolRequest, allow bool) {
		t.Helper()
		var want toolpath.Location
		if allow {
			want = loc
		}
		if a.hasServerGrant(req) != allow || a.boundTool(req).approved != want {
			t.Fatalf("wrong approval for %s %s %s", req.root, req.name, req.scope)
		}
	}
	check(q, true)
	sibling := q
	sibling.root = r.authority() + "/srv/web"
	check(sibling, false)
	grant := q.grant(loc)
	grant.Project = r.authority()
	a.HostTools = map[string]toolGrant{sessionID(grant.Project) + q.key(): grant}
	check(sibling, true)
	for _, root := range []string{"ssh://other@example.com/srv/api", "ssh://user@other.invalid/srv/api", "ssh://user@example.com:2200/srv/api", a.workspace.folders[0].Path} {
		other := q
		other.root = root
		check(other, false)
	}
	other := sibling
	other.name = "go"
	check(other, false)
	other = sibling
	other.scope = "format"
	check(other, false)
	a.Restricted = true
	check(q, false)
	check(sibling, false)
	a.Restricted = false
	a.clearToolGrants("")
	check(q, false)
	check(sibling, false)
}
