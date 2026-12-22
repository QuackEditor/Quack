package main

import (
	"context"
	"errors"
	"io"
	"strings"

	"github.com/QuackEditor/Quack/internal/lspbridge"
)

// Transport errors can happen before the helper ever names a server.
func (c *lspClient) helperError(file string, err error) {
	if file == "" || errors.Is(err, context.Canceled) {
		return
	}
	_, group := lspbridge.Language(file)
	status := &lspbridge.ServerStatus{Group: group, Name: "quack-lsp", State: lspbridge.Failed, Reason: err.Error()}
	if s := c.latest.Load(); s != nil && s.Group == group {
		status.Name = s.Name
	}
	if errors.Is(err, context.DeadlineExceeded) {
		status.Reason = "No response within 90 seconds"
	} else if errors.Is(err, io.EOF) {
		status.Reason = "quack-lsp stopped unexpectedly"
	}
	c.latest.Store(status)
}

func (c *lspClient) helperClosed() {
	s := c.latest.Load()
	if s == nil || s.State != lspbridge.Running && s.State != lspbridge.Starting {
		return
	}
	next := *s
	if c.ctx.Err() == nil {
		next.State, next.Reason = lspbridge.Failed, "quack-lsp stopped unexpectedly"
	} else {
		// Cancelling a foreground lookup can also close the helper.
		next.State = lspbridge.Idle
	}
	c.latest.CompareAndSwap(s, &next)
}

// One helper can keep the previous language warm while a new tab waits
// for its first sync. Only show the server that handles the active file.
func (a *app) currentServer() *lspbridge.ServerStatus {
	if a.lsp == nil || a.lsp.status == nil || !a.lspAvailable() || a.doc().root.len() > lspbridge.MaxDocument {
		return nil
	}
	_, group := lspbridge.Language(a.activeName())
	if a.lsp.status.Group != group {
		return nil
	}
	return a.lsp.status
}

func (a *app) canRetryServer() bool {
	s := a.currentServer()
	return s != nil && (s.State == lspbridge.Failed || s.State == lspbridge.Idle)
}

func (a *app) drawServerStatus(s *lspbridge.ServerStatus, right, top, room int) int {
	text, short, fg := s.Name, "LSP", a.blue
	switch s.State {
	case lspbridge.Starting:
		text, short, fg = s.Name+" · Starting…", "LSP…", a.gold
	case lspbridge.Failed:
		text, short, fg = s.Name+" · Failed", "LSP !", a.red
	case lspbridge.Idle:
		text, fg = s.Name+" · Idle", a.muted
	}
	if a.width(&a.small, text)+20 > room {
		text = short
	}
	w := a.width(&a.small, text) + 20
	if w > room {
		return 0
	}
	b := box{right - w, top, w, statusHeight}
	a.status.server = b
	if s.State == lspbridge.Running {
		a.statusUnderline(b, fg)
	} else if a.canRetryServer() {
		a.drawStatusButton(b, false)
	}
	a.note(b.x+10, top+statusHeight/2+4, text, fg)
	return w
}

func (a *app) drawServerHint(button box, label string) {
	s := a.currentServer()
	if s.State == lspbridge.Failed {
		label += "   ·   Click to retry"
	} else if s.State == lspbridge.Idle {
		label += "   ·   Click to start"
	}
	// Server errors may include several lines of stderr or a long path.
	// Keep the panel inside the window and split only at cluster boundaries.
	limit := min(480, a.w-40)
	width := a.width(&a.small, label)
	var lines []string
	for text := strings.Join(strings.Fields(s.Reason), " "); text != ""; {
		end, word, w := 0, 0, 0
		for end < len(text) {
			n, advance := a.labelUnit(&a.small, text[end:])
			if end > 0 && w+advance > limit {
				if word > 0 {
					end = word
				}
				break
			}
			if text[end] == ' ' {
				word = end
			}
			end, w = end+n, w+advance
		}
		line := text[:end]
		if len(lines) == 4 {
			line, end = a.fitName(&a.small, text, limit), len(text)
		}
		lines = append(lines, line)
		width = max(width, a.width(&a.small, line))
		text = strings.TrimLeft(text[end:], " ")
	}
	w, h := width+24, 30+len(lines)*18
	x, y := clamp(button.x+button.w/2-w/2, 8, a.w-w-8), button.y-h-4
	a.panel(box{x, y, w, h}, 7)
	a.note(x+12, y+19, label, a.fg)
	for i, line := range lines {
		a.note(x+12, y+37+i*18, line, a.dim)
	}
}
