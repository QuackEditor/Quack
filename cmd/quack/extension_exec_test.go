//go:build !windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

const execExtension = `{"id":"test.ext","name":"Test","version":"1.0.0","api":1,"main":"src/main.ts","commands":{"go":{"title":"Go"}},
	"permissions":{"programs":{"check":["./check.sh","a b"],"slow":["./slow.sh"],"missing":["no-such-program"]},"customPrograms":{"build":"Build command"}}}`

func execApp(t *testing.T) (*app, *extensionClient) {
	a := manifestApp(t, execExtension)
	prepareStatusPainter(a)
	a.allowTestExtension()
	t.Cleanup(a.extensions.programs.end)
	return a, connectExtension(a)
}

func testTool(t *testing.T, name string) toolRequest {
	t.Helper()
	r := toolRequest{name: name}
	loc, err := r.resolve()
	must(t, err)
	r.approved = loc
	return r
}

func approveFixture(t *testing.T, a *app, name, scope string) {
	t.Helper()
	req := a.tool(a.extensions.installed[0], name, scope)
	loc, err := req.resolve()
	must(t, err)
	a.rememberTool(req, loc)
}

func script(t *testing.T, a *app, name, text string) {
	t.Helper()
	must(t, os.WriteFile(filepath.Join(a.root, name), []byte("#!/bin/sh\n"+text), 0o755))
	if len(a.extensions.installed) > 0 {
		x := a.extensions.installed[0]
		a.setToolOverride(true, x.ID, "./"+name, filepath.Join(a.root, name))
		approveFixture(t, a, "./"+name, "fixed")
		approveFixture(t, a, "./"+name, "formatter")
	}
}

func execResult(t *testing.T, m extbridge.Message) (r extbridge.ExecResult) {
	t.Helper()
	if m.Error != nil {
		t.Fatal(m.Error)
	}
	must(t, json.Unmarshal(m.Data, &r))
	return r
}

func TestExtensionExecEnvironment(t *testing.T) {
	a, c := execApp(t)
	a.extensions.installed[0].API = 11
	t.Setenv("QUACK_SAMPLE_TOKEN", "fixture")
	t.Setenv("QUACK_SAMPLE_LABEL", "ok=1")
	script(t, a, "check.sh", `test -z "${QUACK_SAMPLE_TOKEN+x}" || exit 10
test "$QUACK_SAMPLE_LABEL" = "ok=1" || exit 11`)
	for _, mode := range []string{"plain", "output", "stream"} {
		t.Run(mode, func(t *testing.T) {
			q := extbridge.Exec{Run: 1, Program: "check", Stream: mode == "stream"}
			if mode == "output" {
				q.Output = "Log"
			}
			r := execResult(t, askQuack(t, a, c, "quack.exec", q))
			switch r.Code {
			case 0:
			case 10:
				t.Fatal("approved program inherited the sample token")
			case 11:
				t.Fatal("approved program lost the ordinary setting")
			default:
				t.Fatalf("unexpected exit %d", r.Code)
			}
		})
	}
}

func TestExtensionExec(t *testing.T) {
	a, c := execApp(t)
	exec := func(name string) extbridge.Message {
		return askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: name})
	}
	script(t, a, "check.sh", `printf '\033[31m%s\033[0m\r\n' "$1"; pwd >&2; read x && echo input; exit 3`)
	root, err := filepath.EvalSymlinks(a.root)
	must(t, err)
	if r := execResult(t, exec("check")); r.Code != 3 || r.Output != "a b\n"+root+"\n" || r.Truncated {
		t.Fatalf("%+v", r)
	}
	for name, code := range map[string]string{"missing": extbridge.NotFound, "other": extbridge.PermissionDenied} {
		if name == "missing" {
			sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: name})
			waitExtensions(t, a, "missing tool", func() bool { return a.picker != nil })
			pickMenu(t, a, "Deny")
			if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != code {
				t.Fatal(m.Error)
			}
			continue
		}
		if m := exec(name); m.Error == nil || m.Error.Code != code {
			t.Fatal(name, m.Error)
		}
	}
	// Typing doesn't stop it.
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "check"})
	a.doc().typeText("x", true)
	execResult(t, quackReply(t, a, c))
	script(t, a, "check.sh", "head -c 2000000 /dev/zero | tr '\\0' x")
	if r := execResult(t, exec("check")); !r.Truncated || len(r.Output) != extbridge.MaxOutput || r.Code != 0 {
		t.Fatal(r.Truncated, len(r.Output), r.Code)
	}
}

