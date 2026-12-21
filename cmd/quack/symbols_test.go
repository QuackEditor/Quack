package main

import (
	"context"
	"testing"
)

func TestSymbols(t *testing.T) {
	for kind, s := range map[syntaxKind]string{
		goCode:     "type Scan struct {}\nfunc (s *Scan) Read() {}",
		jsCode:     "export async function Scan() {}\nconst Read = () => {}",
		tsCode:     "export interface Scan {}\nclass Read {}",
		jsxCode:    "class Scan {\n Read() {\n  if (true) {",
		tsxCode:    "type Scan = {}\nexport const Read = (x:string) => <p/>",
		rustCode:   "pub struct Scan;\npub async fn Read() {}",
		pythonCode: "class Scan:\n async def Read(self):",
		markdown:   "# Scan\n~~~\n# Hidden\n~~~\n## Read",
		cppCode:    "struct Scan {\n int Read(int n) {",
	} {
		list, err := scanSymbols(context.Background(), tiny(s), kind)
		must(t, err)
		if len(list) != 2 || list[0].name != "Scan" || list[1].name != "Read" {
			t.Fatal(kind, list)
		}
	}
	a := previewApp(t)
	a.open("a.go")
	a.doc().root = tiny("type NotHere int\nfunc scanFile() {}")
	press(a, "P", ctrl)
	a.typed("@scan")
	a.runSearch()
	if len(a.results) != 1 || a.resultSelect != 0 {
		t.Fatal(a.results)
	}
	press(a, "Return", 0)
	if a.doc().main().Head != 22 || a.quick || len(a.nav.back) == 0 {
		t.Fatal(a.doc().main(), a.quick)
	}
}
