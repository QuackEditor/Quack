//go:build !linux

package main

import "errors"

func runBackground() error { return errors.New("Background processes require Linux") }
