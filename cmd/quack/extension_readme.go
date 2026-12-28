package main

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/markup"
	"github.com/QuackEditor/Quack/internal/registry"
)

// Only parse a README when its detail page is opened. A separate result
// channel per page keeps a late response from replacing another listing.
func loadReadme(parent context.Context, e registry.Entry) <-chan markup.Document {
	result := make(chan markup.Document, 1)
	go func() {
		ctx, cancel := context.WithTimeout(parent, 5*time.Second)
		defer cancel()
		var lines markup.Document
		if cmd, err := extensionHost(ctx); err == nil {
			cmd.Args = append(cmd.Args[:1:1], "readme", e.Repository, e.Commit)
			cmd.Stdin = strings.NewReader(e.ReadmeMarkdown)
			if data, err := cmd.Output(); err == nil {
				if err := json.Unmarshal(data, &lines); err != nil {
					lines = nil
				}
			}
		}
		// Older installations can have a helper without the readme command.
		if lines == nil {
			lines = e.PlainReadmeLines()
		}
		result <- lines
		postWake()
	}()
	return result
}
