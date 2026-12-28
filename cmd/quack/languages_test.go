package main

import (
	"bytes"
	"strings"
	"testing"
)

// A fresh 40-line viewport, without the editor's rendered row cache.
func BenchmarkLanguageSyntax(b *testing.B) {
	for _, sample := range []struct{ file, line string }{
		{"main.go", "func (s *Server) Serve(ctx context.Context) error { return s.run(ctx, 10) }"},
		{"main.rs", "pub fn greet<'a>(name: &'a str) -> String { format!(\"Hi, {}\", name) }"},
		{"main.py", "    return [f'{user.name}' for user in users if user.id != 123] # active"},
		{"main.cpp", "    const auto value = std::make_unique<Widget>(42); // create widget"},
		{"main.cs", "    public async Task<int> Count() => await store.CountAsync();"},
		{"Main.java", "    public static void main(String[] args) { System.out.println(\"Hello!\"); }"},
		{"main.swift", "    guard let item = cache.value(forKey: key) else { return nil }"},
		{"main.sql", "SELECT id, COUNT(*) FROM users WHERE active = TRUE GROUP BY id;"},
		{"main.sh", "for file in \"$@\"; do echo \"$file\"; done # show all files"},
		{"web.ts", "const items = data.map((item: Item) => item.name).join(', ');"},
	} {
		b.Run(sample.file, func(b *testing.B) {
			p := &themes[0]
			lines := bytes.Split([]byte(strings.Repeat(sample.line+"\n", 40)), []byte{'\n'})
			kind := syntaxFor(sample.file)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				state := syntax{kind: kind}
				for _, row := range lines {
					first := true
					for len(row) > 0 {
						n, _ := state.next(p, row, first)
						row, first = row[n:], false
					}
				}
			}
		})
	}
}

func TestNativeLanguageSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "main.RS", `#[derive(Debug)]
pub fn greet<'a>(name: &'a str) -> String {
  let msg = r#"a "quoted" word
// still raw"#;
  println!("{}", msg); /* foo
  bar */ return String::new();
}`, map[string]ink{"#[derive": p.gold, "pub": p.purple, "greet": p.function, "'a": p.teal, "str": p.teal,
		"String": p.teal, "// still raw\"#": p.green, "println!": p.function, "bar */": p.muted, "return": p.purple, "new": p.function})
	checkTokens(t, "main.go", "package main\nfunc render(buf []byte) error {\nmsg := `// raw\n# inside`\ndefer close(ch)\nreturn nil\n}", map[string]ink{
		"package": p.purple, "render": p.function, "byte": p.teal, "error": p.teal, "# inside`": p.green, "defer": p.purple, "close": p.function, "nil": p.gold})
	checkTokens(t, "calc.py", `@cache
async def café(n: int):
    """first
    # still docs"""
    half = n // 2 # division
    return f"{half}" if n else None`, map[string]ink{
		"@cache": p.gold, "async": p.purple, "café": p.function, "int": p.teal, "# still docs": p.green, "//": p.teal, "2": p.gold, "# division": p.muted, "return": p.purple, `f"`: p.green, "{": p.dim, "half": p.fg, "None": p.gold})
	checkTokens(t, "main.c", `#include <stdio.h>
#define LIMIT 0x2a
static int run(void) { /* block
  end */ return printf("text"); }`, map[string]ink{
		"#include": p.purple, "<stdio.h>": p.green, "#define": p.purple, "0x2a": p.gold, "static": p.purple, "int": p.teal, "run": p.function, "end */": p.muted, "printf": p.function})
	checkTokens(t, "header.hxx", `template<typename T> constexpr auto view(T value) {
 std::vector<int> xs;
 auto text = R"(first
 /* inside raw */)";
 return nullptr;
}`, map[string]ink{"template": p.purple, "typename": p.purple, "constexpr": p.purple, "view": p.function, "vector": p.teal, "/* inside raw */": p.green, "nullptr": p.gold})
	checkTokens(t, "Main.cs", `namespace Example;
public async Task<int> Read() {
  var s = @"say ""yes""
  // literal";
  await Next($"hi {s}");
  return 42;
}`, map[string]ink{"namespace": p.purple, "async": p.purple, "Task": p.teal, "int": p.teal, "Read": p.function, "// literal": p.green, "await": p.purple, "Next": p.function, `$"hi {s}"`: p.green, "42": p.gold})
	checkTokens(t, "Main.java", `@Override
public final String render() {
 return """
  // content
  """;
}`, map[string]ink{"@Override": p.gold, "final": p.purple, "String": p.teal, "render": p.function, "return": p.purple, "// content": p.green})
	checkTokens(t, "App.swift", `@MainActor
struct ContentView {
 func load() async throws -> String {
   guard let name = cache[key] else { return nil }
   return "hi"
 }
}`, map[string]ink{"@MainActor": p.gold, "struct": p.purple, "ContentView": p.teal, "load": p.function, "async": p.purple, "throws": p.purple, "String": p.teal, "guard": p.purple, "nil": p.gold})
}

func TestGoReceiverSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "app.go", "func (a *app) listLocal(selected string) {", map[string]ink{
		"a": p.fg, "*app": p.teal, "listLocal": p.function, "selected": p.fg, "string": p.teal,
	})
	checkTokens(t, "app.go", "func (*worker) run() int { return *ptr * scale }", map[string]ink{
		"*worker": p.teal, "run": p.function, "ptr": p.fg, "scale": p.fg,
	})
	checkTokens(t, "app.go", "func (q queue) size() int", map[string]ink{"q": p.fg, "queue": p.teal})
	checkTokens(t, "app.go", "func (s *stack[T]) pop() T", map[string]ink{"s": p.fg, "*stack": p.teal})
	checkTokens(t, "app.go", "f := func(r *http.Request, count int) {}", map[string]ink{
		"r": p.fg, "http": p.fg, "Request": p.teal, "count": p.fg,
	})
}

func TestGoMapSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "code.go", `var problems map[int]*diagnosticRow
var colors map[int]*semanticLine
var guides guideRun`, map[string]ink{
		"problems": p.fg, "colors": p.fg, "map": p.purple, "int": p.teal,
		"*diagnosticRow": p.teal, "*semanticLine": p.teal, "guides": p.fg, "guideRun": p.teal,
	})
	checkTokens(t, "code.go", `rows := make(map[index]map[[size]key][]*entry)
lookup := map[*node]time.Time{}
var product = values[i] * scale
value := counts[ptr] * factor`, map[string]ink{
		"index": p.teal, "size": p.fg, "key": p.teal, "*entry": p.teal,
		"*node": p.teal, "time": p.fg, "Time": p.teal,
		"product": p.fg, "scale": p.fg, "ptr": p.fg, "factor": p.fg,
	})
}

func TestGoStructSyntax(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "app.go", `type app struct {
	handlers       *editorHandlers
	syncUI         syncState
	comparison     *comparison
	resultList
	*session
	*painter
	openResult     chan response
	entries        []entry
	search, field, replacement input
	deadline       time.Time
}
func read() int { return *ptr * scale }`, map[string]ink{
		"handlers": p.fg, "*editorHandlers": p.teal, "syncUI": p.fg, "syncState": p.teal,
		"comparison": p.fg, "*comparison": p.teal, "resultList": p.teal, "*session": p.teal, "*painter": p.teal,
		"openResult": p.fg, "chan": p.purple, "response": p.teal, "entries": p.fg, "entry": p.teal,
		"search": p.fg, "field": p.fg, "replacement": p.fg, "input": p.teal, "time": p.fg, "Time": p.teal,
		"read": p.function, "ptr": p.fg, "scale": p.fg,
	})
	checkTokens(t, "app.go", "var cfg struct {\n"+
		"  nested struct { key token; *delegate } `json:\"}\"`\n"+
		"  // }\n  table map[index][]*record\n  Flags [count]flag\n  widget // embedded\n"+
		"  next /* link */ *node\n  hook func(string, int)\n}\n"+
		"var text = `struct {`\n*ptr = value", map[string]ink{
		"nested": p.fg, "key": p.fg, "token": p.teal, "*delegate": p.teal, "`json:\"}\"`": p.green,
		"// }": p.muted, "table": p.fg, "index": p.teal, "record": p.teal, "Flags": p.fg,
		"count": p.fg, "flag": p.teal, "widget": p.teal, "next": p.fg, "*node": p.teal,
		"hook": p.fg, "func": p.purple, "string": p.teal, "ptr": p.fg,
	})
}

