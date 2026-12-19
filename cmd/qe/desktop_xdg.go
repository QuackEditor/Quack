//go:build !darwin && !windows

package main

import "os/exec"

func openWithSystem(path string) error { return exec.Command("xdg-open", path).Run() }
func systemTrash(path string) error    { return exec.Command("gio", "trash", "--", path).Run() }
func rgPath() string                   { return "rg" }
