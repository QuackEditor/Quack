package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const keyManifest = `{"id":"test.ext","name":"Test","version":"1.0.0","api":8,"main":"src/main.ts","inlineHints":true,
"commands":{"go":{"title":"Go"},"in":{"title":"Set"},"out":{"title":"Clear"}},
"permissions":{"accounts":{"ai":{"title":"Cloud","server":"api.example.com","apiKey":{"post":["/complete","/moved"]}}}}}`

func TestAPIKeyManifest(t *testing.T) {
	m, err := extbridge.ParseManifest([]byte(keyManifest))
	must(t, err)
	if !strings.Contains(strings.Join(m.Permissions.Describe(), " "), "POST https://api.example.com/complete") {
		t.Fatal(m.Permissions.Describe())
	}
	for _, pair := range [][2]string{{`"api":8`, `"api":7`}, {`"server":"api.example.com",`, ""}, {"/complete", "/../a"}, {"/complete", "/a?x"}, {"/complete", "/moved"}, {"/complete", "/%61"}, {`"apiKey":`, `"write":true,"apiKey":`}} {
		if _, err := extbridge.ParseManifest([]byte(strings.Replace(keyManifest, pair[0], pair[1], 1))); err == nil {
			t.Error(pair)
		}
	}
	a := m.Permissions.Accounts["ai"]
	original := m.Digest()
	a.APIKey.Post[0] = "/new"
	if original == m.Digest() {
		t.Fatal("new destination reused an old grant")
	}
}

func TestAPIKeyRequests(t *testing.T) {
	home := accountHome(t, true)
	sent := accountServer(t)
	w := open(t, `import { accounts, commands, http, ui } from "quack"
export function activate() {
 commands.register("in",{async run(ctx){await ui.notify(JSON.stringify(await ctx.signIn("ai")))}})
 commands.register("out",{run:()=>accounts.signOut("ai")})
 commands.register("go",{async run(){
   const login=await accounts.current("ai")
   if(!login) return ui.notify("missing")
   for(const path of ["/complete","/moved"]) {
     const r=await http.fetch("https://api.example.com"+path,{method:"POST",account:"ai",body:"x"})
     await ui.notify(String(r.status))
   }
 }})
}`)
	must(t, os.WriteFile(filepath.Join(w.dir, "quack.json"), []byte(keyManifest), 0600))
	w.expect("go", "missing")
	questions, got := w.answer("in", "ada-secret")
	if len(questions) != 1 || questions[0].Method != extbridge.Secret || got != `{"name":"Cloud","server":"api.example.com"}`+"\n" || len(*sent) != 0 {
		t.Fatal(got, len(questions), len(*sent))
	}
	other := connect(t, w.dir, t.TempDir())
	other.expect("go", "200", "302")
	w.answer("in", "bob-secret")
	other.expect("go", "200", "302")
	if len(*sent) != 4 || (*sent)[0].token != "Bearer ada-secret" || (*sent)[2].token != "Bearer bob-secret" {
		t.Fatal("wrong number of sends or stale key")
	}
	for _, r := range *sent {
		if r.method != "POST" || !strings.HasPrefix(r.url, "https://api.example.com/") {
			t.Fatal("redirect or unexpected method")
		}
	}
	m, err := extbridge.ParseManifest([]byte(keyManifest))
	must(t, err)
	s := accountStore{ext: m.ID, source: "different", manifest: m}
	if _, err := s.current("ai"); err == nil {
		t.Fatal("shared across sources")
	}
	w.expect("out")
	other.expect("go", "missing")
	w.answer("in", "ada-secret")
	other.expect("go", "200", "302")
	before := len(*sent)
	must(t, forget(m.ID))
	other.expect("go", "missing")
	openHostAgain(t, w).expect("go", "missing")
	if len(*sent) != before {
		t.Fatal("sent a request after removing the shared key")
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".git-credentials")); len(b) != 0 {
		t.Fatal("left a key behind")
	}
}

func TestAPIKeyBoundaries(t *testing.T) {
	accountHome(t, false)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	m, err := extbridge.ParseManifest([]byte(keyManifest))
	must(t, err)
	s := accountStore{ext: m.ID, manifest: m, tokens: make(map[string]signedIn)}
	ctx := context.Background()
	l, err := s.setKey(ctx, "ai", "example-secret")
	must(t, err)
	if !strings.HasPrefix(l.Name, "session-") {
		t.Fatal("no helper")
	}
	if _, err := s.current("ai"); err != nil {
		t.Fatal(err)
	}
	other := accountStore{ext: m.ID, manifest: m, tokens: make(map[string]signedIn)}
	if _, err := other.current("ai"); err == nil {
		t.Fatal("session key leaked")
	}
	for _, path := range []string{"/complete?x", "/complete#", "/moved/../complete", "/%63omplete", "/other", "/complete/", "//complete", ":443/complete"} {
		q := fetchRequest{Account: "ai", Method: "POST", URL: "https://api.example.com" + path}
		if _, err := accountRequest(m, q, l.Server); err == nil {
			t.Error(path)
		}
	}
	for _, method := range []string{"GET", "HEAD", "PUT", "DELETE", "POST"} {
		q := fetchRequest{Account: "ai", Method: method, URL: "https://api.example.com/complete"}
		if method == "POST" {
			q.Headers = map[string]string{"Authorization": "fake"}
		}
		if _, err := accountRequest(m, q, l.Server); err == nil {
			t.Error(method)
		}
	}
}