func TestGoStructLookback(t *testing.T) {
	p := &themes[0]
	d := document{root: tiny("type app struct {\n\tvalue struct { child item }\n\t// }\nresultList\n}\nresultList\n")}
	check := func(line int, want ink) {
		t.Helper()
		s := d.syntaxAt(goCode, line, p)
		_, got := s.next(p, []byte("resultList"), true)
		if got != want {
			t.Errorf("line %d: got %x, want %x", line, got, want)
		}
	}
	check(3, p.teal)
	check(5, p.fg)
	check(3, p.teal)
	d.root = d.root.replace(0, d.root.start(1), "// struct {\n")
	check(3, p.fg)
}

func TestLanguageProfiles(t *testing.T) {
	p := &themes[0]
	for _, test := range []struct{ file, keyword string }{
		{"schema.SQL", "sElEcT"}, {"run.bash", "fi"}, {"run.ps1", "Foreach"}, {"index.php", "foreach"},
		{"app.kts", "suspend"}, {"hello.lua", "local"}, {"main.asm", "MOV"}, {"Rakefile", "require"},
		{"lib.dart", "factory"}, {"data.R", "repeat"}, {"shell.nix", "inherit"}, {"scene.gd", "extends"},
		{"Form.vb", "Dim"}, {"Macro.bas", "Sub"}, {"Jenkinsfile", "def"}, {"test.pl", "my"}, {"matrix.m", "parfor"},
		{"app.zig", "comptime"}, {"library.el", "defun"}, {"test.exs", "defmodule"}, {"main.mm", "@implementation"},
		{"lib.hs", "deriving"}, {"Demo.scala", "object"}, {"Form.pas", "BEGIN"}, {"main.f90", "SUBROUTINE"},
		{"test.erl", "receive"}, {"src.jl", "mutable"}, {"core.clj", "defn"}, {"test.gleam", "pub"},
		{"util.adb", "Procedure"}, {"script.fsx", "module"}, {"app.ml", "let"}, {"main.cbl", "PROGRAM-ID"},
		{"relations.pro", "is"}, {"token.sol", "contract"}, {"app.mojo", "fn"}, {"test.odin", "proc"}, {"Main.elm", "exposing"},
		{"Dockerfile", "FROM"}, {"Makefile", "ifdef"}, {"screen.frag", "uniform"},
	} {
		checkTokens(t, test.file, test.keyword, map[string]ink{test.keyword: p.purple})
	}
	checkTokens(t, "q.sql", `SeLeCt 'it''s fine', TRUE from items -- disabled`, map[string]ink{"SeLeCt": p.purple, "'it''s fine'": p.green, "TRUE": p.gold, "from": p.purple, "-- disabled": p.muted})
	checkTokens(t, "a.lua", "--[[ details\nmore ]] local s = [[text\n-- raw]]", map[string]ink{"more ]]": p.muted, "local": p.purple, "-- raw]]": p.green})
	checkTokens(t, "test.sh", "export X=$HOME\necho \"$X\" # shell", map[string]ink{"export": p.purple, "$HOME": p.teal, "echo": p.purple, "# shell": p.muted})
	checkTokens(t, "test.ps1", "Get-ChildItem $path <# doc\nend #> $True", map[string]ink{"Get-ChildItem": p.function, "$path": p.teal, "end #>": p.muted, "$True": p.gold})
	for _, path := range []string{"set.json", "project/bun.lock", "composer.lock", "package-lock.json"} {
		checkTokens(t, path, `{"test": true, "color": "#000"}`, map[string]ink{`"test"`: p.teal, "true": p.gold, `"#000"`: p.green})
	}
	checkTokens(t, "app.yml", "build-test: true # flag", map[string]ink{"build-test": p.teal, "true": p.gold, "# flag": p.muted})
	checkTokens(t, "project.toml", "[data]\nkey = 42", map[string]ink{"[data]": p.blue, "key": p.teal, "42": p.gold})
}

