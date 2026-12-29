package main

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed share/applications/quack.desktop
var desktopEntry string

const launcherMarker = "X-Quack-Managed=true"

func (a *app) openExternal(path string) {
	if a.remote != nil {
		a.message("Open with System is unavailable over SSH")
		return
	}
	a.openOnDesktop(path)
}

// Some desktops keep xdg-open running for the lifetime of the viewer.
func (a *app) openOnDesktop(path string) {
	done := make(chan error, 1)
	a.openResult = done
	go func() {
		done <- openWithSystem(path)
	}()
}

func desktopData() (string, error) {
	if dir := os.Getenv("XDG_DATA_HOME"); filepath.IsAbs(dir) {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "share"), err
}

func installLauncher() error {
	dir, err := desktopData()
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if strings.ContainsAny(exe, "\r\n") {
		return errors.New("cannot install a desktop launcher for a path containing a newline")
	}
	apps := filepath.Join(dir, "applications")
	theme := filepath.Join(dir, "icons", "hicolor")
	path := filepath.Join(apps, "quack.desktop")
	svg := filepath.Join(theme, "scalable", "apps", "quack.svg")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	managed := strings.Contains(string(data), "\n"+launcherMarker+"\n")
	if err == nil && !managed && string(data) != desktopEntry {
		return fmt.Errorf("%s already belongs to another launcher", path)
	}

	// Packagers use quack on PATH. A per-user install targets this exact binary.
	entry := strings.Replace(desktopEntry, "Exec=quack ", "Exec="+desktopExec(exe)+" ", 1)
	files := []struct{ name, content string }{
		{svg, iconSVG},
		{filepath.Join(theme, "48x48", "apps", "quack.png"), iconPNG},
		{path, entry + launcherMarker + "\n"},
	}
	for _, file := range files {
		if err := os.MkdirAll(filepath.Dir(file.name), 0755); err != nil {
			return err
		}
		// Older managed launchers owned only the SVG. Check for a
		// conflicting PNG before updating any files.
		if file.name == path || (managed && file.name == svg) {
			continue
		}
		prev, err := os.ReadFile(file.name)
		if err == nil && string(prev) != file.content {
			return fmt.Errorf("%s already belongs to another application", file.name)
		}
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for _, file := range files {
		err := atomicWrite(file.name, 0644, func(w io.Writer) error {
			_, err := io.WriteString(w, file.content)
			return err
		}, nil)
		if err != nil {
			return err
		}
	}
	// Invalidate cached theme lookups and refresh Open With where supported.
	now := time.Now()
	_ = os.Chtimes(theme, now, now)
	_ = exec.Command("update-desktop-database", apps).Run()
	return nil
}

func desktopExec(exe string) string {
	if strings.ContainsAny(exe, " \t\n\r\"'\\><~|&;$*`?#()%") {
		escape := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "$", `\\$`, "`", "\\\\`", "%", "%%")
		exe = `"` + escape.Replace(exe) + `"`
		// GIO checks the executable before expanding %% and BleachBit
		// splits it at the first space. Pass quoted paths as an argument
		// unless env would interpret the path as a variable assignment.
		if !strings.Contains(exe, "=") {
			return "/usr/bin/env " + exe
		}
	}
	return exe
}
