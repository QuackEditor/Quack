// Package webframe shares two RGBA buffers between Quack and its renderer.
// The editor maps them read-only. The renderer reuses a frame only after
// the editor acknowledges the texture upload.
package webframe

import "github.com/QuackEditor/Quack/internal/extbridge"

const size = 2 * extbridge.WebFrameBytes

// Fonts are sent over the private editor-renderer pipe. Pages receive
// family names in their theme, never these local file paths.
type Fonts struct {
	Sans, Bold, Mono string
}

const MaxFallbacks = 32

// Fallback supplies native fallback paths or requests editor resolution on misses.
type Fallback struct {
	Resolve bool
	Emoji   string
	Paths   []string
}
