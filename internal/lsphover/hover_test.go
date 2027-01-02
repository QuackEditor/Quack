package lsphover

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

func testHover(t *testing.T, language, kind, value string) lspbridge.HoverContent {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"contents": map[string]string{"value": value, "kind": kind}})
	if err != nil {
		t.Fatal(err)
	}
	blocks, err := Decode(raw, language)
	if err != nil {
		t.Fatal(err)
	}
	body := lspbridge.CompactHover(blocks)
	end := 0
	for _, r := range body.Runs {
		if r.Start < end || r.End <= r.Start || r.End > len(body.Hover) {
			t.Fatalf("invalid run %+v in %q", r, body.Hover)
		}
		end = r.End
	}
	return body
}

func TestHoverMarkdown(t *testing.T) {
	body := testHover(t, "typescript", "markdown", "```typescript\nfunction f(): string\n```\nSee **`f()`** or [MDN Reference](https://developer.mozilla.org/docs/Foo_(test)) and https://example.com/doc.")
	if body.Hover != "function f(): string\nSee f() or MDN Reference and https://example.com/doc." || len(body.Runs) != 4 {
		t.Fatal(body)
	}
	sig, bold, link, auto := body.Runs[0], body.Runs[1], body.Runs[2], body.Runs[3]
	if sig.Language != "typescript" || sig.Style != lspbridge.CodeBlock || bold.Style != lspbridge.Strong|lspbridge.InlineCode {
		t.Fatal("lost code or nested emphasis", body.Runs)
	}
	if body.Hover[link.Start:link.End] != "MDN Reference" || !strings.HasSuffix(link.URL, "Foo_(test)") || auto.URL != "https://example.com/doc" {
		t.Fatal("link boundaries", body.Runs)
	}
	body = testHover(t, "go", "markdown", "# Title\n\n> *quoted* &amp; escaped \\*text\\*\n\n- first\n- second\n\n1. one\n2. two\n\nSee [**docs**][id].\n\n[id]: https://example.com/x \"more\"\n\n~~~go\nfunc Star() {\n\n    a := \"**literal**\"\n}\n~~~")
	if body.Hover != "Title\nquoted & escaped *text*\n• first\n• second\n1. one\n2. two\nSee docs.\nfunc Star() {\n\n    a := \"**literal**\"\n}" {
		t.Fatalf("unexpected display text %q", body.Hover)
	}
	if body.Runs[0].Style&lspbridge.Heading == 0 || body.Runs[1].Style != lspbridge.Quote|lspbridge.Emphasis || body.Runs[len(body.Runs)-1].Language != "go" {
		t.Fatal(body.Runs)
	}
	blocks, err := Decode([]byte(`{"contents":[{"language":"rust","value":"fn x() -> *const i32"},"**docs**"]}`), "rust")
	body = lspbridge.CompactHover(blocks)
	if err != nil || body.Hover != "fn x() -> *const i32\ndocs" || len(body.Runs) != 2 || body.Runs[0].Language != "rust" || body.Runs[1].Style != lspbridge.Strong {
		t.Fatal(body, err)
	}
}

func TestHoverLiteralAndUnsafeLinks(t *testing.T) {
	value := "**bold** and [doc](https://developer.mozilla.org/)"
	body := testHover(t, "typescript", "plaintext", value)
	if body.Hover != value || len(body.Runs) != 0 {
		t.Fatal("parsed plaintext", body)
	}
	for _, url := range []string{"file:///etc/hosts", "command:run", "javascript:void(0)", "https://", "https://name:pw@example.com"} {
		body = testHover(t, "go", "markdown", "[x]("+url+")")
		for _, run := range body.Runs {
			if run.URL != "" {
				t.Fatal("unexpected link", run.URL)
			}
		}
	}
	body = testHover(t, "go", "markdown", "![photo](https://example.com/photo)\n\n`https://example.com/literal`\n\n<script>ignored</script>")
	if body.Hover != "photo\nhttps://example.com/literal" || len(body.Runs) != 1 || body.Runs[0].URL != "" {
		t.Fatal(body)
	}
}

