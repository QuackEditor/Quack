//go:build !linux

package main

import "errors"

func webDownloadSize() int64                 { return 0 }
func (c *webClient) run(download bool) error { return errors.New("WebView requires Linux") }
