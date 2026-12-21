// Package icons supplies the same artwork to the editor and desktop launchers.
package icons

import _ "embed"

//go:embed linux/hicolor/scalable/apps/quack.svg
var SVG string

//go:embed linux/hicolor/48x48/apps/quack.png
var PNG string

//go:embed linux/hicolor/128x128/apps/quack.png
var Window []byte

//go:embed in-app/welcome.png
var Welcome []byte
