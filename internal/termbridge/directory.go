package termbridge

import (
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// LocalDirectory reads the folder that a program in a local terminal reports.
// Anything printed there can set it, and Quack opens it again later. It returns
// "" for a folder that is not absolute or that Reachable refuses.
func LocalDirectory(report, base string) string {
	if strings.HasPrefix(report, "file:") {
		u, err := url.Parse(report)
		if err != nil {
			return ""
		}
		report = u.Path
		if runtime.GOOS == "windows" {
			report = filepath.FromSlash(strings.TrimPrefix(report, "/"))
		}
	}
	if !filepath.IsAbs(report) || !Reachable(report, base) {
		return ""
	}
	return report
}

// Reachable refuses network and device paths on Windows, where only looking at
// a folder can send the login of the user to another computer. The share that
// holds base is in use already.
func Reachable(dir, base string) bool {
	if runtime.GOOS != "windows" {
		return true
	}
	volume := filepath.VolumeName(dir)
	return len(volume) == 2 && volume[1] == ':' || strings.EqualFold(filepath.FromSlash(volume), filepath.FromSlash(filepath.VolumeName(base)))
}