func TestExtensionExecWaitsForSave(t *testing.T) {
	a, c := execApp(t)
	script(t, a, "check.sh", "cat a.txt")
	d := a.doc()
	d.set(point(0))
	d.typeText("new ", true)
	if !a.saveFiles(false) {
		t.Fatal("not saving")
	}
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "check"})
	a.pollExtensions(time.Now())
	time.Sleep(50 * time.Millisecond)
	select {
	case m := <-c.out:
		t.Fatalf("did not wait %+v", m)
	default:
	}
	a.finishSave(true)
	if r := execResult(t, quackReply(t, a, c)); !strings.HasPrefix(r.Output, "new one") {
		t.Fatalf("%+v", r)
	}
	// A failed save stops the program, which would see the old text.
	d.typeText("more ", true)
	must(t, os.WriteFile(filepath.Join(a.root, "a.txt"), []byte("somebody else's"), 0o600))
	a.saveFiles(false)
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "check"})
	a.pollExtensions(time.Now())
	a.finishSave(true)
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.Failed {
		t.Fatal("ran on old text", string(m.Data))
	}
}

func TestRestrictedProgramWaitingForSave(t *testing.T) {
	a, c := execApp(t)
	script(t, a, "check.sh", "echo ran > started")
	a.doc().typeText("edited ", true)
	want := contents(a.doc().root)
	if !a.saveFiles(false) {
		t.Fatal("save did not start")
	}
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "check"})
	a.pollExtensions(time.Now())
	pending := a.extensions.programs.pick(nil)
	if len(pending) != 1 {
		t.Fatalf("got %d programs waiting for save", len(pending))
	}
	a.setRestricted(true)
	select {
	case <-pending[0].done:
	case <-time.After(5 * time.Second):
		t.Fatal("program still waiting for the save after restriction")
	}
	if !a.finishSave(true) {
		t.Fatal(a.notice)
	}
	got, err := os.ReadFile(filepath.Join(a.root, "a.txt"))
	must(t, err)
	if string(got) != want || a.current().dirty() {
		t.Fatal("stopping the queued program interrupted the save")
	}
	if _, err := os.Stat(filepath.Join(a.root, "started")); !os.IsNotExist(err) {
		t.Fatal("queued program ran")
	}
}

// Each way to stop a program also stops what it has started.
func TestExtensionExecStops(t *testing.T) {
	for name, stop := range map[string]func(*app, *extensionClient){
		"call":     func(a *app, c *extensionClient) { c.handle(extbridge.Message{ID: 7, Kind: extbridge.Cancel})(a) },
		"palette":  func(a *app, _ *extensionClient) { a.runExtensionCommand(command{id: cancelExtensions}) },
		"finish":   func(a *app, _ *extensionClient) { a.finishExtension(1, nil) },
		"host":     func(_ *app, c *extensionClient) { c.stop() },
		"restrict": func(a *app, _ *extensionClient) { a.setRestricted(true) },
		"revoke":   func(a *app, _ *extensionClient) { a.disallowExtension(a.extensions.installed[0]) },
		"quit":     func(a *app, _ *extensionClient) { a.extensions.programs.end() },
	} {
		t.Run(name, func(t *testing.T) {
			a, c := execApp(t)
			script(t, a, "slow.sh", "trap '' TERM\n(trap '' TERM; sleep 30) &\necho $! > child\necho $$ > parent\nwait\nsleep 30\n")
			sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "slow"})
			pids := startedPrograms(t, a)
			start := time.Now()
			stop(a, c)
			if d := time.Since(start); name != "quit" && d > 50*time.Millisecond || d > time.Second {
				t.Error("waited", d)
			}
			for _, pid := range pids {
				for end := time.Now().Add(5 * time.Second); syscall.Kill(pid, 0) == nil && !zombie(pid); {
					if time.Now().After(end) {
						t.Fatal("still runs")
					}
					time.Sleep(5 * time.Millisecond)
				}
			}
		})
	}
}

func startedPrograms(t *testing.T, a *app) (pids []int) {
	t.Helper()
	waitExtensions(t, a, "the program", func() bool {
		pids = nil
		for _, name := range []string{"child", "parent"} {
			b, _ := os.ReadFile(filepath.Join(a.root, name))
			if pid, err := strconv.Atoi(strings.TrimSpace(string(b))); err == nil {
				pids = append(pids, pid)
			}
		}
		return len(pids) == 2
	})
	return pids
}

