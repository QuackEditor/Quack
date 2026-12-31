package termbridge

import (
	"regexp"
	"strconv"
	"strings"
)

type TaskLocation struct {
	Path, Message string
	Line, Column  int
}

var ansiStyle = regexp.MustCompile("\x1b\\[[0-9;?]*[a-zA-Z]")
var taskLocation = regexp.MustCompile(`^(.+?)(?::([0-9]+)(?::([0-9]+))?|\(([0-9]+),([0-9]+)\))(?::|\s|$)\s*(.*)$`)

// Recognize Go, GCC, rustc arrows and TypeScript diagnostics. The editor
// resolves these untrusted paths against the current project before use.
func ParseTaskLocation(text string) (TaskLocation, bool) {
	text = strings.TrimSpace(ansiStyle.ReplaceAllString(text, ""))
	text = strings.TrimPrefix(text, "--> ")
	m := taskLocation.FindStringSubmatch(text)
	if m == nil {
		return TaskLocation{}, false
	}
	line, col := m[2], m[3]
	if line == "" {
		line, col = m[4], m[5]
	}
	if col == "" {
		col = "1"
	}
	l, _ := strconv.Atoi(line)
	c, _ := strconv.Atoi(col)
	if l < 1 || c < 1 || l > 1<<30 || c > 1<<30 {
		return TaskLocation{}, false
	}
	return TaskLocation{m[1], m[6], l, c}, true
}
