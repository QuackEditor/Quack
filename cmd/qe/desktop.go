package main

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const launcherMarker = "X-QuEdit-Managed=true"

// Some desktops keep xdg-open running for the lifetime of the viewer.
func (a *app) openExternal(path string) {
	if a.remote != nil {
		a.message("Open with System is unavailable over SSH")
		return
	}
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
	path := filepath.Join(dir, "applications", "qe.desktop")
	icon := filepath.Join(dir, "icons", "hicolor", "scalable", "apps", "qe.svg")
	for _, file := range []string{path, icon} {
		if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
			return err
		}
	}
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		if prev, e := os.ReadFile(icon); e == nil && string(prev) != iconSVG {
			return fmt.Errorf("%s already belongs to another application", icon)
		} else if e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
	case err != nil:
		return err
	case !strings.Contains(string(data), "\n"+launcherMarker+"\n"):
		return fmt.Errorf("%s already belongs to another launcher", path)
	}
	entry := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=QuEdit
GenericName=Text Editor
Comment=Edit a file or project in QuEdit
Exec=%s %%f
Path=%s
Icon=qe
Terminal=false
Categories=Development;
Keywords=qe;code;editor;
StartupWMClass=qe
%s
`, desktopExec(exe), strings.ReplaceAll(filepath.Dir(exe), `\`, `\\`), launcherMarker)
	write := func(name, text string) error {
		return atomicWrite(name, 0644, func(w io.Writer) error {
			_, err := io.WriteString(w, text)
			return err
		}, nil)
	}
	if err := write(icon, iconSVG); err != nil {
		return err
	}
	return write(path, entry)
}

func desktopExec(exe string) string {
	// BleachBit treats quotes around a plain executable path as literal bytes.
	// Keep quoting paths that require escaping in desktop entries.
	if strings.ContainsAny(exe, " \t\n\r\"'\\><~|&;$*`?#()%") {
		escape := strings.NewReplacer(`\`, `\\\\`, `"`, `\\"`, "$", `\\$`, "`", "\\\\`", "%", "%%")
		exe = `"` + escape.Replace(exe) + `"`
	}
	return exe
}
