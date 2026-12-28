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
