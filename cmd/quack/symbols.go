package main

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"strings"
	"sync"
)

type symbolCache struct {
	version uint64
	kind    syntaxKind
	list    []declaration
}
type declaration struct {
	name     string
	row, pos int
}

// Breadcrumbs and outline searches share the same immutable expressions.
// Compile only for languages actually encountered.
var patternsByLanguage sync.Map // syntaxKind -> []*regexp.Regexp

func symbolRules(kind syntaxKind) []*regexp.Regexp {
	if rules, ok := patternsByLanguage.Load(kind); ok {
		return rules.([]*regexp.Regexp)
	}
	rules, _ := patternsByLanguage.LoadOrStore(kind, compileSymbolRules(kind))
	return rules.([]*regexp.Regexp)
}

// Every rule captures the declaration name.
func compileSymbolRules(kind syntaxKind) []*regexp.Regexp {
	const id = "([\\pL_$][\\pL\\pN_$]*)"
	var patterns []string
	switch kind {
	case goCode:
		patterns = []string{"func\\s+(?:\\([^)]*\\)\\s*)?" + id, "type\\s+" + id}
	case jsCode, jsxCode, tsCode, tsxCode:
		const prefix = "(?:(?:export|default|declare|abstract|async)\\s+)*"
		patterns = []string{prefix + "(?:class|interface|enum|type|namespace|function\\s*\\*?)\\s+" + id + "(?:\\s|[<({=:]|$)",
			prefix + "(?:const|let|var)\\s+" + id + "[^=]*=\\s*(?:async\\s+)?(?:function\\b|(?:<[^>]+>\\s*)?(?:\\([^)]*\\)|[\\w$]+)[^=;]*=>)",
			"(?:(?:static|override|private|public|protected|async|get|set|readonly)\\s+)*\\*?" + id + "(?:<[^>]+>)?\\s*\\([^;]*\\)\\s*(?::[^{]*)?\\{"}
	case rustCode:
		patterns = []string{"(?:pub(?:\\([^)]*\\))?\\s+)?(?:(?:unsafe|async|const|extern)\\s+)*(?:fn|struct|trait|type|enum|mod|union)\\s+" + id}
	case pythonCode:
		patterns = []string{"(?:async\\s+)?(?:def|class)\\s+" + id}
	case markdown:
		patterns = []string{"#{1,6}\\s+(.+)"}
	default:
		patterns = []string{"(?:(?:public|private|protected|static|abstract|export|async|final|open|local|internal|inline|virtual|override|annotation)\\s+)*(?:class|@?interface|struct|trait|enum|type|module|def|sub|fn|func|fun|function|record|namespace)\\s+&?" + id,
			"(?:[\\w:*<>\\[\\]]+\\s+)+" + id + "\\s*\\([^;]*\\)\\s*(?:const\\s*)?(?:\\{|$)", id + "\\s*\\(\\)\\s*\\{"}
	}
	rules := make([]*regexp.Regexp, len(patterns))
	for i, r := range patterns {
		rules[i] = regexp.MustCompile("^" + r)
	}
	return rules
}

func scanSymbols(ctx context.Context, t *tree, kind syntaxKind) ([]declaration, error) {
	return scanSymbolsLimit(ctx, t, kind, 0)
}

func scanSymbolsLimit(ctx context.Context, t *tree, kind syntaxKind, limit int) ([]declaration, error) {
	return scanDeclarations(ctx, t, kind, symbolRules(kind), limit)
}

func scanDeclarations(ctx context.Context, t *tree, kind syntaxKind, rules []*regexp.Regexp, limit int) ([]declaration, error) {
	var list []declaration
	var end string
	err := visitLines(ctx, t, func(row, at, _ int, b []byte) bool {
		line := bytes.TrimSpace(b)
		if len(line) == 0 {
			return true
		}
		if end != "" {
			if bytes.Contains(line, []byte(end)) {
				end = ""
			}
			return true
		}
		if kind == markdown {
			if bytes.HasPrefix(line, []byte("```")) || bytes.HasPrefix(line, []byte("~~~")) {
				end = string(line[:3])
				return true
			}
		} else if kind == pythonCode {
			for _, quote := range []string{"\"\"\"", "'''"} {
				if bytes.HasPrefix(line, []byte(quote)) && !bytes.Contains(line[3:], []byte(quote)) {
					end = quote
					return true
				}
			}
		} else if bytes.HasPrefix(line, []byte("/*")) {
			if !bytes.Contains(line, []byte("*/")) {
				end = "*/"
			}
			return true
		}
		for _, r := range rules {
			loc := r.FindSubmatchIndex(line)
			if loc == nil {
				continue
			}
			name := string(line[loc[2]:loc[3]])
			if kind != markdown {
				switch name {
				case "if", "while", "for", "switch", "catch", "with", "return":
					return true
				}
			}
			list = append(list, declaration{name, row, at + bytes.Index(b, line) + loc[2]})
			if limit > 0 && len(list) >= limit {
				return false
			}
			break
		}
		return ctx.Err() == nil
	})
	return list, err
}

// Both Quick Open and extension links resolve against the active draft.
// Keep the original location for Back even if opening replaces a preview.
func (a *app) openFileSymbol(path, name string) {
	from := a.location()
	a.openMode(path, true)
	d := a.doc()
	if d == nil || a.activeName() != path {
		return
	}
	if d.binary() {
		a.remember(from)
		a.message("Symbols require a text file")
		return
	}
	a.withSymbols(func(list []declaration, err error) {
		if err == nil {
			for _, s := range list {
				if s.name == name {
					a.goTo(jumpTarget{at: s.pos}, from)
					return
				}
			}
		}
		a.remember(from)
		if err != nil {
			a.message(err.Error())
		} else {
			a.message("No matching symbol in this file")
		}
	})
}

func (a *app) showSymbols() {
	d := a.doc()
	if d == nil || d.binary() {
		a.showCurrentResults()
		a.paint = true
		a.searchInfo = "Open a text file"
		return
	}
	query := strings.ToLower(strings.TrimSpace(a.search.text[1:]))
	a.withSymbols(func(list []declaration, err error) {
		a.showCurrentResults()
		if err != nil {
			a.message(err.Error())
			return
		}
		for _, s := range list {
			if subsequence(strings.ToLower(s.name), query) {
				a.results = append(a.results, result{path: a.activeName(), pos: s.pos, preview: fmt.Sprintf("%s  ·  %d", s.name, s.row)})
				if len(a.results) >= maxResults {
					break
				}
			}
		}
		if len(a.results) > 0 {
			a.resultSelect = 0
		}
		a.paint = true
	})
	if a.scanning != nil {
		a.scanning.sidebar = true
	}
}

func (a *app) withSymbols(show func([]declaration, error)) {
	d := a.doc()
	kind, _ := d.languageFor(a.activeName())
	if cache := d.symbols; cache != nil && cache.version == d.version && cache.kind == kind {
		show(cache.list, nil)
		return
	}
	t := d.root
	a.scanFile(t.len(), func(ctx context.Context) func() {
		list, err := scanSymbols(ctx, t, kind)
		return func() {
			if err == nil {
				d.symbols = &symbolCache{d.version, kind, list}
			}
			show(list, err)
		}
	})
}
