package main

import (
	"bytes"
	"fmt"
	"html/template"
	"io/fs"
	"os"
	"path"
	"regexp"
	"strings"
	"unicode"

	chroma "github.com/alecthomas/chroma/v2/formatters/html"
	"github.com/yuin/goldmark"
	highlight "github.com/yuin/goldmark-highlighting/v2"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/text"
)

const docsRoot = "/extensions/docs/"

type docLink struct {
	Label, URL string
	Sub        bool
}

type docSection struct {
	Title string
	Links []docLink
}

type docResult struct {
	Title, URL, Text string
	Page             string `json:",omitempty"`
	Alias            string `json:",omitempty"`
}

type document struct {
	File, Title, Description, URL string
	Root, Source                  string
	Body                          template.HTML
	Sections                      []docSection
	Contents                      []docLink
	Search                        []docResult
	Previous, Next                *docLink
}

func (d *document) Home() bool { return d.File == "README.md" }

// The directory consumes Markdown only. Neither links nor front matter can
// choose an output path. Raw HTML is disabled in Goldmark's default renderer.
var docName = regexp.MustCompile("^(README|[a-z0-9-]+(/[a-z0-9-]+)*)[.]md$")

type docSource struct {
	*document
	root   ast.Node
	source []byte
	ids    map[string]bool
}

// GitHub removes punctuation from heading links (documents.edit -> documentsedit)
// and numbers repeats, including links such as permissions.targets[].
func (s *docSource) heading(h *ast.Heading) {
	label := string(h.Text(s.source))
	base := strings.Map(func(r rune) rune {
		switch {
		case r == ' ':
			return '-'
		case r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r):
			return unicode.ToLower(r)
		}
		return -1
	}, label)
	id := base
	for i := 1; s.ids[id]; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	s.ids[id] = true
	h.SetAttributeString("id", []byte(id))
	result := docResult{Title: label, URL: s.URL}
	if h.Level == 2 || h.Level == 3 {
		s.Contents = append(s.Contents, docLink{Label: label, URL: "#" + id, Sub: h.Level == 3})
		result.URL += "#" + id
		result.Page = s.Title
	} else if h != s.root.FirstChild() {
		return
	}
	result.Text = sectionText(h, s.source)
	s.Search = append(s.Search, result)
}

// Keep examples and signatures searchable under the heading they belong to.
// In particular, type members and error codes often appear only in code.
func sectionText(h *ast.Heading, source []byte) string {
	var body strings.Builder
	// Read inline text without link destinations, keeping a space between
	// adjacent blocks (including list items and table cells).
	var collect func(ast.Node)
	collect = func(n ast.Node) {
		if n.Type() == ast.TypeBlock {
			body.WriteByte(' ')
		}
		switch v := n.(type) {
		case *ast.Text:
			body.Write(v.Value(source))
			if v.SoftLineBreak() || v.HardLineBreak() {
				body.WriteByte(' ')
			}
		case *ast.FencedCodeBlock, *ast.CodeBlock, *ast.AutoLink, *ast.String:
			body.Write(n.Text(source))
		default:
			for child := n.FirstChild(); child != nil; child = child.NextSibling() {
				collect(child)
			}
		}
	}
	for n := h.NextSibling(); n != nil; n = n.NextSibling() {
		if next, ok := n.(*ast.Heading); ok && next.Level <= 3 {
			break
		}
		collect(n)
	}
	return strings.Join(strings.Fields(body.String()), " ")
}

func readDocs(dir string) ([]*document, error) {
	return readCollection(dir, docsRoot, "https://github.com/QuackEditor/extensions/blob/main/docs/")
}

var screenshot = regexp.MustCompile(`^images/[a-z0-9-]+[.]png$`)