func TestLanguageFences(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "guide.md", "~~~C++\nconstexpr int x = 1;\n~~~\n~~~c#\nnamespace Test;\n~~~\n"+
		"~~~rust\n/* open\n~~~\n~~~MicroPython\ndef hello(x):\n~~~\n# End",
		map[string]ink{"constexpr": p.purple, "int": p.teal, "namespace": p.purple, "/* open": p.muted, "def": p.purple, "hello": p.function, "# End": p.blue})
	for i := range languages {
		lang := &languages[i]
		for _, ext := range strings.Fields(lang.ext) {
			name := "sample." + ext
			if lang.flags&dotfile != 0 {
				name = "." + ext
			}
			if got := syntaxFor(name); int(got) != i {
				t.Errorf("%s: expected %s, got %s", ext, lang.name, languages[got].name)
			}
		}
		if i > int(tsxCode) {
			tag := strings.ToLower(lang.name)
			if got := fenceKind([]byte(tag)); int(got) != i {
				t.Errorf("%s: wrong fence %d", tag, got)
			}
		}
	}
}

func TestLanguageContext(t *testing.T) {
	p := &themes[0]
	d := document{root: tiny(strings.Repeat("pass\n", 3000) + "'''begin\n# inside\n'''\n# end\n")}
	s := d.syntaxAt(pythonCode, 3001, p)
	if _, c := s.next(p, []byte("# inside"), true); c != p.green {
		t.Fatal("cannot recover triple quote")
	}
	s = d.syntaxAt(pythonCode, 3003, p)
	if _, c := s.next(p, []byte("# end"), true); c != p.muted {
		t.Fatal("unclosed triple quote")
	}
	d.root = d.root.replace(d.root.start(3000), d.root.start(3001), "pass\n")
	s = d.syntaxAt(pythonCode, 3001, p)
	if _, c := s.next(p, []byte("# inside"), true); c != p.muted {
		t.Fatal("stale quote after edit")
	}
}

func TestLanguageDetection(t *testing.T) {
	for _, tc := range []struct {
		name, body, label string
		kind              syntaxKind
	}{
		{"deno.lock", "{}", "JSON", jsonCode},
		{"flake.lock", "{}", "JSON", jsonCode},
		{"Pipfile.lock", "{}", "JSON", jsonCode},
		{"src/Cargo.lock", "version = 4", "TOML", tomlCode},
		{"pdm.lock", "[metadata]", "TOML", tomlCode},
		{"poetry.lock", "[[package]]", "TOML", tomlCode},
		{"uv.lock", "version = 1", "TOML", tomlCode},
		{"Podfile.lock", "PODS:", "YAML", yamlCode},
		{"pubspec.lock", "packages:", "YAML", yamlCode},
		{"yarn.lock", "__metadata:", "YAML", yamlCode},
		{"mix.lock", "%{}", "Elixir", elixirCode},
		{"index.lock", "123", "Plain text", plainCode},
		{"folder/view.m", "#import <Foundation/Foundation.h>", "Objective-C", objcCode},
		{"matrix.m", "% comment\nfunction x = getValue()", "MATLAB", matlabCode},
		{"logic.pl", "member(X, [_|T]) :- member(X, T).", "Prolog", prologCode},
		{"check.pl", "use strict;", "Perl", perlCode},
		{"tool", "#!/usr/bin/env python3\nprint(42)", "Python", pythonCode},
		{"run", "#!/bin/bash\nset -eu", "Shell", shellCode},
		{"app.INI", "[server]", "INI", iniCode},
		{"app.cfg", "key: value", "INI", iniCode},
		{"app.conf", "[server]", "INI", iniCode},
		{"tool.conf", "#!/bin/sh\necho ok", "Shell", shellCode},
		{"tool.cfg", "#!/usr/bin/env python3", "Python", pythonCode},
		{"src/.editorconfig", "root = true", "EditorConfig", editorConfigCode},
		{"src/.GITCONFIG", "[core]", "Git config", gitConfigCode},
		{".gitmodules", "[submodule]", "Git config", gitConfigCode},
		{"other.gitconfig", "plain", "Plain text", plainCode},
		{"other.editorconfig", "plain", "Plain text", plainCode},
		{"quack.desktop", "[Desktop Entry]", "Desktop Entry", desktopCode},
		{"worker@.service", "[Unit]", "systemd", systemdCode},
		{"system/worker.timer.d/local.conf", "[Timer]", "systemd", systemdCode},
		{"system/service.d/default.conf", "[Service]", "systemd", systemdCode},
		{"other.d/local.conf", "[server]", "INI", iniCode},
		{"other.unknown", "Just text", "Plain text", plainCode},
		{"schema.xml", "<example/>", "XML", htmlCode},
		{"example.h", "struct Foo {};", "C/C++", cppCode},
	} {
		a := scrollApp()
		a.current().Name = tc.name
		d, err := loadDoc(fixture(t, "sample", tc.body))
		must(t, err)
		defer d.close()
		a.current().doc = d
		kind, label := d.languageFor(tc.name)
		if label != tc.label || kind != tc.kind || a.mapKey(d).kind != kind {
			t.Errorf("%s: label %s, kind %d", tc.name, label, kind)
		}
		if k, l := d.languageFor("renamed.go"); k != goCode || l != fileType("renamed.go") {
			t.Fatal("stale language after rename")
		}
	}
}

