package main

import (
	"context"
	"encoding/json"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Run only for an already synchronized draft. The main loop can continue
// answering interactive requests and discard an obsolete result channel.
func (s *server) requestFolds(parent context.Context, revision uint64) (<-chan lspbridge.FoldReport, context.CancelFunc) {
	ctx, cancel := context.WithTimeout(parent, 3*time.Second)
	out := make(chan lspbridge.FoldReport, 1)
	uri := s.diagnosticURI
	go func() {
		defer cancel()
		params := map[string]any{"textDocument": map[string]string{"uri": uri}}
		body, err := s.call(ctx, "textDocument/foldingRange", params)
		if err != nil || len(body) > 2<<20 {
			return
		}
		var ranges []lspbridge.FoldRange
		if json.Unmarshal(body, &ranges) != nil || len(ranges) == 0 || len(ranges) > lspbridge.MaxFolds {
			return
		}
		out <- lspbridge.FoldReport{Revision: revision, Ranges: ranges}
	}()
	return out, cancel
}
