package extbridge

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// LanguageServer is all that Quack needs to start one, so an extension that
// only adds servers has no code.
type LanguageServer struct {
	Title        string              `json:"title"`
	Command      []string            `json:"command"`
	Languages    map[string][]string `json:"languages"`
	ProjectFiles []string            `json:"projectFiles,omitempty"`
	Options      json.RawMessage     `json:"initializationOptions,omitempty"`
	Settings     json.RawMessage     `json:"settings,omitempty"`
}

var (
	languagePattern  = regexp.MustCompile(`^[a-z][a-zA-Z0-9+#._-]*$`)
	extensionPattern = regexp.MustCompile(`^\.[^A-Z./\\\s]+$`)
	fileNamePattern  = regexp.MustCompile(`^[^./\\\s][^/\\\s]*$`)
)

func (v LanguageServer) validate() error {
	switch {
	case !oneLine(v.Title, 40) || !visible(v.Title):
		return errors.New("title: must be one line of at most 40 bytes")
	case len(v.Languages) == 0 || len(v.Languages) > 20:
		return errors.New(`languages: list 1 to 20, such as { "zig": [".zig"] }`)
	case len(v.ProjectFiles) > 50:
		return errors.New("projectFiles: at most 50")
	}
	if err := checkCommand(v.Command); err != nil {
		return fmt.Errorf("command: %w", err)
	}
	seen := make(map[string]bool)
	for _, id := range slices.Sorted(maps.Keys(v.Languages)) {
		files := v.Languages[id]
		if len(id) > 40 || !languagePattern.MatchString(id) {
			return fmt.Errorf("languages: %q must be a language ID of LSP, such as \"zig\"", id)
		}
		if len(files) == 0 || len(files) > 50 {
			return fmt.Errorf("languages.%s: list 1 to 50 files", id)
		}
		for _, name := range files {
			if len(name) > 60 || !visible(name) || !extensionPattern.MatchString(name) && !fileNamePattern.MatchString(name) {
				return fmt.Errorf("languages.%s: %q must be a lowercase extension such as \".zig\", or a whole file name", id, name)
			}
			if seen[name] {
				return fmt.Errorf("languages.%s: %q is there twice", id, name)
			}
			seen[name] = true
		}
	}
	for _, name := range v.ProjectFiles {
		if len(name) > 60 || !visible(name) || name == "." || name == ".." || strings.ContainsAny(name, "/\\*") {
			return fmt.Errorf("projectFiles: %q must be a file name without a folder", name)
		}
	}
	for _, o := range []struct {
		name string
		v    json.RawMessage
	}{{"initializationOptions", v.Options}, {"settings", v.Settings}} {
		if o.v != nil && !bytes.HasPrefix(bytes.TrimSpace(o.v), []byte("{")) {
			return errors.New(o.name + ": must be an object")
		}
	}
	return nil
}

