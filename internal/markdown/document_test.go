package markdown

import (
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/registry"
)

func TestReadmeSource(t *testing.T) {
	e := registry.Entry{Name: "Pond", Readme: "Wrong text", ReadmeMarkdown: "Pond\n\nInstall\n\nJust a short paragraph\n\n• Literal  │  Value\n\n## **A subheading** with punctuation!\n\nSetext heading\n---\n\n`https://example.com` and https://example.com\n\n~~~\n## Code\n~~~"}
	var kinds []string
	for _, l := range Readme(e) {
		if l.Kind == "space" {
			continue
		}
		kinds = append(kinds, l.Kind)
		for _, span := range l.Parts {
			if span.URL != "" || span.Text == e.Readme {
				t.Error(span)
			}
		}
		if l.Kind == "code" && l.Parts[0].Text != "## Code" {
			t.Fatal(l.Parts)
		}
	}
	if got := strings.Join(kinds, ","); got != "paragraph,paragraph,paragraph,paragraph,subheading,subheading,paragraph,code" {
		t.Fatal(got)
	}
}

func TestReadmeLinks(t *testing.T) {
	e := registry.Entry{Repository: "https://github.com/org/repo.git", Commit: strings.Repeat("a", 40),
		ReadmeMarkdown: "[source](src/main.ts) [escape](../main) [bad](javascript:alert) [user](https://user@example.com) <https://example.com> ![preview](https://example.com/image.jpg) &#x202e;\n\n<script>alert(1)</script>"}
	var links []string
	for _, l := range Readme(e) {
		for _, part := range l.Parts {
			if part.URL != "" {
				links = append(links, part.URL)
			}
			if strings.ContainsAny(part.Text, "\u202e<>") || strings.Contains(part.Text, "alert(") {
				t.Error(part)
			}
		}
	}
	if len(links) != 2 || links[0] != e.WebURL()+"/blob/"+e.Commit+"/src/main.ts" || links[1] != "https://example.com" {
		t.Fatal(links)
	}
}

func TestPageBlocks(t *testing.T) {
	doc := Page("# One\n\n## Two\n\n| A | B |\n|---|---|\n| é | [click](https://example.org/) |\n\n~~~go\nvar x = 1\n~~~\n\nhttps://example.org/ [unsafe](file:///tmp/x)")
	text := doc.IndexText()
	if len(doc) != 10 || doc[0].Kind != "heading" || doc[2].Kind != "subheading" || !doc[4].First || doc[5].First || doc[7].Language != "go" {
		t.Fatalf("lost page structure: %+v", doc)
	}
	link := doc[5].Cells[1][0]
	if !strings.HasPrefix(text[link.Start:], "click") || link.URL != "https://example.org/" || doc[9].Parts[0].URL != link.URL || doc[9].Parts[2].URL != "" {
		t.Fatal("incorrect text offsets or links", doc, text)
	}
}
