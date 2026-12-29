// Package webframe shares two RGBA buffers between Quack and its renderer.
// The editor maps them read-only. The renderer reuses a frame only after
// the editor acknowledges the texture upload.
package webframe

import "github.com/QuackEditor/Quack/internal/extbridge"

const size = 2 * extbridge.WebFrameBytes
