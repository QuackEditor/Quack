//go:build !linux

package main

import (
	"errors"

	"browser/netload"
)

// Without Linux's additional socket filter, require the build that
// removes network transport and browser APIs from the renderer.
func offlineRenderer() error {
	if !netload.Offline {
		return errors.New("build quack-ext with -tags=quack for offline WebViews")
	}
	return nil
}
