package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

func configFile(name string) (string, error) {
	path, err := settingsPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(filepath.Dir(path), name), nil
}

func readConfig(name string, v any) error {
	path, err := configFile(name)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		b, err = os.ReadFile(filepath.Join(filepath.Dir(path), "..", "qe", name))
	}
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func templates(kind syntaxKind) map[string]string {
	items := map[string]string{"TODO": "TODO: ${1:description}", "Parentheses": "(${1:value})$0"}
	switch kind {
	case goCode:
		items["Function"] = "func ${1:name}(${2}) {\n\t${3}\n}$0"
		items["Check error"] = "if err != nil {\n\treturn ${1:err}\n}$0"
	case jsCode, jsxCode, tsCode, tsxCode:
		items["Function"] = "function ${1:name}(${2}) {\n\t${3}\n}$0"
		items["Arrow function"] = "const ${1:name} = (${2}) => {\n\t${3}\n}$0"
	case pythonCode:
		items["Function"] = "def ${1:name}(${2}):\n\t${3:pass}"
		items["Class"] = "class ${1:Name}:\n\t${2:pass}"
	case rustCode:
		items["Function"] = "fn ${1:name}(${2}) {\n\t${3}\n}$0"
	case markdown:
		items["Link"] = "[${1:text}](${2:url})$0"
		items["Heading"] = "## ${1:Title}\n\n${2}"
	default:
		items["If block"] = "if (${1:condition}) {\n\t${2}\n}$0"
	}
	return items
}

func (a *app) insertSnippet() {
	d := a.doc()
	if len(d.carets) != 1 {
		a.message("Place one cursor to insert a snippet")
		return
	}
	kind, _ := d.languageFor(a.activeName())
	items := templates(kind)
	scopes := []string{"*", strings.TrimPrefix(strings.ToLower(filepath.Ext(a.activeName())), ".")}
	var custom map[string]map[string]string
	if err := readConfig("snippets.json", &custom); err != nil {
		a.message("snippets.json · " + err.Error())
		return
	}
	for _, scope := range scopes {
		for name, body := range custom[scope] {
			items[name] = body
		}
	}
	packs := make(map[string]string)
	if a.remote == nil {
		for _, ext := range a.extensions.installed {
			for _, scope := range scopes {
				for name, body := range ext.Snippets[scope] {
					if _, ok := custom["*"][name]; ok {
						continue
					}
					if _, ok := custom[scopes[1]][name]; ok {
						continue
					}
					label := name + " · " + ext.ID
					if _, exists := items[label]; !exists {
						packs[label] = body
					}
				}
			}
		}
	}
	names := make([]string, 0, len(items)+len(packs))
	for name := range items {
		names = append(names, name)
	}
	for name := range packs {
		names = append(names, name)
	}
	sort.Strings(names)
	a.choices("Insert snippet", names, func(i int) {
		if a.doc() == d {
			if body, ok := packs[names[i]]; ok {
				if !a.expandTemplate(body, true) {
					a.message("Snippet too large or too many fields")
				}
			} else {
				a.expandSnippet(items[names[i]])
			}
		}
	})
}

type placeholder struct {
	number, order int
	cursor
}
type snippetSession struct {
	fields []placeholder
	index  int
}

var snippetField = regexp.MustCompile(`\$\{([0-9]+)(?::([^}]*))?\}|\$([0-9]+)`)

func (a *app) expandSnippet(template string) {
	a.expandTemplate(template, false)
}

func (a *app) expandTemplate(template string, fromExtension bool) bool {
	if fromExtension && len(template) > 64<<10 {
		return false
	}
	d := a.doc()
	c := d.main()
	at := c.lo()
	start := d.root.start(d.root.prefix(at).lines)
	line := string(d.root.read(start, min(at, start+4096)))
	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	template = strings.ReplaceAll(template, "\r\n", "\n")
	unit := d.indent.unit()
	eol := d.eol
	if eol == "" {
		eol = "\n"
	}
	// Repeating a long indentation on every line can magnify a tiny pack.
	if fromExtension && len(template)+strings.Count(template, "\t")*(len(unit)-1)+strings.Count(template, "\n")*(len(eol)+len(indent)-1) > 64<<10 {
		return false
	}
	template = strings.ReplaceAll(template, "\t", unit)
	template = strings.ReplaceAll(template, "\n", eol+indent)
	var fields []placeholder
	var b strings.Builder
	last := 0
	limit := -1
	if fromExtension {
		limit = 1001
	}
	matches := snippetField.FindAllStringSubmatchIndex(template, limit)
	if fromExtension && len(matches) > 1000 {
		return false
	}
	for _, p := range matches {
		b.WriteString(template[last:p[0]])
		i, j := p[2], p[3]
		if i < 0 {
			i, j = p[6], p[7]
		}
		number, _ := strconv.Atoi(template[i:j])
		lo := at + b.Len()
		if p[4] >= 0 {
			b.WriteString(template[p[4]:p[5]])
		}
		fields = append(fields, placeholder{number, len(fields), cursor{lo, at + b.Len()}})
		last = p[1]
	}
	b.WriteString(template[last:])
	sort.SliceStable(fields, func(i, j int) bool {
		return fields[i].number != 0 && (fields[j].number == 0 || fields[i].number < fields[j].number)
	})
	d.snippet = nil
	d.apply([]change{{at, c.hi(), b.String()}}, false)
	if len(fields) != 0 {
		d.snippet = &snippetSession{fields, 0}
		d.selectField()
	}
	a.editDone()
	if a.prefs.KeyboardMode == vimMode {
		a.syncKeyboard()
		a.keys.vim.mode = insert
	}
	return true
}

func (d *document) selectField() {
	f := d.snippet.fields[d.snippet.index]
	d.set(f.cursor)
	if f.number == 0 {
		d.snippet = nil
	}
}

// Track only edits inside the active placeholder. An unrelated change
// ends the session rather than jumping back to stale positions.
func (s *snippetSession) update(ops []change) bool {
	if len(ops) != 1 {
		return false
	}
	o, f := ops[0], s.fields[s.index]
	if o.a < f.Anchor || o.b > f.Head {
		return false
	}
	delta := len(o.text) - (o.b - o.a)
	s.fields[s.index].Head += delta
	for i := range s.fields {
		other := &s.fields[i]
		// Adjacent empty fields can share an offset. Tab order need not
		// match the order in which the placeholders occur in the template.
		if other.order > f.order {
			other.Anchor += delta
			other.Head += delta
		}
	}
	return true
}
func (a *app) snippetKey(e event) bool {
	d := a.doc()
	s := d.snippet
	c, f := d.main(), s.fields[s.index]
	if len(d.carets) != 1 || c.lo() < f.Anchor || c.hi() > f.Head {
		d.snippet = nil
		return false
	}
	if e.key == "Escape" {
		d.snippet = nil
		d.set(point(c.Head))
		if a.prefs.KeyboardMode == vimMode {
			a.vimNormal()
		}
		a.reveal()
		return true
	}
	if e.key != "Tab" || e.ctrl || e.alt {
		return false
	}
	if e.shift {
		s.index = max(0, s.index-1)
	} else {
		s.index++
	}
	if s.index == len(s.fields) {
		d.snippet = nil
		d.set(point(c.Head))
	} else {
		d.selectField()
	}
	a.reveal()
	return true
}
