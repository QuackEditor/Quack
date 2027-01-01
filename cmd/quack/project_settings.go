package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	ec "github.com/editorconfig/editorconfig-core-go/v2"
)

const projectSettingsPath = ".quack/settings.json"

type projectSettings struct {
	Editor    map[string]any
	Languages map[string]map[string]any
	Exclude   []string
	Tasks     map[string][]string
}

// Never follow repository configuration outside the workspace or read a
// device, pipe or oversized file as project metadata.
func projectMetadata(root, name string) ([]byte, error) {
	if root == "" || !filepath.IsLocal(name) {
		return nil, os.ErrInvalid
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	st, err := dir.Stat(name)
	if err != nil {
		return nil, err
	}
	const limit = 1 << 20
	if !st.Mode().IsRegular() || st.Size() > limit {
		return nil, os.ErrInvalid
	}
	f, err := dir.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(b) > limit {
		return nil, os.ErrInvalid
	}
	return b, err
}

func readProjectSettings(root string) (projectSettings, error) {
	var cfg projectSettings
	b, err := projectMetadata(root, projectSettingsPath)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &cfg)
	}
	if err != nil {
		return projectSettings{}, err
	}
	return cfg, nil
}

type fileRule struct{ value, source string }
type fileRules map[string]fileRule

func (r fileRules) get(key string) string { return r[key].value }

func (s *session) configureFile(t *tab, cfg projectSettings) {
	root, rel, remote, err := s.fileTarget(t.Name)
	if err != nil {
		return
	}
	d := t.doc
	if s.root == "" || d == nil || d.binary() || t.Untitled || !filepath.IsLocal(t.Name) {
		return
	}
	r := fileRules{}
	metadata := projectMetadata
	if remote != nil {
		if d.remoteSettings == nil {
			return
		}
		metadata = func(_ string, name string) ([]byte, error) {
			data, ok := d.remoteSettings[filepath.ToSlash(name)]
			if !ok {
				return nil, os.ErrNotExist
			}
			return data, nil
		}
		cfg = projectSettings{}
		if err := json.Unmarshal(d.remoteSettings[projectSettingsPath], &cfg); err != nil {
			cfg = projectSettings{}
		}
	}
	// Resolve the closest declaration first. An explicit unset masks ancestors.
	for dir := filepath.Dir(rel); ; dir = filepath.Dir(dir) {
		name := filepath.Join(dir, ".editorconfig")
		if b, err := metadata(root, name); err == nil {
			if config, err := ec.ParseBytes(b); err == nil {
				rel, _ := filepath.Rel(dir, rel)
				if def, err := config.GetDefinitionForFilename(filepath.ToSlash(rel)); err == nil {
					for k, v := range def.Raw {
						if _, set := r[k]; !set {
							r[k] = fileRule{strings.ToLower(v), name}
						}
					}
				}
				if config.Root {
					break
				}
			}
		}
		if dir == "." {
			break
		}
	}
	apply := func(values map[string]any, src string) {
		for k, v := range values {
			switch v.(type) {
			case string, bool, float64:
				r[k] = fileRule{fmt.Sprint(v), src}
			}
		}
	}
	apply(cfg.Editor, projectSettingsPath)
	_, label := d.languageFor(t.Name)
	for lang, values := range cfg.Languages {
		if strings.EqualFold(label, lang) {
			apply(values, projectSettingsPath+" · "+label)
			break
		}
	}
	if d.rules != nil {
		d.indent = d.detectIndent()
		d.eol = "\n"
		if d.root.lines() > 1 && d.root.at(d.root.start(1)-2) == '\r' {
			d.eol = "\r\n"
		}
	}
	d.rules = r
	switch r.get("indent_style") {
	case "tab":
		d.indent.Tabs = true
	case "space":
		d.indent.Tabs = false
	}
	size := r.get("indent_size")
	if size == "tab" || size == "" || d.indent.Tabs && r.get("tab_width") != "" {
		size = r.get("tab_width")
	}
	if n, err := strconv.Atoi(size); err == nil && n > 0 && n <= maxTabSize {
		d.indent.Size = n
	}
	if v, ok := s.Indents[t.Name]; ok && v.Size >= 1 && v.Size <= maxTabSize {
		d.indent = v
	}
	switch r.get("end_of_line") {
	case "lf":
		d.eol = "\n"
	case "crlf":
		d.eol = "\r\n"
	}
}

