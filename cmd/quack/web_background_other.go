//go:build !linux

package main

import (
	"errors"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

func backgroundAddress(string, *installedExtension, string) string { return "" }
func stopBackground(string)                                        {}
func (*webProcess) background(string, extbridge.Background) error {
	return errors.New("Background processes require Linux")
}

func (*app) watchStatus(*installedExtension, string, *webProcess) {}
func backgroundStatusPath(*installedExtension, string) string     { return "" }
func backgroundRecord(*installedExtension, string) string         { return "" }
func recordedBackgrounds(*installedExtension) []string            { return nil }
