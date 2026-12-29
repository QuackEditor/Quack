//go:build !linux

package main

import "errors"

func runWebView() error { return errors.New("WebViews require Linux") }
