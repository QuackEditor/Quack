package toolpath

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func TestToolResolution(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	exe := "java"
	if runtime.GOOS == "windows" {
		exe += ".exe"
	}
	install := func(dir string) string {
		t.Helper()
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, exe)
		if err := os.WriteFile(path, []byte("never executed"), 0755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	system, global, ext, server, local := install(t.TempDir()), install(filepath.Join(home, ".orz", "bin")), install(filepath.Join(home, "jdk 17")), install(filepath.Join(home, "jdk 21")), install(filepath.Join(root, "bin"))
	sep := string(os.PathListSeparator)
	t.Setenv("PATH", strings.Join([]string{"", ".", "bin", filepath.Dir(local), filepath.Dir(system)}, sep))
	t.Setenv("JAVA_HOME", "unchanged")
	cfg := Settings{}
	check := func(id, group, want string, project Settings) {
		t.Helper()
		l := Merge(cfg, project, id, group, "java")
		loc, e := l.Resolve(root, "java")
		if e != nil || loc.Path != want {
			t.Fatalf("%+v => %v %v, want %s", l, loc, e, want)
		}
	}
	check("build", "", system, nil)
	cfg[""] = Config{Paths: []string{"~/.orz/bin"}}
	check("build", "", global, nil)
	cfg["build"] = Config{Paths: []string{filepath.Dir(ext)}}
	check("build", "", ext, nil)
	check("other", "", global, nil)
	cfg["lsp:jdtls"] = Config{Paths: []string{filepath.Dir(server)}, Env: map[string]string{"JAVA_HOME": "21"}}
	check("build", "jdtls", server, nil)
	env := Merge(cfg, nil, "build", "jdtls", "java").Environment(root)
	if !slices.Contains(env, "JAVA_HOME=21") || !slices.Contains(env, "PATH="+filepath.Dir(server)+sep+filepath.Dir(system)) {
		t.Fatal("server environment")
	}
	if os.Getenv("JAVA_HOME") != "unchanged" || !slices.Contains(Merge(cfg, nil, "build", "other", "java").Environment(root), "JAVA_HOME=unchanged") {
		t.Fatal("environment leaked")
	}
	override := func(path string) Config { return Config{Overrides: map[string]string{Key("java"): path}} }
	cfg["build"] = override(ext)
	check("build", "jdtls", ext, nil)
	cfg["lsp:jdtls"] = override(server)
	check("build", "jdtls", local, Settings{"lsp:jdtls": override(local)})
	check("build", "jdtls", server, nil)
	for _, p := range []string{"java", home, filepath.Join(home, "missing")} {
		if _, e := (Lookup{Override: p}).Resolve(root, "java"); e == nil {
			t.Fatal("invalid override fell through", p)
		}
	}
	t.Setenv("PATH", "."+sep+sep+filepath.Dir(local))
	if _, e := (Lookup{Paths: []string{"", "bin"}}).Resolve(root, "java"); e == nil {
		t.Fatal("implicit local executable")
	}
}
func TestToolNativeWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	for _, suffix := range []string{".cmd", ".bat"} {
		path := filepath.Join(dir, "bad"+suffix)
		if err := os.WriteFile(path, nil, 0755); err != nil {
			t.Fatal(err)
		}
		if _, err := (Lookup{Override: path}).Resolve("", "bad"); err == nil {
			t.Fatal(path)
		}
	}
	if _, err := (Lookup{}).Resolve("", "bad"); err == nil {
		t.Fatal("batch fallback")
	}
}

func TestToolProjectChoices(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix launchers")
	}
	root := t.TempDir()
	for _, tc := range []struct{ name, path string }{
		{"prettier", "node_modules/.bin/prettier"}, {"python", ".venv/bin/python"}, {"ruff", "venv/bin/ruff"}, {"phpcs", "vendor/bin/phpcs"}, {"gopls", "bin/gopls"}, {"gradle", "gradlew"}, {"mvn", "mvnw"}, {"./tools/build", "tools/build"},
	} {
		path := filepath.Join(root, tc.path)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0755); err != nil {
			t.Fatal(err)
		}
		if got := Project(root, tc.name); len(got) != 1 || got[0].Path != path {
			t.Fatal(tc.name, got)
		}
		t.Setenv("PATH", filepath.Dir(path))
		t.Setenv("GOBIN", filepath.Dir(path))
		if _, err := (Lookup{}).Resolve(root, tc.name); err == nil {
			t.Fatal("automatic project resolution", tc.name)
		}
	}
	if len(Project(root, "./../outside")) != 0 || len(Project(root, "tools/build")) != 0 {
		t.Fatal("unexpected project path")
	}
}
