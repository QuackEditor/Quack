package registry

import (
	"net/url"
	"strings"

	"github.com/QuackEditor/Quack/internal/markup"
)

// WebLink is for user-activated links. Registry downloads use the stricter ValidURL.
func WebLink(s string) bool {
	if len(s) == 0 || len(s) > 4096 || strings.ContainsFunc(s, unsafe) || strings.ContainsAny(s, " \\") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil
}

// CleanReadmeText also handles control characters introduced by Markdown entities.
func CleanReadmeText(value string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unsafe(r) {
			return ' '
		}
		return r
	}, value)
}

// PlainReadmeLines preserves legacy text without interpreting any formatting.
func (e *Entry) PlainReadmeLines() markup.Document {
	lines := markup.Document{}
	if e.Readme == "" {
		return lines
	}
	for value := range strings.SplitSeq(e.Readme, "\n") {
		line := markup.Block{Kind: "space"}
		if value != "" {
			line = markup.Block{Kind: "paragraph", Parts: []markup.Span{{Text: value}}}
		}
		lines = append(lines, line)
	}
	return lines
}

// RawBase pins relative README images to the same revision as the listing.
func (e Entry) RawBase() string {
	if repo, ok := strings.CutPrefix(e.WebURL(), "https://github.com/"); ok {
		return "https://raw.githubusercontent.com/" + repo + "/" + e.Commit + "/"
	}
	return e.WebURL() + "/raw/" + e.Commit + "/"
}

type ReadmeMedia struct {
	Lines       markup.Document
	Screenshots []string
}

// Match rendered images, including linked images and table cells. Keep the
// complete gallery for old indexes and plain-text or failed README parses.
func (e Entry) ReadmeMedia(lines markup.Document) ReadmeMedia {
	media := ReadmeMedia{Lines: lines, Screenshots: e.Screenshots}
	if len(e.ScreenshotPaths) == 0 || len(e.ScreenshotPaths) != len(e.Screenshots) {
		return media
	}
	base := e.RawBase()
	used := make(map[string]bool)
	bind := func(parts []markup.Span) {
		for i, span := range parts {
			raw, ok := strings.CutPrefix(span.Image, base)
			if !ok {
				continue
			}
			raw, _, _ = strings.Cut(raw, "?")
			raw, _, _ = strings.Cut(raw, "#")
			name, err := url.PathUnescape(raw)
			if err != nil {
				continue
			}
			for j, path := range e.ScreenshotPaths {
				if path == name {
					hash := e.Screenshots[j]
					used[hash] = true
					if hi := e.Screenshots2x[hash]; hi != "" {
						hash = hi
					}
					parts[i].Screenshot = hash
					break
				}
			}
		}
	}
	for _, b := range lines {
		bind(b.Parts)
		for _, cell := range b.Cells {
			bind(cell)
		}
	}
	media.Screenshots = nil
	for _, hash := range e.Screenshots {
		if !used[hash] {
			media.Screenshots = append(media.Screenshots, hash)
		}
	}
	return media
}
