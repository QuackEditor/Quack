package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/QuackEditor/Quack/internal/remotehost"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/localfile"
)

// The extension host remains on the desktop. An SSH project is opt-in and
// cannot inherit tools from the desktop just because an extension is installed.
func (a *app) desktopExtensions() bool {
	return a.session == nil || a.remote == nil || a.remote.server != nil
}

// Extensions see the same root-qualified names as documents.listTabs.
// Resolve the path once before starting a worker. Switching tabs cannot
// redirect an in-flight call to another folder or account.
func (a *app) extensionFileTarget(name string) (string, string, *sshProject, error) {
	if !filepath.IsLocal(name) || filepath.Clean(name) != name || name == "." {
		return "", "", nil, extbridge.Errorf(extbridge.InvalidArgument, "The path must stay inside the project")
	}
	if f, _ := a.folderFor(name); f != nil && f.restricted || a.restricted() {
		return "", "", nil, extbridge.Errorf(extbridge.PermissionDenied, restrictedNotice)
	}
	root, rel, r, err := a.fileTarget(name)
	if err == nil && r != nil && r.server == nil {
		err = extbridge.Errorf(extbridge.PermissionDenied, "Set up remote tools for this folder first")
	}
	return root, rel, r, err
}

func (c *extensionClient) readWorkspaceFile(a *app, m extbridge.Message, name string) {
	x := a.extensions.byID(m.Extension)
	if x == nil || !a.extensionAllowed(x) || x.Permissions.Project == "" {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.PermissionDenied, "Project read permission required"))
		return
	}
	root, rel, remote, err := a.extensionFileTarget(name)
	if err != nil {
		c.reply(m.ID, nil, err)
		return
	}
	c.background(m.ID, func() (any, error) {
		ctx, cancel := context.WithTimeout(c.ctx, 20*time.Second)
		defer cancel()
		return extensionFileText(ctx, root, rel, remote)
	})
}

func extensionFileText(ctx context.Context, root, name string, r *sshProject) (string, error) {
	var data []byte
	var err error
	if r == nil {
		data, err = localfile.ReadIn(root, name, extbridge.MaxText)
	} else {
		var out bytes.Buffer
		_, err = r.receive(ctx, name, extbridge.MaxText, &out)
		data = out.Bytes()
	}
	var large largeDownload
	switch {
	case errors.Is(err, os.ErrNotExist):
		return "", extbridge.Errorf(extbridge.NotFound, "There is no file "+name)
	case errors.Is(err, localfile.ErrNotFile):
		return "", extbridge.Errorf(extbridge.InvalidArgument, name+" is not a file")
	case errors.Is(err, localfile.ErrTooLarge) || errors.As(err, &large):
		return "", extbridge.Errorf(extbridge.TooLarge, name+" is over 1 MiB")
	case err != nil:
		return "", err
	case !utf8.Valid(data):
		return "", extbridge.Errorf(extbridge.InvalidArgument, name+" is not UTF-8 text")
	}
	return string(data), nil
}

// Resolve on the UI thread and retain the server and root in the job. A
// local process must never be the fallback for a disconnected remote tool.
func (a *app) extensionTool(x *installedExtension, command, scope, name string) (toolRequest, error) {
	if a.workspace == nil && a.remote == nil {
		return a.tool(x, command, scope), nil
	}
	if name == "" && a.workspace != nil {
		name = a.activeFolder().key
	}
	root, _, r, err := a.fileTarget(name)
	if err != nil {
		return toolRequest{}, err
	}
	if f, _ := a.folderFor(name); f != nil && f.restricted || a.restricted() {
		return toolRequest{}, errToolDenied
	}
	req := toolRequest{root: root, name: command, scope: scope, ext: x}
	if r != nil {
		if r.server == nil {
			return req, errors.New("Set up remote tools for this folder first")
		}
		req.server = r.server
	}
	return a.boundTool(req), nil
}

// Keep stdin open for the command lifetime so the remote process group
// can be stopped on cancellation, even when the program writes no output.
func (r toolRequest) remoteCommand(ctx context.Context, args []string, input, target string, directory bool) (*exec.Cmd, func(), error) {
	if r.server == nil || r.approved.Path == "" || r.server.project.url != r.root {
		return nil, nil, errToolDenied
	}
	q := remotehost.Request{Op: "exec", Protocol: remotehost.Protocol, Root: r.server.project.root, Command: r.name, Approved: r.approved, Args: args, InputSize: len(input), Target: target, Directory: directory}
	header, err := json.Marshal(q)
	if err != nil || len(header) >= 64<<10 {
		return nil, nil, errors.New("Remote program arguments too large")
	}
	cmd := r.server.project.sshCommand(ctx, r.server.command)
	pipe, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	return cmd, func() {
		go func() {
			if _, err := pipe.Write(append(header, '\n')); err != nil {
				pipe.Close()
				return
			}
			if _, err := io.WriteString(pipe, input); err != nil {
				pipe.Close()
			}
		}()
	}, nil
}
