//go:build !darwin && !windows

package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

func openWithSystem(path string) error { return exec.Command("xdg-open", path).Run() }
func systemTrash(path string) error    { return exec.Command("gio", "trash", "--", path).Run() }
func rgPath() string                   { return "rg" }

// The portal can attach its dialog to our window. Zenity 4 can't, so some
// window managers open its dialog behind Quack. Without a portal, prefer the
// desktop's own folder chooser when both helpers are installed.
func (w *window) pickProjectPath(ctx context.Context, workspace bool) (string, error) {
	path, shown, portalErr := portalProject(ctx, w.portalParent, workspace)
	if shown || portalErr == nil {
		return path, portalErr
	}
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
		if workspace {
			args = []string{"--file-selection", "--title=Open Workspace", "--file-filter=Quack workspaces | *" + workspaceExt}
			if name == "kdialog" {
				args = []string{"--title", "Open Workspace", "--getopenfilename", ".", "*" + workspaceExt}
			}
		}
		out, err := exec.CommandContext(ctx, exe, args...).Output()
		// Both helpers report cancellation with status 1, even when GTK
		// or Qt has written unrelated warnings to stderr.
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 {
			return "", nil
		}
		if err == nil {
			return strings.TrimSuffix(string(out), "\n"), nil
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	return "", portalErr
}

// This only limits how long the portal takes to accept the request, not the
// time to choose a folder.
var portalTimeout = 10 * time.Second

func workspaceFilters() dbus.Variant {
	type pattern struct {
		Kind uint32
		Glob string
	}
	type filter struct {
		Name     string
		Patterns []pattern
	}
	return dbus.MakeVariant([]filter{{"Quack workspaces", []pattern{{0, "*" + workspaceExt}}}})
}

// shown tells a failure to open the dialog from one after it opened.
func portalProject(ctx context.Context, parent string, workspace bool) (path string, shown bool, err error) {
	const desktop = "org.freedesktop.portal.Desktop"
	const request = "org.freedesktop.portal.Request"
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return "", false, fmt.Errorf("Could not reach the desktop folder picker · %w", err)
	}
	defer conn.Close()

	// A fast response can arrive before OpenFile returns the request path.
	signals := make(chan *dbus.Signal, 1)
	conn.Signal(signals)
	err = conn.AddMatchSignalContext(ctx, dbus.WithMatchSender(desktop),
		dbus.WithMatchInterface(request), dbus.WithMatchMember("Response"))
	if err != nil {
		return "", false, err
	}
	chooser := conn.Object(desktop, "/org/freedesktop/portal/desktop")
	options := map[string]dbus.Variant{"directory": dbus.MakeVariant(true)}
	title := "Open folder"
	if workspace {
		title = "Open Workspace"
		options = map[string]dbus.Variant{"filters": workspaceFilters()}
	}
	var handle dbus.ObjectPath
	accept, cancel := context.WithTimeout(ctx, portalTimeout)
	defer cancel()
	err = chooser.CallWithContext(accept, "org.freedesktop.portal.FileChooser.OpenFile", 0,
		parent, title, options).Store(&handle)
	if err != nil {
		return "", false, fmt.Errorf("Could not open the desktop folder picker · %w", err)
	}
	for {
		select {
		case <-ctx.Done():
			conn.Object(desktop, handle).Call(request+".Close", dbus.FlagNoReplyExpected)
			return "", true, ctx.Err()
		case signal, ok := <-signals:
			if !ok {
				return "", true, errors.New("Lost connection to the desktop folder picker")
			}
			if signal.Path == handle && signal.Name == request+".Response" {
				path, err := portalFolderResponse(signal.Body)
				return path, true, err
			}
		}
	}
}

func portalFolderResponse(body []any) (string, error) {
	var status uint32
	var results map[string]dbus.Variant
	if err := dbus.Store(body, &status, &results); err != nil {
		return "", err
	}
	if status == 1 {
		return "", nil
	}
	uris, _ := results["uris"].Value().([]string)
	if status != 0 || len(uris) != 1 {
		return "", errors.New("The desktop picker could not select a folder")
	}
	u, err := url.Parse(uris[0])
	if err != nil || u.Scheme != "file" || u.User != nil || (u.Host != "" && !strings.EqualFold(u.Host, "localhost")) || !filepath.IsAbs(u.Path) {
		return "", errors.New("Choose a local folder")
	}
	return u.Path, nil
}