func TestPlainTextHighlighting(t *testing.T) {
	const line = `func Hello() { return "123" + 42 } // comment`
	for _, name := range []string{"README", ".unknown", "notes.unknown", "notes.txt"} {
		checkTokens(t, name, line+"\n# heading", map[string]ink{line: themes[0].fg, "# heading": themes[0].fg})
	}
}

func TestGoModuleFiles(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "sub/go.mod", `module example.com/func/type
go 1.24
require (
	github.com/go/tool/v2 v2.0.1-rc.1 // indirect
)
replace a.b/c => ../range
retract [v1.0.0, v1.1.0]`, map[string]ink{
		"module": p.purple, "example.com/func/type": p.fg, "1.24": p.gold, "require": p.purple,
		"github.com/go/tool/v2": p.fg, "v2.0.1-rc.1": p.gold, "// indirect": p.muted,
		"replace": p.purple, "=>": p.teal, "../range": p.fg, "retract": p.purple, "v1.0.0": p.gold, "v1.1.0": p.gold})
	checkTokens(t, "go.work", "use ./cmd", map[string]ink{"use": p.purple, "./cmd": p.fg})
	const sum = "github.com/go/type v1.2.3/go.mod h1:ab//func+12="
	checkTokens(t, "go.sum", sum, map[string]ink{
		"github.com/go/type": p.fg, "v1.2.3": p.gold, "/go.mod": p.dim, "h1:ab//func+12=": p.green})
	for name, label := range map[string]string{"go.mod": "Go module", "go.work": "Go workspace", "go.sum": "Go checksums", "go.work.sum": "Go checksums"} {
		if got := fileType(name); got != label {
			t.Errorf("%s has label %q, want %q", name, got, label)
		}
	}
}

func TestLiteralQuotesInProse(t *testing.T) {
	for _, path := range []string{"README.md", "notes.markdown", "article.mdx", "notes.txt", "log.unknown", "README"} {
		t.Run(path, func(t *testing.T) {
			d := &document{path: path, carets: []cursor{point(0)}}
			for i := 1; i <= 3; i++ {
				d.typeText("`", true)
				if got := contents(d.root); got != strings.Repeat("`", i) || d.main() != point(i) {
					t.Fatalf("backtick %d produced %q at %v", i, got, d.main())
				}
			}
			d.set(point(0))
			d.typeText("`", true)
			if got := contents(d.root); got != "````" {
				t.Fatal("skipped an existing backtick", got)
			}
			d.carets = []cursor{{0, 1}, {2, 3}}
			d.typeText("'", true)
			d.typeText("\"", true)
			if got := contents(d.root); got != "'\"`'\"`" {
				t.Fatalf("multiple cursors produced %q", got)
			}
		})
	}
}

