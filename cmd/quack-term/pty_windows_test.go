package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func TestTerminalRejectsRelativeExecutable(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("PATH", dir)
	if err := os.WriteFile("fixture.exe", nil, 0600); err != nil {
		t.Fatal(err)
	}
	// An explicit relative path can pass LookPath. It still must not
	// reach CreateProcess, even if the system allows current-dir lookup.
	if _, err := startPTY(dir, []string{".\\fixture.exe"}, 80, 24); !errors.Is(err, exec.ErrDot) {
		t.Fatalf("expected ErrDot, got %v", err)
	}
}

func TestTerminalConPTY(t *testing.T) {
	t.Setenv("SHELL", "cmd.exe")
	t.Setenv("Term_Program", "parent")
	t.Setenv("PROMPT", "$G")
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	requests := make(chan tb.Request, 4)
	frames := make(chan tb.Frame, 16)
	done := make(chan error, 1)
	dir := t.TempDir()
	go func() {
		done <- serve(ctx, tb.Request{Op: "open", Dir: dir, Cols: 80, Rows: 24}, requests, func(f tb.Frame) {
			select {
			case frames <- f:
			case <-ctx.Done():
			}
		})
	}()
	// Only the command's output contains the expanded value. The echoed
	// input alone must not count as a successful round trip.
	requests <- tb.Request{Op: "resize", Cols: 100, Rows: 30, Serial: 1}
	requests <- tb.Request{Op: "text", Text: "echo backend-%TERM_PROGRAM%-ok"}
	requests <- tb.Request{Op: "key", Text: "Return"}
	for {
		select {
		case <-ctx.Done():
			t.Fatal("no ConPTY output after resize")
		case err := <-done:
			t.Fatal("ConPTY ended before responding", err)
		case f := <-frames:
			if f.Serial != 1 {
				continue
			}
			if f.Cols != 100 || f.Rows != 30 || f.ShellPID <= 0 {
				t.Fatalf("unexpected ConPTY frame %dx%d pid=%d", f.Cols, f.Rows, f.ShellPID)
			}
			for _, line := range f.Lines {
				var text strings.Builder
				for _, run := range line.Runs {
					text.WriteString(run.Text)
				}
				if strings.Contains(text.String(), "backend-Quack-ok") {
					requests <- tb.Request{Op: "close"}
					select {
					case err := <-done:
						if err != nil {
							t.Fatal(err)
						}
					case <-ctx.Done():
						t.Fatal("ConPTY did not close")
					}
					return
				}
			}
		}
	}
}
