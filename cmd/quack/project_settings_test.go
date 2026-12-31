package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEditorConfigSave(t *testing.T) {
	a := replaceApp(t, map[string]string{
		".editorconfig":     "root = true\n[*]\nindent_style = space\nindent_size = 3\ntrim_trailing_whitespace = true\ninsert_final_newline = true\n",
		"sub/.editorconfig": "[*.{go,js}]\nindent_size = 5\nend_of_line = crlf\n",
		"sub/a.go":          "x  \ny\t",
	})
	a.open("sub/a.go")
	d := a.doc()
	if d.indent.Tabs || d.indent.Size != 5 || d.eol != "\r\n" || d.dirty() {
		t.Fatal(d.rules, d.indent, d.eol)
	}
	a.typed("z")
	if !a.saveFiles(false) || !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	b, err := os.ReadFile(filepath.Join(a.root, "sub/a.go"))
	must(t, err)
	if string(b) != "zx\r\ny\r\n" || contents(d.root) != string(b) || d.dirty() {
		t.Fatalf("%q %q", b, contents(d.root))
	}
}

func TestProjectSettingsPrecedence(t *testing.T) {
	a := replaceApp(t, map[string]string{".editorconfig": "[*]\nindent_size = 3\n", ".quack/settings.json": `{"editor":{"indent_size":4,"word_wrap":true},"languages":{"go":{"indent_size":6,"format_on_save":false}},"exclude":["skip/**"]}`, "skip/a.go": "unique_test"})
	a.open("a.go")
	if a.doc().indent.Size != 6 || !a.wrapEnabled("a.go") || a.doc().rules.get("format_on_save") != "false" {
		t.Fatal(a.doc().rules)
	}
	a.setIndent(&indentation{Size: 8})
	a.reloadProjectSettings()
	if a.doc().indent.Size != 8 {
		t.Fatal("file override lost")
	}
	a.search.set("unique_test")
	a.scheduleSearch()
	settleWorld(t, a)
	if a.matchCount != 0 {
		t.Fatal(a.results)
	}
}