func readCollection(dir, base, source string) ([]*document, error) {
	md := goldmark.New(goldmark.WithExtensions(extension.GFM,
		highlight.NewHighlighting(highlight.WithFormatOptions(chroma.WithClasses(true)))))
	files := map[string]*docSource{}
	root := os.DirFS(dir)
	err := fs.WalkDir(root, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("symlink in docs: %s", name)
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".md") {
			return nil
		}
		if !docName.MatchString(name) {
			return fmt.Errorf("unsupported docs path: %s", name)
		}
		src, err := fs.ReadFile(root, name)
		if err != nil {
			return err
		}
		d := &document{File: name, URL: base, Root: base, Source: source + name}
		if !d.Home() {
			d.URL += strings.TrimSuffix(name, ".md") + "/"
		}
		s := &docSource{d, md.Parser().Parse(text.NewReader(src)), src, map[string]bool{}}
		title, ok := s.root.FirstChild().(*ast.Heading)
		if !ok || title.Level != 1 {
			return fmt.Errorf("%s must start with a title", name)
		}
		d.Title = string(title.Text(src))
		if lead, ok := title.NextSibling().(*ast.Paragraph); ok {
			d.Description = string(lead.BaseNode.Text(src))
		}
		for n := s.root.FirstChild(); n != nil; n = n.NextSibling() {
			if h, ok := n.(*ast.Heading); ok {
				s.heading(h)
			}
		}
		files[name] = s
		return nil
	})
	if err != nil {
		return nil, err
	}
	home := files["README.md"]
	if home == nil {
		return nil, fmt.Errorf("missing docs/README.md")
	}
	// Use the grouped lists in the landing page for both navigation and reading order.
	sections := []docSection{}
	pages := []*document{home.document}
	order := []docLink{{Label: "Overview", URL: base}}
	listed := map[string]bool{home.File: true}
	for name, s := range files {
		err = ast.Walk(s.root, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
			if !entering {
				return ast.WalkContinue, nil
			}
			if h, ok := node.(*ast.Heading); ok && s == home && h.Level == 2 {
				sections = append(sections, docSection{Title: string(h.Text(s.source))})
			}
			if img, ok := node.(*ast.Image); ok && base == "/docs/" {
				file := string(img.Destination)
				info, err := fs.Stat(root, file)
				if !screenshot.MatchString(file) || err != nil || !info.Mode().IsRegular() || len(img.Text(s.source)) == 0 {
					return ast.WalkStop, fmt.Errorf("%s: invalid screenshot or missing description: %s", name, file)
				}
				img.Destination = []byte(base + file)
			}
			link, ok := node.(*ast.Link)
			if !ok {
				return ast.WalkContinue, nil
			}
			raw := string(link.Destination)
			if strings.HasPrefix(raw, "https://") || strings.HasPrefix(raw, "http://") {
				return ast.WalkContinue, nil
			}
			file, anchor, _ := strings.Cut(raw, "#")
			target := s
			if file != "" {
				target = files[path.Join(path.Dir(name), file)]
			}
			if target == nil || anchor != "" && !target.ids[anchor] {
				return ast.WalkStop, fmt.Errorf("%s: broken link to %s", name, raw)
			}
			dest := target.URL
			if anchor != "" {
				dest += "#" + anchor
			}
			link.Destination = []byte(dest)
			if s == home && link.Parent().Parent().Kind() == ast.KindListItem {
				if len(sections) == 0 || listed[target.File] || anchor != "" {
					return ast.WalkStop, fmt.Errorf("invalid navigation entry: %s", raw)
				}
				item := docLink{Label: string(link.Text(s.source)), URL: dest}
				section := &sections[len(sections)-1]
				section.Links = append(section.Links, item)
				order = append(order, item)
				pages = append(pages, target.document)
				listed[target.File] = true
			}
			return ast.WalkContinue, nil
		})
		if err != nil {
			return nil, err
		}
		var buf bytes.Buffer
		if err = md.Renderer().Render(&buf, s.source, s.root); err != nil {
			return nil, err
		}
		s.Body = template.HTML(buf.String())
	}
	for file := range files {
		if !listed[file] {
			return nil, fmt.Errorf("add %s to the lists in docs/README.md", file)
		}
	}
	for i, d := range pages {
		d.Sections = sections
		// A guide can have a shorter name in the chapter list.
		if d.Title != order[i].Label {
			d.Search[0].Alias = order[i].Label
		}
		if i > 0 {
			d.Previous = &order[i-1]
		}
		if i+1 < len(pages) {
			d.Next = &order[i+1]
		}
	}
	return pages, nil
}
