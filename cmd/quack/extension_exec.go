package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

// Programs that extensions run, such as compilers. They belong to quack, so
// that they don't share the memory limit of the host. The window only starts
// a worker for each of them and tells it to stop.
const (
	maxRunningPrograms = 4
	programGrace       = 2 * time.Second // to end by itself after a cancel
	programQuitGrace   = 150 * time.Millisecond
)

var programLimit = 10 * time.Minute

type extensionProgram struct {
	tool      toolRequest
	ext, name string
	call      uint64
	run       *extensionRun
	args      []string
	target    *extbridge.Target
	stream    *programStream
	capture   bool
	lines     []outputLine
	dir       string
	older     []*extensionProgram // end these first
	ready     chan bool           // whether saves have worked
	halt      chan struct{}
	done      chan struct{}
	mu        sync.Mutex
	stopped   bool
	cmd       *exec.Cmd // while it runs
}

type programSet struct {
	mu   sync.Mutex
	list map[*extensionProgram]bool // whether it still waits for a save
}

func (s *programSet) pick(match func(*extensionProgram) bool) (list []*extensionProgram) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p := range s.list {
		if match == nil || match(p) {
			list = append(list, p)
		}
	}
	return list
}

func (s *programSet) add(p *extensionProgram, waits bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.list == nil {
		s.list = make(map[*extensionProgram]bool)
	}
	s.list[p] = waits
	if !waits {
		p.ready <- true
	}
}

func (s *programSet) remove(p *extensionProgram) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.list, p)
}

func (s *programSet) saved(ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p, waits := range s.list {
		if waits {
			s.list[p] = false
			p.ready <- ok
		}
	}
}

// Never blocks. A nil match stops all of them.
func (s *programSet) stop(match func(*extensionProgram) bool) {
	for _, p := range s.pick(match) {
		go p.stop(programGrace)
	}
}

// The window is gone, so nothing may stay behind.
func (s *programSet) end() {
	var wait sync.WaitGroup
	for _, p := range s.pick(nil) {
		wait.Add(1)
		go func() { defer wait.Done(); p.stop(programQuitGrace) }()
	}
	wait.Wait()
}

func (p *extensionProgram) signal(force bool) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.stopped {
		p.stopped = true
		close(p.halt)
	}
	if p.cmd == nil {
		return false
	}
	stopProgram(p.cmd, force)
	return true
}

func (p *extensionProgram) stop(grace time.Duration) {
	if !p.signal(false) {
		return
	}
	select {
	case <-p.done:
	case <-time.After(grace):
		p.signal(true)
	}
}

var terminalCodes = regexp.MustCompile("\x1b(\\[[0-9;?]*[ -/]*[@-~]|\\][^\x07\x1b]*(\x07|\x1b\\\\))")

// Keeps the start, since the first errors of a compiler matter most.
type programOutput struct {
	text  []byte
	extra bool
}

func (o *programOutput) Write(b []byte) (int, error) {
	n := min(len(b), extbridge.MaxOutput-len(o.text))
	o.text = append(o.text, b[:n]...)
	o.extra = o.extra || n < len(b)
	return len(b), nil
}

func (o *programOutput) String() string {
	s := strings.ToValidUTF8(string(o.text), "\uFFFD")
	return strings.ReplaceAll(terminalCodes.ReplaceAllString(s, ""), "\r\n", "\n")
}

// Register the job before waiting for a save, so failed saves cancel it
// even when discovery or a permission question would take longer.
func (p *extensionProgram) executable(c *extensionClient) (string, error) {
	req := p.tool
	loc, local, err := req.discover(false)
	if err == nil && loc == req.approved {
		return loc.Path, nil
	}
	answer := make(chan toolRequest, 1)
	c.post(func(a *app) {
		if p.run.cancelled || p.run.stopPrograms || c.ctx.Err() != nil {
			answer <- toolRequest{}
			return
		}
		a.askTool(req, loc, local, err, func(ok bool) {
			if !ok {
				answer <- toolRequest{}
				return
			}
			answer <- a.boundTool(req)
		})
	})
	select {
	case <-p.halt:
		return "", extbridge.Errorf(extbridge.Cancelled, "The program was stopped")
	case approved := <-answer:
		if approved.ext == nil {
			if err != nil {
				return "", extbridge.Errorf(extbridge.NotFound, err.Error())
			}
			return "", errToolDenied
		}
		return approved.authorized()
	}
}