func zombie(pid int) bool {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	return err == nil && strings.Contains(string(b), ") Z ")
}

func TestExtensionExecLimits(t *testing.T) {
	a, c := execApp(t)
	limit := programLimit
	defer func() { programLimit = limit }()
	programLimit = 100 * time.Millisecond
	script(t, a, "slow.sh", "sleep 30")
	if m := askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: "slow"}); m.Error == nil || m.Error.Code != extbridge.Failed || !strings.Contains(m.Error.Message, "100ms") {
		t.Fatal(m.Error)
	}
	programLimit = limit
	// A child that stays behind ends with the program.
	script(t, a, "slow.sh", "sleep 30 &\necho $! > child; echo $$ > parent; echo done; exit 0")
	r := execResult(t, askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: "slow"}))
	if r.Output != "done\n" {
		t.Fatalf("unexpected output %q", r.Output)
	}
	child := startedPrograms(t, a)[0]
	waitExtensions(t, a, "child exit", func() bool {
		return syscall.Kill(child, 0) != nil || zombie(child)
	})

	// The first process must be reaped before its replacement starts.
	// The two workers can deliver their replies in either order.
	script(t, a, "slow.sh", `if [ -f once ]; then
    kill -0 "$(cat once)" 2>/dev/null && exit 6
    exit 5
fi
echo $$ > once
exec sleep 30`)
	q := extbridge.Exec{Run: 1, Program: "slow"}
	sendQuackCall(c, 8, "quack.exec", q)
	waitExtensions(t, a, "the program", func() bool {
		b, err := os.ReadFile(filepath.Join(a.root, "once"))
		return err == nil && len(b) > 0
	})
	sendQuackCall(c, 9, "quack.exec", q)
	first, second := quackReply(t, a, c), quackReply(t, a, c)
	if first.ID == 9 {
		first, second = second, first
	}
	if first.ID != 8 || second.ID != 9 {
		t.Fatalf("unexpected reply IDs %d and %d", first.ID, second.ID)
	}
	if first.Error == nil || first.Error.Code != extbridge.Cancelled {
		t.Fatalf("expected cancellation, got %+v", first)
	}
	if r := execResult(t, second); r.Code != 5 {
		t.Fatalf("replacement exited with %+v", r)
	}
}

func TestExtensionTypedCommand(t *testing.T) {
	a, c := execApp(t)
	script(t, a, "mine.sh", `echo "$1"`)
	ask := func() { sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "build"}); c.take()(a) }
	submit := func(line string) { a.picker.field.set(line); a.finishCommands(true) }
	choose := func(label string) {
		t.Helper()
		for i, m := range a.picker.matches {
			n, _ := strconv.Atoi(m.key)
			if strings.HasPrefix(a.picker.menu[n].label, label) {
				a.picker.selected = i
				a.finishCommands(true)
				return
			}
		}
		t.Fatal("no choice ", label)
	}
	ask()
	submit("./mine.sh && rm x")
	if a.picker == nil || a.picker.submit == nil || a.picker.field.text != "./mine.sh && rm x" || a.notice == "" {
		t.Fatal("did not ask again")
	}
	submit("./mine.sh 'a b'")
	if a.picker == nil || len(a.Programs) != 0 || len(a.extensions.programs.pick(nil)) != 0 {
		t.Fatal("did not ask before running")
	}
	choose("Run it")
	if r := execResult(t, quackReply(t, a, c)); r.Output != "a b\n" {
		t.Fatalf("%+v", r)
	}
	// Later runs don't ask, and only the user changes it.
	ask()
	if a.picker != nil {
		t.Fatal("asked again")
	}
	execResult(t, quackReply(t, a, c))
	a.changePrograms()
	choose("./mine.sh")
	submit("./mine.sh c")
	choose("Use it")
	ask()
	if r := execResult(t, quackReply(t, a, c)); r.Output != "c\n" {
		t.Fatalf("%+v", r)
	}
	a.changePrograms()
	choose("Forget")
	// Closing either question runs nothing.
	ask()
	a.finishCommands(false)
	if m := quackReply(t, a, c); m.Error != nil || len(m.Data) > 0 {
		t.Fatalf("%+v", m)
	}
	ask()
	submit("./mine.sh c")
	choose("Cancel")
	if m := quackReply(t, a, c); m.Error != nil || len(m.Data) > 0 || len(a.Programs) != 0 {
		t.Fatalf("%+v", m)
	}
}

