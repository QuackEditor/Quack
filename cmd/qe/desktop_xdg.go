//go:build !darwin && !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

func openWithSystem(path string) error { return exec.Command("xdg-open", path).Run() }
func systemTrash(path string) error    { return exec.Command("gio", "trash", "--", path).Run() }
func rgPath() string                   { return "rg" }

// Prefer the desktop's own folder chooser when both helpers are installed.
func (w *window) pickFolder(ctx context.Context) (string, error) {
	names := []string{"zenity", "kdialog"}
	if strings.Contains(strings.ToLower(os.Getenv("XDG_CURRENT_DESKTOP")), "kde") {
		names[0], names[1] = names[1], names[0]
	}
	for _, name := range names {
		exe, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		args := []string{"--file-selection", "--directory", "--title=Open folder"}
		if name == "kdialog" {
			args = []string{"--title", "Open folder", "--getexistingdirectory", "."}
		}
		out, err := exec.CommandContext(ctx, exe, args...).Output()
		// Both helpers report cancellation with status 1, even when GTK
		// or Qt has written unrelated warnings to stderr.
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			return "", nil
		}
		if err != nil {
			return "", fmt.Errorf("Could not open folder picker · %s", err)
		}
		return strings.TrimSuffix(string(out), "\n"), nil
	}
	return "", errors.New("Install Zenity or KDialog to choose a folder")
}
