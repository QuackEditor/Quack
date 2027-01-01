package extbridge

import (
	"strings"
	"testing"
)

func TestLanguageServers(t *testing.T) {
	const zig = `"title":"Zig","command":["zls"],"languages":{"zig":[".zig","build.zon"]}`
	parse := func(rest string) (*Manifest, error) {
		return ParseManifest([]byte(`{"id":"a.b","name":"A","version":"1.0.0","api":1,` + rest + `}`))
	}
	server := func(v string) string { return `"languageServers":{"zls":{` + v + `}}` }
	m, err := parse(server(zig + `,"projectFiles":["build.zig"],"settings":{"a":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if list := m.Describe(); len(list) != 1 || !strings.Contains(list[0], "“zls”") {
		t.Fatal("the command must be all that it can do", list)
	}
	s := m.Servers()[0]
	for name, want := range map[string]string{"src/a.zig": "zig", "A.ZIG": "zig", "x/build.zon": "zig", "other.zon": "", "main.go": "go"} {
		if got, _ := s.Language(name); got != want {
			t.Errorf("%s is %q, not %q", name, got, want)
		}
	}
	for _, change := range []string{
		strings.Replace(zig, `"zls"`, `"zls","--x"`, 1), zig + `,"settings":{"a":2}`, zig + `,"initializationOptions":{}`,
	} {
		if v, err := parse(server(change)); err != nil || v.Digest() == m.Digest() {
			t.Error("an old approval counts for", change, err)
		}
	}
	code := `"main":"m.ts","commands":{"go":{"title":"Go"}}`
	if m, err := parse(code); err != nil || m.Digest() == m.Permissions.Digest() {
		t.Error("script approval missing", err)
	}
	if _, err := parse(code + "," + server(zig)); err != nil {
		t.Error("code and a server", err)
	}
	if m, err := parse(server(strings.Replace(zig, ".zig", ".py", 1))); err != nil || len(m.ServerConflicts()) != 1 {
		t.Error("no conflict with a built-in server", err)
	}
	for _, bad := range []string{
		`"description":"x"`,
		server(zig) + `,"commands":{"go":{"title":"Go"}}`,
		server(zig) + `,"permissions":{"documents":"read"}`,
		server(strings.Replace(zig, `["zls"]`, `[]`, 1)),
		server(strings.Replace(zig, `"zls"`, `"/bin/zls"`, 1)),
		server(strings.Replace(zig, `"zls"`, `"zls","\u200b"`, 1)),
		server(strings.Replace(zig, ".zig", "*.zig/", 1)),
		server(strings.Replace(zig, ".zig", ".ZIG", 1)),
		server(strings.Replace(zig, "build.zon", ".zig", 1)),
		server(strings.Replace(zig, `[".zig","build.zon"]`, `[]`, 1)),
		server(zig + `,"settings":[]`),
		server(zig + `,"projectFiles":["a/b"]`),
		server(zig + `,"shell":true`),
	} {
		if _, err := parse(bad); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestPermissionPrivacy(t *testing.T) {
	hosts := []string{"example.org"}
	login := map[string]Account{"git": {Title: "Git", Server: "git.example.org"}}
	key := map[string]Account{"ai": {Title: "AI", Server: "ai.example.org", APIKey: &APIKey{Post: []string{"/complete"}}}}
	for _, tc := range []struct {
		name                  string
		p                     Permissions
		hints                 bool
		saved, drafts, typing int
	}{
		{"offline", Permissions{Documents: "read", Project: "read"}, true, 0, 0, 0},
		{"network only", Permissions{Hosts: hosts}, false, 0, 0, 0},
		{"files", Permissions{Hosts: hosts, Project: "read"}, false, 1, 0, 0},
		{"login", Permissions{Accounts: login, Documents: "edit"}, false, 0, 1, 0},
		{"automatic requests", Permissions{Accounts: key, Documents: "read"}, true, 0, 1, 1},
		{"host and login", Permissions{Hosts: hosts, Accounts: login, Documents: "read", Project: "read"}, true, 1, 1, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Manifest{Main: "main.ts", InlineHints: tc.hints, Permissions: tc.p}
			text := strings.Join(m.Describe(), " ")
			for part, want := range map[string]int{
				"saved project files": tc.saved, "unsaved code": tc.drafts, "as you type": tc.typing,
				"across projects": 1, "Connect to example.org": len(tc.p.Hosts),
			} {
				if got := strings.Count(text, part); got != want {
					t.Errorf("%q appeared %d times, want %d in %q", part, got, want, text)
				}
			}
		})
	}
	if strings.Contains(strings.Join((&Manifest{}).Describe(), " "), "across projects") {
		t.Fatal("storage disclosure for a package without extension code")
	}
}

func TestSecurityManifestCapabilities(t *testing.T) {
	m := Manifest{API: 2, Permissions: Permissions{Documents: "read", Project: "read"}}
	seen := map[string]bool{}
	for _, change := range []func(){func() {}, func() { m.Main = "index.ts" }, func() { m.API = 3 }, func() { m.API = 4 }, func() { m.API = 6; m.InlineHints = true }} {
		change()
		if seen[m.Digest()] {
			t.Fatal("reused grant", m)
		}
		seen[m.Digest()] = true
	}
}
