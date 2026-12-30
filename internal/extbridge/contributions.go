package extbridge

import (
	"fmt"
	"regexp"
	"slices"
)

// These are syntax names, never executable language server definitions.
var AssociationLanguages = []string{"ada", "assembly", "c", "c#", "c++", "clojure", "cobol", "css", "dart", "delphi", "desktop entry", "dockerfile", "editorconfig", "elixir", "elm", "erlang", "f#", "fortran", "gdscript", "git config", "gleam", "glsl", "go", "go checksums", "go module", "groovy", "haskell", "html", "ini", "java", "javascript", "json", "jsx", "julia", "kotlin", "lisp", "lua", "makefile", "markdown", "matlab", "mojo", "nix", "objective-c", "ocaml", "odin", "perl", "php", "plain text", "powershell", "prolog", "python", "r", "ruby", "rust", "scala", "shell", "solidity", "sql", "swift", "systemd", "toml", "tsx", "typescript", "vba", "visual basic", "yaml", "zig"}

var menuSuffix = regexp.MustCompile(`^\.[a-z0-9_+-]{1,32}$`)

func (m *Manifest) validateContributions() error {
	if m.Permissions.Clipboard != "" && (m.API < 4 || m.Permissions.Clipboard != "write") {
		return fmt.Errorf("permissions.clipboard: use write with API 4")
	}
	if a := m.FileAssociations; a != nil {
		if m.API < 4 || len(a) == 0 || len(a) > 100 {
			return fmt.Errorf("fileAssociations: use API 4 and 1 to 100 suffixes")
		}
		for suffix, lang := range a {
			if !menuSuffix.MatchString(suffix) || !slices.Contains(AssociationLanguages, lang) {
				return fmt.Errorf("fileAssociations.%s: use a lowercase suffix and a built-in syntax name", suffix)
			}
		}
	}
	for id, c := range m.Commands {
		if c.Sidebar && (m.API < 14 || len(m.WebViews) == 0) {
			return fmt.Errorf("commands.%s.sidebar: requires API 14 and a declared WebView", id)
		}
		if c.Icon != "" && !slices.Contains(viewIcons, c.Icon) {
			return fmt.Errorf("commands.%s.icon: use a built-in view icon", id)
		}
		if c.Menus == nil && c.When == nil && c.Icon == "" {
			continue
		}
		if m.API < 4 || len(c.Menus) == 0 {
			return fmt.Errorf("commands.%s: menu contributions need API 4 and at least one menu", id)
		}
		for i, name := range c.Menus {
			if !slices.Contains([]string{"file", "folder", "editor", "selection", "tab"}, name) || slices.Contains(c.Menus[:i], name) {
				return fmt.Errorf("commands.%s.menus: invalid or repeated menu %q", id, name)
			}
		}
		if c.When != nil {
			if len(c.When.Extensions) == 0 || len(c.When.Extensions) > 100 {
				return fmt.Errorf("commands.%s.when: give 1 to 100 extensions", id)
			}
			for _, suffix := range c.When.Extensions {
				if !menuSuffix.MatchString(suffix) {
					return fmt.Errorf("commands.%s.when: use lowercase file extensions with the dot", id)
				}
			}
		}
	}
	return nil
}
