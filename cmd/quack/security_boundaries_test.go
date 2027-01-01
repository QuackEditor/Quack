package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func TestSecurityLocalGitSettings(t *testing.T) {
	root, run := gitFixture(t)
	for _, key := range []string{"filter.sample.clean", "filter.sample.process", "core.sshCommand", "core.gitProxy", "credential.helper", "remote.origin.vcs", "remote.origin.uploadpack", "remote.origin.receivepack", "core.hooksPath", "gpg.ssh.program", "merge.sample.driver",
		"http.proxy", "http.sslVerify", "http.https://example.org/.proxy", "http.https://example.org/.sslVerify",
		"http.sslCAInfo", "http.extraHeader", "http.followRedirects", "remote.origin.proxy"} {
		run("config", key, "unused")
		if gitCommand(t.Context(), root, "status").Err == nil {
			t.Errorf("accepted %s", key)
		}
		run("config", "--unset", key)
	}
	_, err := gitHooks(t.Context(), root)
	must(t, err)
}

func TestSecurityBareRepository(t *testing.T) {
	root, run := gitFixture(t)
	bare := filepath.Join(root, "nested.git")
	run("init", "--bare", bare)
	if err := gitCommand(t.Context(), bare, "rev-parse", "--git-dir").Run(); err == nil {
		t.Fatal("implicitly opened a bare repository")
	}
	must(t, gitCommand(t.Context(), root, "--git-dir="+bare, "rev-parse", "--git-dir").Run())
}

func TestSecurityProjectLinks(t *testing.T) {
	root, out := t.TempDir(), t.TempDir()
	must(t, os.WriteFile(filepath.Join(out, "file"), []byte("private"), 0600))
	if err := os.Symlink(out, filepath.Join(root, "link")); err != nil {
		t.Skip(err)
	}
	restored := previewApp(t)
	if err := os.Symlink(out, filepath.Join(restored.root, "link")); err != nil {
		t.Skip(err)
	}
	restored.restoreWorld(&world{Search: &savedSearch{Text: "private", Folder: []byte("link")}})
	if restored.options.Folder != "" || restored.search.text != "" || restored.folderTree != nil {
		t.Fatal("restored escaped search scope")
	}
	name := filepath.Join("link", "file")
	tab := &tab{Name: name}
	if tab.load(root) == nil {
		tab.doc.close()
		t.Fatal("opened external file")
	}
	results := make(chan result, 10)
	searchProject(t.Context(), root, "private", nil, results, nil, matchOptions{Folder: "link"})
	for r := range results {
		if r.path != "" {
			t.Fatal(r)
		}
	}
	a := scrollApp()
	a.session = &session{root: root}
	if a.replaceInProject(projectReplacement{root: root, files: []fileHits{{name: name}}}) == nil {
		t.Fatal("accepted external replacement")
	}
	path := filepath.Join(root, "draft")
	must(t, os.WriteFile(path, []byte("original"), 0600))
	tab.Name = "draft"
	must(t, tab.load(root))
	defer tab.doc.close()
	tab.doc.typeText("edit", true)
	moved := filepath.Join(out, "moved")
	must(t, os.Rename(path, moved))
	must(t, os.Symlink(moved, path))
	if tab.doc.save() == nil {
		t.Fatal("saved through a redirected link")
	}
}

func TestSecurityInheritedRestriction(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	root, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	child := filepath.Join(root, "src", "pkg")
	must(t, os.MkdirAll(child, 0700))
	s, err := openRestrictedProject(root)
	must(t, err)
	s.close()
	sub, err := openSession(child)
	must(t, err)
	if !sub.Restricted {
		t.Fatal("unrestricted descendant")
	}
	must(t, sub.persist())
	sub.close()
	s, err = openSession(root)
	must(t, err)
	s.Restricted = false
	must(t, s.persist())
	s.close()
	sub, err = openSession(child)
	must(t, err)
	defer sub.close()
	if sub.Restricted {
		t.Fatal("inherited flag became permanent")
	}
}

func TestSecurityExtensionIdentity(t *testing.T) {
	x := &installedExtension{Manifest: &extbridge.Manifest{ID: "test.ext"}, dir: t.TempDir()}
	before := x.grant()
	x.dir = t.TempDir()
	if x.grant() == before {
		t.Fatal("source omitted")
	}
	a := scrollApp()
	l := &markdownLayout{}
	if a.markdownImage(l, "https://example.org/image.png", 200) != nil || !l.blocked {
		t.Fatal("remote README image")
	}
}