func TestExtensionProblems(t *testing.T) {
	a, c := execApp(t)
	publish := func(list ...extbridge.Problem) {
		t.Helper()
		if m := askQuack(t, a, c, "ui.setProblems", extbridge.SetProblems{Problems: list}); m.Error != nil {
			t.Fatal(m.Error)
		}
	}
	a.prefs.EnableLSP = true
	p := &a.session.problems
	server := lspbridge.Diagnostic{Severity: lspbridge.Error, Message: "Same"}
	p.update(&lspbridge.ProjectReport{Group: "go", Files: map[string][]lspbridge.Diagnostic{"b.txt": {server}}})
	at := extbridge.Position{Line: 1, Character: 4}
	publish(extbridge.Problem{Path: "./b.txt", Severity: "error", Message: "Same"}, extbridge.Problem{Path: filepath.Join(a.root, "b.txt"), Position: at, Severity: "warning", Message: "Mine", Code: "X1"},
		extbridge.Problem{Path: "/usr/include/x.h", Severity: "error", Message: "Outside"})
	if !a.ProblemsPanel || p.errors != 2 || p.warnings != 1 || len(p.shown) != 2 || len(p.files["b.txt"]) != 1 {
		t.Fatalf("%+v", p)
	}
	// They stay without a language server, whose own problems go.
	a.prefs.EnableLSP = false
	rows := a.problemRows()
	if a.problemsHeight() == 0 || p.errors != 2 || p.shown["b.txt"][0].Source != "Test" {
		t.Fatalf("%+v", p.shown)
	}
	for i, r := range rows {
		if r.item != nil && r.item.Message == "Mine" {
			a.openProblem(i)
		}
	}
	if a.activeName() != "b.txt" {
		t.Fatal("did not go there")
	}
	a.prefs.EnableLSP = true
	publish()
	if a.problemRows(); p.errors != 1 || !a.ProblemsPanel {
		t.Fatal("changed what the server says", p.errors)
	}
	publish(extbridge.Problem{Path: "a.txt", Severity: "error", Message: "x"})
	p.update(&lspbridge.ProjectReport{Group: "go", Files: map[string][]lspbridge.Diagnostic{"b.txt": nil}})
	if len(p.shown) != 1 {
		t.Fatal(p.shown)
	}
	publish()
	if a.ProblemsPanel {
		t.Fatal("an empty panel stays")
	}
	run := a.extensions.runs[1]
	delete(a.extensions.runs, 1)
	publish(extbridge.Problem{Path: "a.txt", Severity: "error", Message: "x"})
	if a.ProblemsPanel || len(p.shown) != 1 {
		t.Fatal("opened the panel in the background")
	}
	a.extensions.runs[1] = run
	a.doc().typeText("x", true)
	publish(extbridge.Problem{Path: "a.txt", Severity: "error", Message: "x"})
	if !a.ProblemsPanel {
		t.Fatal("typing kept the panel closed")
	}
	publish()
	a.ProblemsPanel = true // from the last session, before servers answer
	a.extensionsFound()
	if !a.ProblemsPanel {
		t.Fatal("a scan closes the panel")
	}
}

func TestExtensionBunPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	fallback := filepath.Join(home, ".bun", "bin")
	must(t, os.MkdirAll(fallback, 0755))
	for _, dir := range []string{fallback, bin} {
		want := filepath.Join(dir, "bun")
		must(t, os.WriteFile(want, []byte("#!/bin/sh\n"), 0755))
		if got, err := (toolpath.Lookup{}).Resolve("", "bun"); err != nil || got.Path != want {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
}

func TestExtensionOutputExec(t *testing.T) {
	a, c := execApp(t)
	a.extensions.installed[0].API = 11
	script(t, a, "check.sh", "printf '\\033[32mhello\\033[0m\\n'")
	result := execResult(t, askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: "check", Output: "Log"}))
	waitExtensions(t, a, "captured channel", func() bool { return len(a.logs.current.lines) > 0 })
	if result.Output != "hello\n" || a.logs.current.lines[0].runs[0].style.fg != 3 {
		t.Fatal(result)
	}
}