func (m *Manifest) validateServers() error {
	if len(m.LanguageServers) > 10 {
		return errors.New("languageServers: at most 10")
	}
	for _, id := range slices.Sorted(maps.Keys(m.LanguageServers)) {
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("languageServers.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
		if err := m.LanguageServers[id].validate(); err != nil {
			return fmt.Errorf("languageServers.%s.%w", id, err)
		}
	}
	return nil
}

// Servers returns them by ID, each with a group that no other one has.
func (m *Manifest) Servers() (list []*lspbridge.Server) {
	for _, id := range slices.Sorted(maps.Keys(m.LanguageServers)) {
		v := m.LanguageServers[id]
		list = append(list, &lspbridge.Server{
			Group: m.ID + "/" + id, Title: v.Title, Command: v.Command, Languages: v.Languages,
			ProjectFiles: v.ProjectFiles, Options: v.Options, Settings: v.Settings,
		})
	}
	return list
}

// ServerConflicts lists files that never reach a server of this extension. They
// aren't an error, since a later Quack can support more languages itself.
func (m *Manifest) ServerConflicts() (list []string) {
	owner := make(map[string]string)
	for _, s := range m.Servers() {
		for _, id := range slices.Sorted(maps.Keys(s.Languages)) {
			for _, key := range s.Languages[id] {
				if BuiltInServer(key) {
					list = append(list, "Quack has its own language server for "+key)
				} else if owner[key] != "" {
					list = append(list, "Two language servers want "+key)
				}
				owner[key] = s.Group
			}
		}
	}
	return list
}

// BuiltInServer takes an extension such as .py, or a file name.
func BuiltInServer(key string) bool {
	language, _ := lspbridge.Language(filepath.Base(key))
	return language != ""
}

func (m *Manifest) canListChanges() bool {
	return m.API >= 3 && m.Permissions.Git != "" && m.Permissions.Project != ""
}

func (m *Manifest) canReadProblems() bool {
	return m.API >= 4 && m.Permissions.Documents != "" && m.Permissions.Project != ""
}

// Digest changes when the extension asks for something else, so that an earlier
// approval no longer counts.
func (m *Manifest) Digest() string {
	rights := m.Permissions.Digest()
	if m.Main != "" {
		rights += "/script"
	}
	if m.InlineHints {
		rights += "/hints"
	}
	if m.API >= 3 && m.Permissions.Project != "" {
		rights += "/search"
	}
	if m.API >= 4 && m.Permissions.Documents != "" {
		rights += "/selections"
	}
	if len(m.WebViews) > 0 {
		rights = fmt.Sprintf("%x", sha256.Sum256(append(Data(m.WebViews), rights...)))[:16]
	}
	if m.canListChanges() {
		// Earlier versions only asked for branch and remote names.
		rights += "/changes"
		if m.API >= 4 {
			rights += "/patches"
		}
	}
	if m.canReadProblems() {
		rights += "/problems"
	}
	if len(m.LanguageServers) == 0 && !m.canListChanges() && !m.canReadProblems() {
		return rights
	}
	return fmt.Sprintf("%x", sha256.Sum256(append(Data(m.LanguageServers), rights...)))[:16]
}

// Describe lists what the user agrees to.
func (m *Manifest) Describe() (list []string) {
	if m.Main != "" {
		list = append(list, "Run JavaScript in the extension host")
	}
	if m.InlineHints {
		list = append(list, "Provide inline hints while you type")
	}
	if len(m.WebViews) > 0 {
		list = append(list, "Show packaged WebViews in a tab or right sidebar")
	}
	if m.Main != "" {
		list = append(list, "Show messages, lists, problems and pages, and open files when you use it")
	}
	for _, s := range m.Servers() {
		list = append(list, "Run “"+CommandLine(s.Command)+"” as a language server, with your full access")
	}
	if len(m.FileAssociations) > 0 {
		list = append(list, "Associate file extensions with built-in languages")
	}
	if len(m.Themes) > 0 {
		list = append(list, "Add themes to Appearance")
	}
	if len(m.Snippets) > 0 {
		list = append(list, "Add templates to Insert Snippet")
	}
	if m.canListChanges() {
		list = append(list, "List staged, unstaged and untracked paths in this project")
		if m.API >= 4 {
			list = append(list, "Read staged and unstaged Git diffs in this project")
		}
	}
	if m.canReadProblems() {
		list = append(list, "Read the current Problems panel for this project")
	}
	p := m.Permissions
	if len(p.Hosts)+len(p.Accounts) > 0 {
		if p.Project != "" {
			list = append(list, "Requests may include saved project files")
		}
		if p.Documents != "" {
			list = append(list, "Requests may include unsaved code, including untitled drafts")
		}
		if m.InlineHints {
			list = append(list, "When selected as your hint provider, it can send requests as you type")
		}
	}
	if m.Main != "" {
		list = append(list, "Store data locally across projects")
	}
	return append(list, p.Describe()...)
}
