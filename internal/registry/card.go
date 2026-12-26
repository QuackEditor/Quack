package registry

import (
	"fmt"
	"strings"
)

// CardByline and CardStats keep the directory and Settings in sync.
func (e Entry) CardByline(detail bool) string {
	fields := []string{}
	if e.Author != "" {
		fields = append(fields, e.Author)
	}
	fields = append(fields, "v"+e.Version)
	if detail {
		fields = append(fields, e.ID)
	}
	return strings.Join(fields, " · ")
}

func (e Entry) CardStats() string {
	stars := "stars"
	if e.Stars == 1 {
		stars = "star"
	}
	license := e.License
	if license == "" {
		license = "License unspecified"
	}
	return fmt.Sprintf("%d %s · API %d · %s", e.Stars, stars, e.API, license)
}