func TestExtensionExecStream(t *testing.T) {
	a, c := execApp(t)
	a.extensions.runs[1].ext.API = 11
	script(t, a, "check.sh", `printf 'one\r\npar'
while [ ! -f resume ]; do sleep 0.02; done
printf 'tial\n'
head -c 1100000 /dev/zero | tr '\0' '\n'
printf 'last' >&2
exit 3`)
	m := askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: "check", Stream: true})
	var output strings.Builder
	for id := uint64(8); ; id++ {
		if m.Error != nil {
			t.Fatal(m.Error)
		}
		var batch struct {
			Stream uint64
			Text   string
		}
		must(t, json.Unmarshal(m.Data, &batch))
		if batch.Stream == 0 {
			break
		}
		if id == 8 {
			if batch.Text != "one\n" {
				t.Fatalf("first batch %q", batch.Text)
			}
			must(t, os.WriteFile(filepath.Join(a.root, "resume"), nil, 0600))
		}
		output.WriteString(batch.Text)
		sendQuackCall(c, id, "quack.readOutput", map[string]uint64{"run": 1, "stream": batch.Stream})
		m = quackReply(t, a, c)
		if m.ID != id {
			t.Fatal(m.ID)
		}
	}
	if r := execResult(t, m); r.Code != 3 || r.Output != "" || r.Truncated || output.String() != "one\npartial\n"+strings.Repeat("\n", 1100000)+"last" {
		t.Fatal(r, output.Len())
	}
}

func TestExtensionExecStreamStop(t *testing.T) {
	a, c := execApp(t)
	a.extensions.runs[1].ext.API = 11
	script(t, a, "check.sh", "echo ready; sleep 30")
	m := askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: "check", Stream: true})
	if m.Error != nil || !strings.Contains(string(m.Data), "ready") {
		t.Fatal(m.Error, string(m.Data))
	}
	// A callback that throws abandons the stream between two reads.
	sendQuackCall(c, 8, "quack.readOutput", map[string]any{"run": 1, "stream": m.ID, "stop": true})
	if reply := quackReply(t, a, c); reply.ID != 8 || reply.Error != nil {
		t.Fatal(reply)
	}
	waitExtensions(t, a, "stream shutdown", func() bool { return len(a.extensions.programs.pick(nil)) == 0 })
}

func TestExtensionViewStopProgram(t *testing.T) {
	a, c := execApp(t)
	r := a.extensions.runs[1]
	r.ext.API = 11
	a.Width = minSidebarWidth
	v := &extensionView{ext: r.ext, id: "tests", buttons: []extbridge.ViewButton{{Icon: "play", Disabled: true}}}
	a.extensions.view, r.view = v, v
	script(t, a, "slow.sh", "sleep 30 &\necho $! > child\necho $$ > parent\nwait\n")
	sendQuack(c, "quack.exec", extbridge.Exec{Run: 1, Program: "slow", Stream: true})
	pids := startedPrograms(t, a)
	other := &extensionProgram{run: &extensionRun{ext: r.ext}, halt: make(chan struct{}), ready: make(chan bool, 1)}
	a.extensions.programs.add(other, false)
	defer a.extensions.programs.remove(other)
	b, icon, _, disabled := v.tool(a.viewLayout(), 0)
	if icon != iconStop || disabled {
		t.Fatal("no stop button during test run")
	}
	clickAt(a, b.x+b.w/2, b.y+b.h/2)
	if !r.stopPrograms || r.cancelled {
		t.Fatal("stop should leave the command alive for cleanup")
	}
	if _, icon, _, disabled := v.tool(a.viewLayout(), 0); icon != iconStop || !disabled {
		t.Fatal("stop should disable while stopping")
	}
	if m := quackReply(t, a, c); m.Error == nil || m.Error.Code != extbridge.Cancelled {
		t.Fatal("expected cancelled stream", m)
	}
	for _, pid := range pids {
		waitExtensions(t, a, "test process to stop", func() bool { return syscall.Kill(pid, 0) != nil || zombie(pid) })
	}
	if m := askQuack(t, a, c, "quack.exec", extbridge.Exec{Run: 1, Program: "missing"}); m.Error == nil || m.Error.Code != extbridge.Cancelled {
		t.Fatal("started next job after stop", m)
	}
	select {
	case <-other.halt:
		t.Fatal("stopped another command")
	default:
	}
	a.finishExtension(1, nil)
	v.buttons[0].Disabled = false
	if _, icon, _, disabled := v.tool(a.viewLayout(), 0); icon != iconPlay || disabled {
		t.Fatal("did not restore play")
	}
}