func (p *extensionProgram) work(c *extensionClient) (any, error) {
	defer close(p.done)
	cancelled := extbridge.Errorf(extbridge.Cancelled, "The program was stopped")
	for _, old := range p.older {
		<-old.done
	}
	select {
	case ok := <-p.ready:
		if !ok {
			return nil, extbridge.Errorf(extbridge.Failed, p.args[0]+" didn’t run, since a file could not be saved")
		}
	case <-p.halt:
		return nil, cancelled
	}
	if p.target != nil && p.tool.server == nil {
		root, err := os.OpenRoot(p.dir)
		if err != nil {
			return nil, err
		}
		info, err := root.Stat(filepath.FromSlash(p.target.Path))
		root.Close()
		directory := slices.Contains(p.run.ext.Permissions.Targets[p.name], "{directory}")
		if err != nil || directory && !info.IsDir() || !directory && !info.Mode().IsRegular() {
			return nil, extbridge.Errorf(extbridge.InvalidArgument, "Missing or invalid project target: "+p.target.Path)
		}
	}
	var output programOutput
	var cmd *exec.Cmd
	var err error
	var feed func()
	if p.tool.server != nil {
		target := ""
		if p.target != nil {
			target = p.target.Path
		}
		cmd, feed, err = p.tool.remoteCommand(context.Background(), p.args[1:], "", target, slices.Contains(p.run.ext.Permissions.Targets[p.name], "{directory}"))
		if err != nil {
			return nil, err
		}
	} else {
		path, err := p.executable(c)
		if err != nil {
			return nil, err
		}
		cmd = backgroundCommand(context.Background(), path, p.args[1:]...)
		cmd.Dir = p.dir
		cmd.Env = toolpath.InheritedEnvironment()
		if !p.capture {
			cmd.Env = append(cmd.Env, "NO_COLOR=1")
		}
	}
	programGroup(cmd)
	cmd.Stdout, cmd.Stderr = &output, &output // the same, so the order stays
	if p.stream != nil {
		cmd.Stdout, cmd.Stderr = p.stream, p.stream
	}
	cmd.WaitDelay = time.Second // for a child that keeps the pipe

	p.mu.Lock()
	if p.stopped {
		p.mu.Unlock()
		return nil, cancelled
	}
	if err = cmd.Start(); err == nil {
		p.cmd = cmd
		if feed != nil {
			feed()
		}
	}
	p.mu.Unlock()
	if err != nil {
		return nil, err
	}
	var late atomic.Bool
	timer := time.AfterFunc(programLimit, func() { late.Store(true); p.stop(programGrace) })
	var drained chan bool
	if p.stream != nil {
		drained = make(chan bool, 1)
		go func() { drained <- p.stream.pump(c, p.call) }()
	}
	err = cmd.Wait()
	if p.stream != nil {
		close(p.stream.data)
		output.extra = <-drained
	}
	timer.Stop()
	p.mu.Lock()
	stopLeftovers(cmd)
	p.cmd = nil
	stopped := p.stopped
	p.mu.Unlock()
	var exit *exec.ExitError
	switch {
	case late.Load():
		return nil, extbridge.Errorf(extbridge.Failed, fmt.Sprintf("%s was stopped after %v", p.args[0], programLimit))
	case stopped:
		return nil, cancelled
	case err != nil && !errors.As(err, &exit) && !errors.Is(err, exec.ErrWaitDelay):
		return nil, err
	}
	if p.capture {
		p.lines = parseOutput(string(output.text), nil)
	}
	return extbridge.ExecResult{Code: cmd.ProcessState.ExitCode(), Output: output.String(), Truncated: output.extra}, nil
}

