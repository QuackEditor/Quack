package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"qe/internal/lspbridge"
)

// Only explicit palette actions allocate a client. The UI can cancel it
// without waiting for a pipe, a language server or a previous request.
type lspClient struct {
	ctx    context.Context
	stop   context.CancelFunc
	mu     sync.Mutex
	input  *json.Encoder
	output *bufio.Reader
}

func (a *app) stopLSP() {
	if a.lsp != nil {
		a.lsp.stop()
		a.lsp = nil
	}
}

func helperPath() (string, error) {
	name := "qe-lsp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if exe, err := os.Executable(); err == nil {
		if path, err := exec.LookPath(filepath.Join(filepath.Dir(exe), name)); err == nil {
			return path, nil
		}
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", errors.New("Install qe-lsp beside qe or on PATH")
	}
	return path, nil
}

func (c *lspClient) start(dir string) error {
	path, err := helperPath()
	if err != nil {
		return err
	}
	cmd := backgroundCommand(c.ctx, path)
	cmd.Dir = dir
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, writer, err := os.Pipe()
	if err != nil {
		in.Close()
		return err
	}
	cmd.Stdout = writer
	defer writer.Close()
	// EOF asks qe-lsp to shut down its server, including during startup.
	cmd.Cancel = in.Close
	cmd.WaitDelay = 3 * time.Second
	if err := cmd.Start(); err != nil {
		out.Close()
		return err
	}
	c.input, c.output = json.NewEncoder(in), bufio.NewReader(out)
	go func() {
		cmd.Wait()
		out.Close()
		c.stop()
	}()
	return nil
}

func (c *lspClient) request(ctx context.Context, dir string, q lspbridge.Request) (r lspbridge.Reply, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	stop := context.AfterFunc(ctx, c.stop)
	defer func() {
		stop()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err != nil {
			c.stop()
		}
	}()
	if c.input == nil {
		if err = c.start(dir); err != nil {
			return
		}
	}
	if err = c.input.Encode(q); err != nil {
		return
	}
	line, err := c.output.ReadBytes('\n')
	if err == nil {
		err = json.Unmarshal(line, &r)
	}
	return
}

func (a *app) askLSP(id commandID) {
	d := a.doc()
	if !a.prefs.EnableLSP || a.remote != nil || d == nil || d.binary() {
		return
	}
	root, dir := d.root, a.root
	if root.len() > lspbridge.MaxDocument {
		a.message("LSP supports files up to 8 MiB")
		return
	}
	q := lspbridge.Request{Action: lspbridge.Hover, Name: a.activeName(), Offset: d.main().Head}
	if id == lspDefinition {
		q.Action = lspbridge.Definition
	}
	if a.lsp == nil || a.lsp.ctx.Err() != nil {
		ctx, stop := context.WithCancel(context.Background())
		a.lsp = &lspClient{ctx: ctx, stop: stop}
	}
	c := a.lsp
	a.asyncScan(func(ctx context.Context) func() {
		buf := make([]byte, root.len())
		if err := readWindow(root, 0, buf); err != nil || !utf8.Valid(buf) {
			return func() { a.message("Could not read UTF-8 text for LSP") }
		}
		q.Text = string(buf)
		r, err := c.request(ctx, dir, q)
		return func() {
			if a.lsp != c {
				return
			}
			switch {
			case err != nil:
				a.message("LSP · " + err.Error())
			case r.Error != "":
				a.message("LSP · " + r.Error)
			case id == lspDefinition:
				a.lspDefinitions(r.Definitions)
			default:
				a.lspInfo(r.Hover)
			}
		}
	})
}

func (a *app) lspInfo(text string) {
	if strings.TrimSpace(text) == "" {
		a.message("No hover information")
		return
	}
	var lines []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "```") {
			lines = append(lines, line)
		}
	}
	a.choices("Hover · Enter copies full text", lines, func(int) {
		if copyText(text) {
			a.message("Copied hover text")
		}
	})
}

func (a *app) lspDefinitions(defs []lspbridge.Location) {
	if len(defs) == 0 {
		a.message("No definition in this project")
		return
	}
	jump := func(i int) {
		loc := defs[i]
		from := a.location()
		if loc.Name != a.activeName() {
			if !a.projectFile(loc.Name) {
				a.message("Definition is outside the project or missing")
				return
			}
			a.openMode(loc.Name, true)
		}
		d := a.doc()
		if d == nil || loc.Name != a.activeName() || d.binary() {
			return
		}
		if loc.Line < 0 || loc.Line >= d.root.lines() || loc.Character < 0 {
			a.message("Invalid definition position")
			return
		}
		at := d.root.start(loc.Line)
		// UTF-16 columns are independent of tab stops and glyph width.
		end := min(d.root.end(loc.Line), at+3*min(lspbridge.MaxDocument, loc.Character))
		line := d.root.read(at, end)
		for loc.Character > 0 && len(line) > 0 {
			r, n := utf8.DecodeRune(line)
			loc.Character--
			if r > 0xffff {
				loc.Character--
			}
			at += n
			line = line[n:]
		}
		a.goTo(jumpTarget{at: at}, from)
	}
	if len(defs) == 1 {
		jump(0)
		return
	}
	names := make([]string, len(defs))
	for i, loc := range defs {
		names[i] = fmt.Sprintf("%s:%d", loc.Name, loc.Line+1)
	}
	a.choices("Go to definition", names, jump)
}
