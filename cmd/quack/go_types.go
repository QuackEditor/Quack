package main

import (
	"bytes"
	"context"
	"go/scanner"
	"go/token"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// An unqualified conversion T(x) looks exactly like a call. Keep one
// directory's declaration names, never the source or a syntax tree.
type goTypeNames map[string]bool
type goTypeFiles map[string]*goTypeNames

type goTypeIndex struct {
	dir     string
	files   goTypeFiles
	pending <-chan goTypeFiles
	cancel  context.CancelFunc
}

func (g *goTypeIndex) stop() {
	if g.cancel != nil {
		g.cancel()
		g.cancel, g.pending = nil, nil
	}
}

func (a *app) indexGoTypes(refresh bool) {
	name := a.activeName()
	if a.remote != nil || a.root == "" || !strings.HasSuffix(name, ".go") || !filepath.IsLocal(name) {
		return
	}
	dir := filepath.Dir(name)
	g := &a.goTypes
	if dir == g.dir && !refresh {
		return
	}
	g.stop()
	if dir != g.dir {
		g.dir, g.files = dir, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	out := make(chan goTypeFiles, 1)
	g.cancel, g.pending = cancel, out
	path := filepath.Join(a.root, dir)
	go func() { out <- readGoTypes(ctx, path) }()
}

func (a *app) pollGoTypes() {
	g := &a.goTypes
	select {
	case g.files = <-g.pending:
		g.stop()
		a.paint = true
	default:
	}
}

func (a *app) codeSyntax(d *document, kind syntaxKind, line int) syntax {
	s := d.syntaxAt(kind, line, a.palette)
	if kind == goCode && a.goTypes.files != nil {
		name := a.paneName(d)
		if filepath.Dir(name) == a.goTypes.dir {
			s.goTypes = a.goTypes.files[filepath.Base(name)]
		}
	}
	return s
}

// Bound background work independently of the size of the project. Skip
// links, devices and large generated files. No go command is run.
func readGoTypes(ctx context.Context, dir string) goTypeFiles {
	f, err := os.Open(dir)
	if err != nil {
		return nil
	}
	defer f.Close()
	entries, _ := f.ReadDir(1024)
	files := make(goTypeFiles)
	packages := make(map[string]*goTypeNames)
	buf := make([]byte, 128<<10)
	remaining := 4 << 20
	for _, entry := range entries {
		if ctx.Err() != nil || remaining <= 0 {
			break
		}
		name := entry.Name()
		if !strings.HasSuffix(name, ".go") || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() || info.Size() > int64(min(len(buf), remaining)) {
			continue
		}
		file, err := os.Open(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		src := buf[:info.Size()]
		_, err = io.ReadFull(file, src)
		file.Close()
		remaining -= len(src)
		if err == nil {
			files[name] = goDeclarations(packages, src)
		}
	}
	return files
}

// The scanner skips comments and quoted examples, including raw strings.
func goDeclarations(packages map[string]*goTypeNames, src []byte) *goTypeNames {
	var scan scanner.Scanner
	file := token.NewFileSet().AddFile("", -1, len(src))
	scan.Init(file, src, func(token.Position, string) {}, 0)
	if _, tok, _ := scan.Scan(); tok != token.PACKAGE {
		return nil
	}
	_, tok, pkg := scan.Scan()
	if tok != token.IDENT {
		return nil
	}
	names := packages[pkg]
	if names == nil {
		names = &goTypeNames{}
		packages[pkg] = names
	}
	// Most files declare types near the top. Avoid tokenizing the
	// function bodies below the last possible declaration.
	var last token.Pos
	for i := 0; i < len(src); {
		at := bytes.Index(src[i:], []byte("type"))
		if at < 0 {
			break
		}
		at += i
		i = at + len("type")
		if i < len(src) && !ident(src[i]) && (at == 0 || !ident(src[at-1])) {
			last = file.Pos(at)
		}
	}
	depth, group, start := 0, false, false
	for {
		pos, tok, lit := scan.Scan()
		if !group && pos > last {
			return names
		}
		switch tok {
		case token.EOF:
			return names
		case token.LBRACE, token.LPAREN:
			depth++
		case token.RBRACE, token.RPAREN:
			if depth == 0 {
				group = false
			} else {
				depth--
			}
		case token.TYPE:
			if depth == 0 {
				switch _, t, name := scan.Scan(); t {
				case token.IDENT:
					(*names)[name] = true
				case token.LPAREN:
					group, start = true, true
				}
			}
		case token.SEMICOLON:
			start = group && depth == 0
		case token.IDENT:
			if group && start {
				(*names)[lit] = true
				start = false
			}
		}
	}
}