func (a *app) reloadProjectSettings() {
	if a.remote != nil {
		a.message("Project settings require a local project")
		return
	}
	var cfg projectSettings
	var err error
	if a.workspace == nil {
		cfg, err = readProjectSettings(a.root)
	}
	if err != nil {
		a.message(err.Error())
		return
	}
	for _, t := range a.Tabs {
		if t.doc != nil && t.diff == nil {
			if a.workspace != nil {
				root, _, r, e := a.fileTarget(t.Name)
				if e != nil || r != nil {
					continue
				}
				cfg, err = readProjectSettings(root)
				if err != nil {
					a.message(err.Error())
					return
				}
			}
			a.configureFile(t, cfg)
		}
	}
	a.bindEditor()
	if !a.quick && a.search.text != "" {
		a.scheduleSearch()
	}
	a.paint = true
	a.message("Reloaded project settings")
}

func (a *app) showFileRules() {
	d := a.doc()
	if d == nil {
		return
	}
	labels := []string{}
	for _, k := range []string{"indent_style", "indent_size", "tab_width", "end_of_line", "charset", "trim_trailing_whitespace", "insert_final_newline", "word_wrap", "format_on_save"} {
		v := d.rules[k]
		if _, ok := a.Indents[a.activeName()]; ok {
			switch k {
			case "indent_style":
				v = fileRule{d.indent.kind(), "File override"}
			case "indent_size", "tab_width":
				v = fileRule{strconv.Itoa(d.indent.size()), "File override"}
			}
		}
		if k == "word_wrap" {
			if on, ok := a.Wraps[a.activeName()]; ok {
				v = fileRule{strconv.FormatBool(on), "File override"}
			}
		}
		if v.value == "" || v.value == "unset" {
			v.source = "Detected or default"
			switch k {
			case "indent_size", "tab_width":
				v.value = strconv.Itoa(d.indent.size())
			case "indent_style":
				v.value = d.indent.kind()
			case "end_of_line":
				v.value = "lf"
				if d.eol == "\r\n" {
					v.value = "crlf"
				}
			case "charset":
				v.value = "utf-8"
				if d.bom {
					v.value += "-bom"
				}
			case "word_wrap":
				v.value = strconv.FormatBool(a.wrapEnabled(a.activeName()))
				v.source = "Preferences"
			case "format_on_save":
				v.value = a.FormatOnSave[formatSuffix(a.activeName())]
				if v.value == "" {
					v.value = "off"
				}
				v.source = "Project formatters"
			default:
				v.value = "preserve"
			}
		}
		labels = append(labels, k+" = "+v.value+"   ·   "+v.source)
	}
	a.choices("Effective file settings", labels, func(int) {})
}

func (r fileRules) cleanup() bool {
	return r.get("trim_trailing_whitespace") == "true" || slices.Contains([]string{"true", "false"}, r.get("insert_final_newline")) || slices.Contains([]string{"lf", "crlf"}, r.get("end_of_line"))
}

func (r fileRules) normalize(text, eol string) string {
	var out strings.Builder
	for line := range strings.SplitAfterSeq(text, "\n") {
		body, ended := strings.CutSuffix(line, "\n")
		sep := "\n"
		if ended {
			if strings.HasSuffix(body, "\r") {
				body = strings.TrimSuffix(body, "\r")
				sep = "\r\n"
			}
			if r.get("end_of_line") == "lf" || r.get("end_of_line") == "crlf" {
				sep = eol
			}
		}
		if r.get("trim_trailing_whitespace") == "true" {
			body = strings.TrimRight(body, " \t")
		}
		out.WriteString(body)
		if ended {
			out.WriteString(sep)
		}
	}
	next := out.String()
	switch r.get("insert_final_newline") {
	case "true":
		if next != "" && !strings.HasSuffix(next, "\n") {
			next += eol
		}
	case "false":
		next = strings.TrimRight(next, "\r\n")
	}
	return next
}
