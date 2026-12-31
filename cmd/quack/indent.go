package main

import (
	"bytes"
	"path/filepath"
	"strings"
	"time"
)

type indentation struct {
	Size int
	Tabs bool
}

func (i indentation) size() int {
	if i.Size < 1 || i.Size > maxTabSize {
		return 4
	}
	return i.Size
}

func (i indentation) unit() string {
	if i.Tabs {
		return "\t"
	}
	return "        "[:i.size()]
}

func (i indentation) kind() string {
	if i.Tabs {
		return "Tabs"
	}
	return "Spaces"
}

// Match the previous line's visual indent using the chosen type. Leave
// existing text untouched, including alignment spaces after hard tabs.
func (i indentation) leading(prefix string) string {
	if !i.Tabs {
		return strings.ReplaceAll(prefix, "\t", i.unit())
	}
	n := len(prefix) + strings.Count(prefix, "\t")*(i.size()-1)
	return strings.Repeat("\t", n/i.size()) + strings.Repeat(" ", n%i.size())
}

// Sample the working buffer, including recovered drafts. Count changes
// in depth so many lines at a nested level don't outweigh a single step.
func (d *document) detectIndent() indentation {
	fallback := indentation{Size: 2}
	switch strings.ToLower(filepath.Ext(d.path)) {
	case ".go", ".mk":
		fallback = indentation{Size: 4, Tabs: true}
	case ".py", ".rs", ".java", ".cs", ".php":
		fallback.Size = 4
	}
	switch strings.ToLower(filepath.Base(d.path)) {
	case "makefile", "gnumakefile", "go.mod", "go.work":
		fallback = indentation{Size: 4, Tabs: true}
	}
	var steps [maxTabSize + 1]int
	tabs, spaces, previous := 0, 0, 0
	for sample := d.root.read(0, pageSize); len(sample) > 0; {
		line, rest, _ := bytes.Cut(sample, []byte{'\n'})
		sample = rest
		body := bytes.TrimLeft(line, " \t")
		if len(body) == 0 || body[0] == '\r' {
			continue
		}
		n := len(line) - len(body)
		if n == 0 {
			previous = 0
			continue
		}
		if line[0] == '\t' {
			tabs++
			previous = 0
			continue
		}
		if bytes.IndexByte(line[:n], '\t') >= 0 || body[0] == '*' && n%2 == 1 {
			continue
		}
		spaces++
		if step := abs(n - previous); step > 0 && step <= maxTabSize {
			steps[step]++
		}
		previous = n
	}
	if tabs > spaces || tabs == spaces && tabs > 0 && fallback.Tabs {
		// Literal tabs carry no information about the author's display width.
		return indentation{Size: 4, Tabs: true}
	}
	if spaces == 0 {
		return fallback
	}
	best := 0
	for i := 1; i <= maxTabSize; i++ {
		if steps[i] > steps[best] {
			best = i
		}
	}
	if best == 0 {
		best = fallback.Size
	}
	return indentation{Size: best}
}

func (a *app) setIndent(value *indentation) {
	t := a.current()
	d := a.doc()
	if d == nil {
		return
	}
	if value == nil {
		delete(a.Indents, t.Name)
		d.indent = d.detectIndent()
		cfg, _ := readProjectSettings(a.root)
		a.configureFile(t, cfg)
	} else {
		if a.Indents == nil {
			a.Indents = make(map[string]indentation)
		}
		a.Indents[t.Name] = *value
		d.indent = *value
	}
	d.lastType = time.Time{}
	a.stopScroll()
	if d.src == nil || d.src.ready == nil {
		a.editorColumns().bound()
	}
	if a.checkpoint.IsZero() {
		a.checkpoint = time.Now().Add(250 * time.Millisecond)
	}
	a.paint = true
}
