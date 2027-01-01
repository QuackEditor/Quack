//go:build !darwin && !windows

package main

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func TestPortalFolder(t *testing.T) {
	// Use a private session so the test never opens a real desktop dialog.
	if _, err := exec.LookPath("dbus-daemon"); err != nil {
		t.Skip("requires dbus-daemon")
	}
	bus := exec.Command("dbus-daemon", "--session", "--nofork", "--print-address=1")
	out, err := bus.StdoutPipe()
	must(t, err)
	must(t, bus.Start())
	defer func() {
		bus.Process.Kill()
		bus.Wait()
	}()
	address, err := bufio.NewReader(out).ReadString('\n')
	must(t, err)
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
	// The portal comes first, because Zenity can open behind the window.
	bin := t.TempDir()
	must(t, os.WriteFile(filepath.Join(bin, "zenity"), []byte("#!/bin/sh\necho /tmp/zenity\n"), 0700))
	t.Setenv("PATH", bin)
	server, err := dbus.ConnectSessionBus()
	must(t, err)
	defer server.Close()
	_, err = server.RequestName("org.freedesktop.portal.Desktop", dbus.NameFlagDoNotQueue)
	must(t, err)
	if sig := workspaceFilters().Signature().String(); sig != "a(sa(us))" {
		t.Fatal("workspace filter signature", sig)
	}
	open := func(parent, title string, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
		uri := "file:///tmp/Project%20A%20%231"
		if title == "Open Workspace" {
			uri = "file:///tmp/Test%20Project.quack-workspace"
			if options["directory"].Value() == true || !strings.Contains(options["filters"].String(), "*.quack-workspace") {
				t.Errorf("workspace filter: %v", options)
			}
		} else if parent != "x11:abc" || options["directory"].Value() != true || options["multiple"].Value() == true {
			t.Errorf("unexpected folder request %q %q %v", parent, title, options)
		}
		// Send the response before the method reply to exercise fast pickers.
		const handle = "/org/freedesktop/portal/desktop/request/test"
		results := map[string]dbus.Variant{"uris": dbus.MakeVariant([]string{uri})}
		if err := server.Emit(handle, "org.freedesktop.portal.Request.Response", uint32(0), results); err != nil {
			return "", dbus.MakeFailedError(err)
		}
		return handle, nil
	}
	must(t, server.ExportMethodTable(map[string]any{"OpenFile": open},
		"/org/freedesktop/portal/desktop", "org.freedesktop.portal.FileChooser"))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	w := &window{portalParent: "x11:abc"}
	if path, err := w.pickFolder(ctx); err != nil || path != "/tmp/Project A #1" {
		t.Fatal(path, err)
	}

	if path, err := w.pickProjectPath(ctx, true); err != nil || path != "/tmp/Test Project.quack-workspace" {
		t.Fatal(path, err)
	}
	defer func(d time.Duration) { portalTimeout = d }(portalTimeout)
	portalTimeout = 50 * time.Millisecond
	hang := func(string, string, map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
		<-ctx.Done()
		return "", dbus.MakeFailedError(ctx.Err())
	}
	must(t, server.ExportMethodTable(map[string]any{"OpenFile": hang},
		"/org/freedesktop/portal/desktop", "org.freedesktop.portal.FileChooser"))
	if path, err := w.pickFolder(ctx); err != nil || path != "/tmp/zenity" {
		t.Fatal("portal without an answer", path, err)
	}
}

func TestPortalFolderResponse(t *testing.T) {
	results := map[string]dbus.Variant{}
	if path, err := portalFolderResponse([]any{uint32(1), results}); path != "" || err != nil {
		t.Fatal("cancel", path, err)
	}
	for _, uris := range [][]string{nil, {"file://other/tmp/project"}, {"sftp://server/tmp/project"}, {"file:relative"}} {
		results["uris"] = dbus.MakeVariant(uris)
		if path, err := portalFolderResponse([]any{uint32(0), results}); path != "" || err == nil {
			t.Fatal("accepted invalid folder", uris, path)
		}
	}
}
