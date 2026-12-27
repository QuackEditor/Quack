package extbridge

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLargeThemePack(t *testing.T) {
	dir := t.TempDir()
	m := Manifest{ID: "test.pack", Name: "Pack", Version: "1.0.0", API: 3, Themes: map[string]Theme{}}
	colors := map[string]string{}
	for _, role := range ThemeColors {
		colors[role] = "#123456"
	}
	for i := range 512 {
		key := fmt.Sprintf("theme%d", i)
		m.Themes[key] = Theme{Name: key, Base: "Quack", Colors: colors}
	}
	encode := func() []byte {
		t.Helper()
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	b := encode()
	if err := os.WriteFile(filepath.Join(dir, ManifestName), b, 0600); err != nil {
		t.Fatal(err)
	}
	got, err := ReadManifest(dir)
	if err != nil || len(got.Themes) != 512 {
		t.Fatal("reading 512 complete palettes", err)
	}
	// Pad inside the palettes to exercise the overall limit independently.
	at := bytes.Index(b, []byte(`"themes":{`)) + len(`"themes":{`)
	padded := append(bytes.Clone(b[:at]), bytes.Repeat([]byte(" "), maxManifestBytes+1-len(b))...)
	if _, err := ParseManifest(append(padded, b[at:]...)); err == nil {
		t.Fatal("accepted over 512 KiB")
	}
	m.Themes["extra"] = m.Themes["theme0"]
	if _, err := ParseManifest(encode()); err == nil {
		t.Fatal("accepted 513 themes")
	}
	delete(m.Themes, "extra")
	m.Snippets = map[string]map[string]string{"*": {"large": strings.Repeat("x", 64<<10)}}
	if _, err := ParseManifest(encode()); err == nil {
		t.Fatal("used the palette budget for snippets")
	}
}
