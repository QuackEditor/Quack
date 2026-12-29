//go:build !linux

package main

import "errors"

func webHelper() string         { return "" }
func (c *webClient) run() error { return errors.New("WebView requires Linux") }
