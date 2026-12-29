package extbridge

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"slices"
)

// Process is empty for items supplied by the normal extension host.
// Persistent items count opaque key/revision pairs held by one worker.
type StatusItem struct {
	Icon       string `json:"icon"`
	Command    string `json:"command"`
	Tooltip    string `json:"tooltip,omitempty"`
	Color      string `json:"color,omitempty"`
	Priority   int    `json:"priority,omitempty"`
	Order      int    `json:"order,omitempty"`
	Process    string `json:"process,omitempty"`
	Persistent bool   `json:"persistent,omitempty"`
}

func (m *Manifest) validateStatusBar() error {
	if len(m.StatusBar) == 0 {
		return nil
	}
	if m.API < 10 || len(m.StatusBar) > 12 {
		return fmt.Errorf("statusBar: declare up to 12 items with API 10")
	}
	for id, s := range m.StatusBar {
		if !commandPattern.MatchString(id) || m.Commands[s.Command].Title == "" || (s.Tooltip != "" && !oneLine(s.Tooltip, 100)) ||
			!slices.Contains([]string{"branch", "check", "clock", "close", "commit", "dot", "download", "file", "folder", "info", "merge", "pencil", "plus", "search", "tag", "upload", "warning"}, s.Icon) ||
			!slices.Contains([]string{"", "blue", "green", "purple", "red", "yellow"}, s.Color) ||
			s.Process != "" && m.Permissions.BackgroundProcesses[s.Process] == "" || s.Persistent && s.Process == "" {
			return fmt.Errorf("statusBar.%s: expected a built-in icon, a declared command and a declared background process for persistent counts", id)
		}
	}
	return nil
}

type StatusCounts map[string]int
type StatusMarkers map[string]map[string]string

func (m StatusMarkers) Counts() StatusCounts {
	counts := StatusCounts{}
	for id, keys := range m {
		counts[id] = len(keys)
	}
	return counts
}

func ReadStatus(path string, items map[string]StatusItem) StatusMarkers {
	var markers StatusMarkers
	if path != "" {
		if f, err := os.Open(path); err == nil {
			defer f.Close()
			if json.NewDecoder(io.LimitReader(f, MaxText)).Decode(&markers) == nil && markers != nil {
				for id := range markers {
					if !items[id].Persistent {
						delete(markers, id)
					}
				}
				return markers
			}
		}
	}
	return StatusMarkers{}
}
