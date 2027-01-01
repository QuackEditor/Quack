package main

import (
	"slices"
	"testing"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func TestTaskDiscovery(t *testing.T) {
	a := replaceApp(t, map[string]string{"go.mod": "module demo", "Cargo.toml": "", "package.json": `{"scripts":{"build":"echo hi","-ignore":"x" }}`, "bun.lock": "", "Makefile": "a b: deps\n\t@echo hi\nX := 1\n.PHONY: a b\n", ".quack/settings.json": `{"tasks":{"custom":["tool","two words"]}}`})
	var got []string
	for _, task := range discoverTasks(a.root) {
		got = append(got, task.command())
	}
	for _, want := range []string{"go test ./...", "cargo build", "make a", "make b", "bun run build", `tool "two words"`} {
		if !slices.Contains(got, want) {
			t.Fatal(want, got)
		}
	}
	if slices.Contains(got, "make X") || slices.Contains(got, "bun run -ignore") {
		t.Fatal(got)
	}
	a.taskCommand(runTask)
	if a.picker == nil || a.term != nil {
		t.Fatal("expected picker")
	}
	press(a, "Return", 0)
	if a.picker == nil || a.term != nil {
		t.Fatal("expected confirmation")
	}
	press(a, "Return", 0)
	if a.term != nil || a.picker != nil {
		t.Fatal("default confirmation must cancel")
	}
	a.taskCommand(runTask)
	press(a, "Return", 0)
	pickMenu(t, a, "Run")
	p := a.term.current.active
	if !slices.Equal(p.start.Task, []string{"tool", "two words"}) {
		t.Fatal(p.start)
	}
	a.taskCommand(runLastTask)
	if a.term.current.active == p || len(a.term.current.tabs) != 1 {
		t.Fatal("restart did not replace tab")
	}
	a.taskCommand(cancelTask)
	press(a, "Return", 0)
	if a.term.current != nil {
		t.Fatal("stop did not close task")
	}
	a.Restricted = true
	a.taskCommand(runLastTask)
	if a.term.current != nil {
		t.Fatal("restricted task launched")
	}
}

func TestTaskProblems(t *testing.T) {
	a := previewApp(t)
	a.startTask(buildTask{"test", []string{"go", "test"}})
	p := a.term.current.active
	a.term.frames = make(chan tb.Frame, 4)
	for _, line := range []string{"./a.go:1:3: warning: hello", "../b.go:1:1: error", "b.go(1,2): error TS123: bad"} {
		loc, ok := tb.ParseTaskLocation(line)
		if !ok {
			t.Fatal(line)
		}
		a.term.frames <- tb.Frame{ID: p.id, TaskIssue: &loc}
	}
	a.term.frames <- tb.Frame{ID: p.id, TaskDone: true}
	a.drainTerminalFrames()
	if !p.finished || len(a.problems.shown) != 2 || a.problems.shown["a.go"][0].Range.Start.Character != 2 {
		t.Fatal(p.issues)
	}
	if !a.taskLink([]tb.Run{{Text: "a.go:1:3: warning"}}) || a.activeName() != "a.go" || a.doc().main().Head != 2 {
		t.Fatal("link did not open column")
	}
}