// The user can go on typing, since a program doesn't take the focus.
func (c *extensionClient) runOf(a *app, m extbridge.Message, id uint64) *extensionRun {
	r := a.extensions.runs[id]
	if r == nil || r.cancelled || r.ext.ID != m.Extension {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The command has finished"))
		return nil
	}
	return r
}

func programKey(ext, name string) string { return ext + " " + name }

func (c *extensionClient) programRun(a *app, m extbridge.Message, id uint64) *extensionRun {
	r := c.runOf(a, m, id)
	if r != nil && r.stopPrograms {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The program was stopped"))
		return nil
	}
	return r
}

func (c *extensionClient) execFor(a *app, m extbridge.Message, q extbridge.Exec) {
	r := c.programRun(a, m, q.Run)
	if r == nil {
		return
	}
	if q.Stream && (r.ext.API < 11 || q.Output != "") {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "Streaming requires API 11 and no output channel"))
		return
	}
	var channel *outputChannel
	if q.Output != "" {
		if r.ext.API < 11 || extensionText(q.Output, 40) != q.Output {
			c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, "Invalid output channel"))
			return
		}
		channel = a.logs.channel(r.ext, q.Output)
		if channel == nil {
			c.reply(m.ID, nil, extbridge.Errorf(extbridge.TooLarge, "Too many output channels"))
			return
		}
	}
	args, err := r.ext.Permissions.ExecArguments(q)
	if err != nil {
		c.reply(m.ID, nil, err)
		return
	}
	start := func(args []string) {
		scope := "fixed"
		if q.Args != nil {
			scope = "arguments"
		}
		target := q.Target
		name := a.activeName()
		if target != nil && a.workspace != nil {
			name = filepath.FromSlash(target.Path)
			_, rel, _, err := a.extensionFileTarget(name)
			if err != nil {
				c.reply(m.ID, nil, err)
				return
			}
			copy := *target
			copy.Path = filepath.ToSlash(rel)
			target = &copy
			q.Target = target
			args, err = r.ext.Permissions.ExecArguments(q)
			if err != nil || len(args) == 0 {
				c.reply(m.ID, nil, errToolDenied)
				return
			}
		}
		req, err := a.extensionTool(r.ext, args[0], scope, name)
		if err != nil {
			c.reply(m.ID, nil, err)
			return
		}
		launch := func() { c.start(a, r, m.ID, q.Program, args, target, channel, q.Stream, req) }
		if req.server != nil && req.approved.Path == "" {
			a.reviewTool(req, func(ok bool) {
				if !ok || r.cancelled || !a.extensionAllowed(r.ext) {
					c.reply(m.ID, nil, errToolDenied)
					return
				}
				req = a.boundTool(req)
				launch()
			})
			return
		}
		launch()
	}
	if args == nil {
		line := a.Programs[programKey(r.ext.ID, q.Program)]
		var err error
		if args, err = splitCommand(line); err != nil {
			if c.running(a, m, q.Run) == nil {
				return
			}
			r.ask = m.ID
			a.askProgram(r.ext, q.Program, line, "Run it, and remember it for this project",
				func(p *commandPalette) { r.picker, p.cancel = p, func() { c.answer(a, r, nil) } },
				func(args []string) {
					r.ask, r.picker = 0, nil
					r.origin = a.extensionOrigin()
					start(args)
				})
			return
		}
	}
	start(args)
}

