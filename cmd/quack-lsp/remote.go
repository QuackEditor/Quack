package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/remotehost"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

func remoteSession(in io.Reader, out io.Writer) error {
	reader := bufio.NewReaderSize(in, 64<<10)
	header, err := reader.ReadSlice('\n')
	if err != nil {
		return err
	}
	var req remotehost.Request
	if err = json.Unmarshal(header, &req); err != nil {
		return err
	}
	reply := remotehost.Reply{Protocol: remotehost.Protocol, OS: runtime.GOOS, Arch: runtime.GOARCH}
	send := func(e error) error {
		if e != nil {
			reply.Error = e.Error()
		}
		return json.NewEncoder(out).Encode(reply)
	}
	if req.Protocol != remotehost.Protocol {
		return send(errors.New("remote protocol mismatch"))
	}
	if req.Op == "files" {
		return remotehost.Files(reader, out)
	}
	if req.Op == "hello" {
		return send(nil)
	}
	root := req.Root
	if runtime.GOOS == "windows" && len(root) > 3 && root[0] == '/' && root[2] == ':' {
		root = root[1:]
	}
	root = filepath.FromSlash(root)
	if !filepath.IsAbs(root) {
		return send(errors.New("Expected an absolute project path"))
	}
	if err = os.Chdir(root); err != nil {
		return send(err)
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return send(err)
	}
	switch req.Op {
	case "exec":
		return runRemoteCommand(root, req, reader, out)
	case "trash-backup":
		reply.Metadata, err = remotehost.TrashBackup(root, req)
		return send(err)
	case "duplicate", "trash-review", "trash":
		reply.Revision, err = remotehost.Entry(root, req)
		return send(err)
	case "graph":
		if req.InputSize <= 0 || req.InputSize > 32<<20 {
			return os.ErrInvalid
		}
		tips := make([]byte, req.InputSize)
		if _, err = io.ReadFull(reader, tips); err != nil {
			return err
		}
		return remotehost.StreamGraph(root, req.Git, string(tips), out)
	case "git":
		if req.InputSize != 0 {
			if req.Git.Operation != "ResolveConflict" && req.Git.Operation != "SaveConflict" || req.InputSize < 0 || req.InputSize > remotehost.MaxMergeFile {
				return send(os.ErrInvalid)
			}
			req.Git.Result = make([]byte, req.InputSize)
			if _, err = io.ReadFull(reader, req.Git.Result); err != nil {
				return send(err)
			}
		}
		reply.Git, err = remotehost.Git(root, req.Git)
		return send(err)
	case "metadata":
		dir, err := os.OpenRoot(root)
		if err != nil {
			return send(err)
		}
		defer dir.Close()
		reply.Metadata = map[string][]byte{}
		for _, name := range []string{".quack/settings.json", "go.mod", "Cargo.toml", "package.json", "bun.lock", "bun.lockb", "GNUmakefile", "makefile", "Makefile"} {
			if info, err := dir.Lstat(name); err != nil || !info.Mode().IsRegular() || info.Size() > 1<<20 {
				continue
			}
			f, err := dir.Open(name)
			if err != nil {
				continue
			}
			b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
			f.Close()
			if e == nil && len(b) <= 1<<20 {
				reply.Metadata[name] = b
			}
		}
		return send(nil)
	case "resolve":
		lookup := toolpath.Lookup{}
		name := req.Command
		if name == "typescript-language-server" {
			name = lspbridge.TypeScriptCommand(root, lookup)
		}
		reply.Tool, err = lookup.Resolve(root, name)
		if err == nil && name == "tsc" {
			reply.Node, err = lookup.Resolve(root, "node")
		}
		return send(err)
	case "lsp":
		if err := send(nil); err != nil {
			return err
		}
		p := project{root: root}
		p.serve(reader, out, 5*time.Minute)
		return nil
	default:
		return send(errors.New("Unsupported remote operation"))
	}
}

// Execute only the reviewed binary. Arguments and input are data on the
// existing SSH pipe. EOF after the input means the desktop disconnected.
func runRemoteCommand(root string, q remotehost.Request, in io.Reader, out io.Writer) error {
	if q.InputSize < 0 || q.InputSize > 1<<20 {
		return errors.New("invalid input size")
	}
	if q.Target != "" {
		name := filepath.FromSlash(q.Target)
		if !filepath.IsLocal(name) {
			return errors.New("invalid target")
		}
		dir, err := os.OpenRoot(root)
		if err != nil {
			return err
		}
		info, err := dir.Stat(name)
		dir.Close()
		if err != nil || q.Directory && !info.IsDir() || !q.Directory && !info.Mode().IsRegular() {
			return errors.New("invalid project target")
		}
	}
	input := make([]byte, q.InputSize)
	if _, err := io.ReadFull(in, input); err != nil {
		return err
	}
	loc, err := (toolpath.Lookup{}).Resolve(root, q.Command)
	if err != nil || loc != q.Approved || loc.Path == "" {
		return errors.New("remote executable changed · review it again")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	go func() { var b [1]byte; in.Read(b[:]); cancel() }()
	cmd := exec.CommandContext(ctx, loc.Path, q.Args...)
	configure(cmd)
	cmd.Cancel = func() error { terminate(cmd); return nil }
	cmd.WaitDelay = time.Second
	cmd.Dir = root
	cmd.Env = append(toolpath.InheritedEnvironment(), "NO_COLOR=1")
	cmd.Stdin, cmd.Stdout, cmd.Stderr = bytes.NewReader(input), out, os.Stderr
	return cmd.Run()
}