func TestTypeScriptHoverMDN(t *testing.T) {
	mdnURL := func(body lspbridge.HoverContent) string {
		t.Helper()
		var dest string
		for _, run := range body.Runs {
			if run.URL == "" {
				continue
			}
			if dest != "" || body.Hover[run.Start:run.End] != "MDN Reference" {
				t.Fatal("expected one inline reference", body)
			}
			dest = run.URL
		}
		return dest
	}
	signature := "```typescript\n(method) Array<number>.map<U>(callback: (v: number) => U): U[]\n```"
	raw := signature + "\nMaps values.\n\n*@param* `callback` — Transform.\n\n[MDN Reference](https://developer.mozilla.org/docs/explicit)"
	body := testHover(t, "typescript", "markdown", raw)
	if mdnURL(body) != "https://developer.mozilla.org/docs/explicit" || !strings.Contains(body.Hover, "@param callback") {
		t.Fatal("explicit link must take priority", body)
	}
	for signature, path := range map[string]string{
		"(method) Array<number>.map<U>(callback: ...): U[]":            "Array/map",
		"(method) Math.sin(x: number): number":                         "Math/sin",
		"(method) ReadonlyMap<string, Array<number>>.get(key: string)": "Map/get",
		"(method) Float32Array<ArrayBuffer>.set(a: ArrayLike<number>)": "TypedArray/set",
		"(method) ArrayConstructor.from<T>(input: ArrayLike<T>)":       "Array/from",
		"var Math: Math":                  "Math",
		"const map: () => void":           "",
		"(method) MyType.map()":           "",
		"(method) Array<string>.custom()": "",
		"(method) Math.sinister()":        "",
	} {
		body := testHover(t, "javascript", "markdown", "```ts\n"+signature+"\n```")
		if path != "" {
			path = jsDocs + path
		}
		if got := mdnURL(body); got != path {
			t.Errorf("%s got %q want %q", signature, got, path)
		}
	}
	if mdnURL(testHover(t, "go", "markdown", signature)) != "" {
		t.Fatal("inferred JS link for Go")
	}
}

func TestHoverTableDocument(t *testing.T) {
	const table = "|Method|Reference|\n|---|---|\n|`map`|[docs](https://developer.mozilla.org/docs/explicit)|"
	const sig = "~~~ts\n(method) Array<number>.map<U>(callback: ...): U[]\n~~~"
	raw, err := json.Marshal(map[string]string{"contents": sig + "\n\n" + table + "\n\n" + table})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := Decode(raw, "typescript")
	if err != nil {
		t.Fatal(err)
	}
	wire, err := json.Marshal(lspbridge.Reply{HoverBlocks: doc})
	if err != nil {
		t.Fatal(err)
	}
	var reply lspbridge.Reply
	if err := json.Unmarshal(wire, &reply); err != nil {
		t.Fatal(err)
	}
	body := lspbridge.CompactHover(reply.HoverBlocks)
	if len(body.Tables) != 2 || strings.Contains(body.Hover, "MDN Reference") {
		t.Fatal("lost table boundaries or added a duplicate MDN link", body)
	}
	for _, grid := range body.Tables {
		if len(grid.Rows) != 2 || body.Hover[grid.Start:grid.End] != "Method  │  Reference\nmap  │  docs" {
			t.Fatal("table range", grid)
		}
		cells := grid.Rows[1].Cells
		span := cells[1][0]
		if !cells[0][0].Code() || span.URL != "https://developer.mozilla.org/docs/explicit" || body.Hover[span.Start:grid.End] != "docs" {
			t.Fatal("lost inline style or link", cells)
		}
	}
	for _, body := range []lspbridge.HoverContent{
		testHover(t, "go", "plaintext", table),
		testHover(t, "go", "markdown", "~~~go\n"+table+"\n~~~"),
	} {
		if body.Hover != table || len(body.Tables) != 0 {
			t.Fatal("parsed a literal table", body)
		}
	}
}