func (c *extensionClient) start(a *app, r *extensionRun, call uint64, name string, args []string, target *extbridge.Target, channel *outputChannel, stream bool, tool toolRequest) {
	set := &a.extensions.programs
	p := &extensionProgram{tool: tool,
		ext: r.ext.ID, name: name, call: call, target: target, capture: channel != nil, run: r, args: args, dir: firstText(tool.root, a.root),
		ready: make(chan bool, 1), halt: make(chan struct{}), done: make(chan struct{}),
	}
	// Running it again means that the user wants a new result.
	p.older = set.pick(func(v *extensionProgram) bool { return v.ext == p.ext && v.name == name })
	if len(p.older) == 0 && len(set.pick(nil)) >= maxRunningPrograms {
		c.reply(call, nil, extbridge.Errorf(extbridge.Busy, "Too many programs are running"))
		return
	}
	for _, old := range p.older {
		go old.stop(programGrace)
	}
	if stream {
		p.stream = &programStream{data: make(chan []byte, 2), next: make(chan struct{}, 1), halt: p.halt}
		p.stream.call.Store(call)
	}
	set.add(p, a.saving != nil)
	r.programStarted = true
	if r.view != nil {
		a.paint = true
	}
	go func() {
		// Without the host, nothing can use the result.
		detach := context.AfterFunc(c.ctx, func() { p.stop(programGrace) })
		v, err := p.work(c)
		if stream {
			call = p.stream.call.Load()
		}
		detach()
		set.remove(p)
		if len(p.lines) > 0 {
			lines := p.lines
			c.post(func(a *app) {
				channel.add(lines)
				a.outputChanged(channel)
			})
		}
		if call != 0 {
			c.reply(call, v, err)
		}
	}()
}

func splitCommand(line string) ([]string, error) {
	return extbridge.SplitCommand(line, runtime.GOOS != "windows")
}

// Quack asks, so an extension can neither suggest a command nor see it.
// opened gets each of the two pickers.
func (a *app) askProgram(ext *installedExtension, name, line, verb string, opened func(*commandPalette), done func([]string)) {
	title := ext.Permissions.CustomPrograms[name]
	a.askText(ext.Name+" · "+title, line, func(line string) {
		line = strings.TrimSpace(line)
		args, err := splitCommand(line)
		if err != nil {
			a.notify(iconWarning, err.Error())
			a.askProgram(ext, name, line, verb, opened, done)
			return
		}
		list := []menuAction{cancelChoice(), choice(iconCheck, verb, func() {
			if a.Programs == nil {
				a.Programs = make(map[string]string)
			}
			a.Programs[programKey(ext.ID, name)] = line
			a.checkpointSoon()
			done(args)
		})}
		list = append(list, section("Runs with your full access", choice(iconRight, extbridge.CommandLine(args), nil))...)
		list = append(list, section("In", choice(iconFolder, a.root, nil))...)
		a.askMenu(choice(iconWarning, title+" for "+ext.Name, nil), list...)
		opened(a.picker)
	})
	opened(a.picker)
}

func (a *app) changePrograms() {
	list := []menuAction{closeChoice()}
	for _, key := range slices.Sorted(maps.Keys(a.Programs)) {
		id, name, _ := strings.Cut(key, " ")
		forget := func() {
			delete(a.Programs, key)
			a.checkpointSoon()
			a.message("The command is forgotten")
		}
		ext := a.extensions.byID(id)
		if ext == nil || ext.Permissions.CustomPrograms[name] == "" {
			list = append(list, section(id+" · no longer used", choice(iconClose, "Forget "+a.Programs[key], forget))...)
			continue
		}
		heading := ext.Name + " · " + ext.Permissions.CustomPrograms[name]
		list = append(list, section(heading, choice(iconPencil, a.Programs[key], func() {
			a.askProgram(ext, name, a.Programs[key], "Use it for this project", func(*commandPalette) {}, func([]string) { a.message("The command is changed") })
		}))...)
		list = append(list, section(heading, choice(iconClose, "Forget it", forget))...)
	}
	a.askMenu(choice(iconExtension, "Commands of this project", nil), list...)
}

