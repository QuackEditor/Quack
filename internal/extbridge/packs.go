package extbridge

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Packs live entirely in the size-limited manifest. Neither discovery nor
// selection should evaluate extension code.
type Theme struct {
	Name   string            `json:"name"`
	Base   string            `json:"base"`
	Colors map[string]string `json:"colors"`
}

var ThemeColors = [...]string{
	"bg", "pane", "top", "border", "hover", "active", "lineBG", "selection",
	"fg", "dim", "muted", "blue", "teal", "purple", "green", "gold", "red",
	"function", "match", "thumb", "searchHit", "gitNew", "gitChanged", "incoming",
}

var rgb = regexp.MustCompile("^#[a-fA-F0-9]{6}$")
var snippetScope = regexp.MustCompile(`^(\*|[a-z0-9_+-]+)$`)

func (m *Manifest) validatePacks() error {
	if m.Snippets == nil && m.Themes == nil {
		return nil
	}
	if m.API < 3 {
		return fmt.Errorf("themes and snippets require api 3")
	}
	if m.Themes != nil && (len(m.Themes) == 0 || len(m.Themes) > 512) {
		return fmt.Errorf("themes: declare 1 to 512 themes")
	}
	for id, t := range m.Themes {
		if !commandPattern.MatchString(id) || len(id) > 64 || !oneLine(t.Name, 64) {
			return fmt.Errorf("themes.%s: invalid theme ID or name", id)
		}
		switch t.Base {
		case "Quack", "Monokai", "Nord", "Daylight":
		default:
			return fmt.Errorf("themes.%s.base: choose Quack, Monokai, Nord or Daylight", id)
		}
		if len(t.Colors) == 0 {
			return fmt.Errorf("themes.%s.colors: give at least one color", id)
		}
		for role, value := range t.Colors {
			if !slices.Contains(ThemeColors[:], role) || !rgb.MatchString(value) {
				return fmt.Errorf("themes.%s.colors.%s: use a known color and #RRGGBB", id, role)
			}
		}
	}
	if m.Snippets != nil && len(m.Snippets) == 0 {
		return fmt.Errorf("snippets: give at least one scope")
	}
	for scope, entries := range m.Snippets {
		if !snippetScope.MatchString(scope) || len(scope) > 32 || len(entries) == 0 {
			return fmt.Errorf("snippets.%s: use * or a lowercase file extension and give at least one snippet", scope)
		}
		for name, body := range entries {
			if !oneLine(name, 80) || body == "" || strings.ContainsRune(body, 0) {
				return fmt.Errorf("snippets.%s: invalid snippet name or body", scope)
			}
		}
	}
	return nil
}