func TestQuotePairingByLanguage(t *testing.T) {
	for _, tc := range []struct{ file, pairs string }{
		{"main.go", "'\"`"}, {"app.tsx", "'\"`"}, {"app.js", "'\"`"},
		{"main.py", "'\""}, {"data.json", "\""}, {"data.json5", "'\""},
		{"app.ini", "'\""}, {"test.service", "'\""}, {".gitconfig", "\""}, {"quack.desktop", "\""}, {".editorconfig", ""},
	} {
		for _, quote := range []string{"'", "\"", "`"} {
			d := &document{path: tc.file, carets: []cursor{point(0)}}
			d.typeText(quote, true)
			want := quote
			if strings.Contains(tc.pairs, quote) {
				want += quote
			}
			if got := contents(d.root); got != want || d.main() != point(1) {
				t.Errorf("%s got %q at %v, want %q at 1", tc.file, got, d.main(), want)
			}
		}
	}
}

// Include incomplete delimiters and cut-off identifiers from a scrolled
// viewport. Every token must advance without splitting UTF-8.
func TestLanguageTokenProgress(t *testing.T) {
	for i := int(goCode); i < len(languages); i++ {
		name := "." + strings.Fields(languages[i].ext)[0]
		for _, sample := range []string{"# @ $ αβ🙂 <\n.0x -1.2e-6 \tvar", "r", "br##", "r###\"λ\n\"#\n\"###", "@\"", "'''", "b'α'", "/* / **/ //", "'''unfinished\n#\n'''\n", "0.", "$", "a-b-c: 123", "b", "##", "a'λ", "do\n\t\"héllo\\", "''", "(*λ*) #="} {
			checkTokens(t, name, sample, nil)
		}
	}
}

func TestLanguageTokenAllocations(t *testing.T) {
	p := &themes[0]
	line := []byte("  const value = getValue(0xff, \"demo\") + 12.5; // text")
	for i := int(goCode); i < len(languages); i++ {
		// AllocsPerRun warms up each language before counting.
		allocs := testing.AllocsPerRun(25, func() {
			s := syntax{kind: syntaxKind(i)}
			for pos := 0; pos < len(line); {
				n, _ := s.next(p, line[pos:], pos == 0)
				pos += n
			}
		})
		if allocs != 0 {
			t.Errorf("%s: %v allocations per line", languages[i].name, allocs)
		}
	}
}

// A cold jump (or edit) invalidates the remembered line states. Keep the
// bounded lookback cheap even when none of the preceding rows are on screen.
func BenchmarkLanguageContext(b *testing.B) {
	for _, sample := range []struct{ name, line string }{
		{"main.go", "func sum(x, y int) int { return x + y } // total\n"},
		{"data.py", "    return [get_value(key) for key in mapping if key != 'name']\n"},
		{"main.c", "    result = callback(value, count * stride);\n"},
		{"main.cpp", "    auto item = node.as<std::vector<int>>();\n"},
		{"main.rs", "    let item = collection.get(id).unwrap_or_default();\n"},
	} {
		b.Run(sample.name, func(b *testing.B) {
			kind := syntaxFor(sample.name)
			d := document{root: tiny(strings.Repeat(sample.line, 500)), syntax: &syntaxCache{}}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				d.syntax.root = nil
				d.syntaxAt(kind, 400, &themes[0])
			}
		})
	}
}

func TestLanguageSpanLookback(t *testing.T) {
	p := &themes[0]
	for i := int(goCode); i < len(languages); i++ {
		kind := syntaxKind(i)
		l := &languages[i]
		var openers []string
		if l.comments.open != "" {
			openers = append(openers, l.comments.open)
		}
		if l.flags&backtick != 0 {
			openers = append(openers, "`")
		}
		if l.flags&tripleDouble != 0 {
			openers = append(openers, `"""`)
		}
		if l.flags&tripleSingle != 0 {
			openers = append(openers, "'''")
		}
		switch kind {
		case rustCode:
			openers = append(openers, `r"`, `br##"`)
		case csharpCode:
			openers = append(openers, `$@"`)
		case cppCode:
			openers = append(openers, `R"(`)
		case luaCode:
			openers = append(openers, "[[")
		case nixCode:
			openers = append(openers, "''")
		}
		for _, open := range openers {
			d := document{root: tiny("  " + open + " start\nnext line\n")}
			if s := d.syntaxAt(kind, 1, p); s.lex.span == 0 {
				t.Errorf("%s: missed %q during lookback", l.name, open)
			}
		}
	}
}