// This needs no command, as the user may have gone on when a build ends. Only a
// command opens the panel, so that nothing opens it in the background.
func (c *extensionClient) setProblems(a *app, m extbridge.Message, q extbridge.SetProblems) {
	ext := a.extensions.byID(m.Extension)
	if ext == nil {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The extension is no longer installed"))
		return
	}
	files := make(map[string][]lspbridge.Diagnostic)
	for _, v := range q.Problems {
		name := problemFile(a.root, v.Path)
		d := lspbridge.Diagnostic{Severity: lspbridge.Error, Message: v.Message, Source: ext.Name, Code: v.Code}
		if v.Severity == "warning" {
			d.Severity = lspbridge.Warning
		}
		d.Range.Start = lspbridge.Position{Line: max(0, v.Position.Line), Character: max(0, v.Position.Character)}
		d.Range.End = d.Range.Start
		files[name] = append(files[name], d)
	}
	had := a.session.problems.publish(ext.ID, files)
	if len(files) > 0 {
		for _, r := range a.extensions.runs {
			a.ProblemsPanel = a.ProblemsPanel || r.ext.ID == ext.ID
		}
	} else if had {
		a.closeEmptyProblems()
	}
	a.paint = true
	c.reply(m.ID, nil, nil)
}

// Compilers print paths in many ways. A file outside of the project keeps its
// full path, and can't be opened.
func problemFile(root, path string) string {
	name := filepath.FromSlash(path)
	if !filepath.IsAbs(name) {
		name = filepath.Join(root, name)
	}
	if rel, err := filepath.Rel(root, name); err == nil && filepath.IsLocal(rel) {
		return rel
	}
	return filepath.Clean(name)
}

// prepareRun joins the actual save batch. A separate saveAll and exec pair
// could miss a fast failure between the two extension calls.
func (c *extensionClient) prepareRun(a *app, r *extensionRun, id uint64, reset bool) {
	if len(r.ext.Permissions.Targets) == 0 {
		c.reply(id, nil, extbridge.Errorf(extbridge.PermissionDenied, "Declare targets first"))
		return
	}
	key := r.ext.ID
	if reset {
		delete(a.RunSaves, key)
		a.checkpointSoon()
		c.reply(id, "reset", nil)
		return
	}
	choose := func(mode string, remember bool) {
		r.ask, r.picker = 0, nil
		r.origin = a.extensionOrigin()
		if remember {
			if a.RunSaves == nil {
				a.RunSaves = make(map[string]string)
			}
			a.RunSaves[key] = mode
			a.checkpointSoon()
		}
		if mode == "saved" && !a.saveFiles(true) {
			c.reply(id, nil, extbridge.Errorf(extbridge.Failed, "Could not start Save All"))
			return
		}
		if a.saving == nil {
			c.reply(id, mode, nil)
			return
		}
		a.saving.waiters = append(a.saving.waiters, func(failures []string) {
			if len(failures) != 0 {
				c.reply(id, nil, extbridge.Errorf(extbridge.Failed, "Run cancelled · "+failures[0]))
				return
			}
			c.reply(id, mode, nil)
		})
	}
	if !a.hasDrafts() {
		choose("clean", false)
		return
	}
	if mode := a.RunSaves[key]; mode == "saved" || mode == "disk" {
		choose(mode, false)
		return
	}
	cancel := func() { c.answer(a, r, nil) }
	a.askMenu(choice(iconExtension, r.ext.Name+" · Unsaved changes", nil),
		choice(iconCheck, "Save All and Run", func() { choose("saved", false) }),
		choice(iconRight, "Run Saved Files", func() { choose("disk", false) }),
		choice(iconBack, "Cancel", cancel),
		choice(iconCheck, "Always Save All and Run in This Project", func() { choose("saved", true) }),
		choice(iconRight, "Always Run Saved Files in This Project", func() { choose("disk", true) }))
	r.ask, r.picker = id, a.picker
	a.picker.cancel = cancel
}
