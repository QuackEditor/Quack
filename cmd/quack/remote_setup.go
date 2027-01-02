package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/QuackEditor/Quack/internal/httpbridge"
	"github.com/QuackEditor/Quack/internal/localfile"
	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/remotehost"
)

type helperPlatform struct{ os, arch string }
type remoteServer struct {
	platform helperPlatform
	project  *sshProject
	command  string
}

func (r *sshProject) windowsPath() bool {
	return !r.sftp.Load() && len(r.root) > 3 && r.root[0] == '/' && r.root[2] == ':' && r.root[3] == '/'
}
func (r *sshProject) authority() string {
	u, _ := url.Parse(r.url)
	u.Path = ""
	return u.String()
}
func (r *sshProject) sshCommand(ctx context.Context, script string) *exec.Cmd {
	args := append([]string(nil), r.shared...)
	args = append(args, r.args...)
	cmd := backgroundCommand(ctx, "ssh", append(args, script)...)
	cmd.WaitDelay = time.Second
	return cmd
}
func powerShell(script string) string {
	var buf bytes.Buffer
	binary.Write(&buf, binary.LittleEndian, utf16.Encode([]rune(script)))
	return "powershell.exe -NoProfile -NonInteractive -EncodedCommand " + base64.StdEncoding.EncodeToString(buf.Bytes())
}
func parseHelperPlatform(raw string) (helperPlatform, error) {
	fields := strings.Fields(strings.ToLower(raw))
	if len(fields) != 2 {
		return helperPlatform{}, errors.New("Unrecognized remote platform")
	}
	p := helperPlatform{fields[0], fields[1]}
	switch p.os {
	case "linux", "windows", "freebsd", "openbsd", "netbsd", "darwin":
	default:
		return p, errors.New("Unsupported remote OS")
	}
	switch p.arch {
	case "amd64", "x86_64", "x64":
		p.arch = "amd64"
	case "aarch64", "arm64":
		p.arch = "arm64"
	default:
		return p, errors.New("Unsupported remote CPU")
	}
	return p, nil
}
func (r *sshProject) platform(ctx context.Context) (helperPlatform, error) {
	out, err := r.sshCommand(ctx, "uname -sm").Output()
	if err != nil {
		out, err = r.sshCommand(ctx, powerShell("Write-Output ('windows ' + $env:PROCESSOR_ARCHITECTURE)")).Output()
		if err != nil {
			return helperPlatform{}, errors.New("Could not detect the remote platform over SSH")
		}
	}
	return parseHelperPlatform(string(out))
}

var remoteRelease = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)

func remoteBinary(ctx context.Context, p helperPlatform) ([]byte, error) {
	asset := "quack-server-" + p.os + "-" + p.arch
	if !remoteRelease.MatchString(appVersion) {
		// Never send a random program found on PATH to a remote host.
		exe, err := os.Executable()
		if err != nil {
			return nil, err
		}
		path := filepath.Join(filepath.Dir(exe), asset)
		if _, e := os.Stat(path); os.IsNotExist(e) && p.os == runtime.GOOS && p.arch == runtime.GOARCH {
			path, err = siblingHelper("quack-lsp")
			if err != nil {
				return nil, err
			}
		}
		return os.ReadFile(path)
	}
	dir, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	tag := "v" + strings.TrimPrefix(appVersion, "v")
	dir = filepath.Join(dir, "quack", "servers", tag)
	if err = os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	get := func(name string) ([]byte, error) {
		data, response, e := fetchBytes(ctx, httpbridge.Request{Kind: httpbridge.RemoteHelper, URL: "https://github.com/QuackEditor/Quack/releases/download/" + tag + "/" + name, Limit: 32 << 20})
		if e != nil {
			return nil, e
		}
		if response.Status != 200 {
			return nil, fmt.Errorf("Remote helper download failed · HTTP %d", response.Status)
		}
		return data, nil
	}
	sums := filepath.Join(dir, "SHA256SUMS")
	manifest, err := os.ReadFile(sums)
	if err != nil {
		manifest, err = get("SHA256SUMS")
		if err != nil {
			return nil, err
		}
		if err = cacheRemoteFile(sums, manifest); err != nil {
			return nil, err
		}
	}
	expected := ""
	for line := range strings.SplitSeq(string(manifest), "\n") {
		f := strings.Fields(line)
		if len(f) == 2 && f[1] == asset {
			expected = f[0]
			break
		}
	}
	if len(expected) != 64 {
		return nil, errors.New("No checksum for " + asset)
	}
	path := filepath.Join(dir, asset)
	if b, err := os.ReadFile(path); err == nil && helperHash(b) == expected {
		return b, nil
	}
	data, err := get(asset)
	if err != nil {
		return nil, err
	}
	if helperHash(data) != expected {
		return nil, errors.New("Remote helper checksum mismatch")
	}
	return data, cacheRemoteFile(path, data)
}
func cacheRemoteFile(path string, data []byte) error {
	return atomicWrite(path, 0600, func(w io.Writer) error { _, err := w.Write(data); return err }, nil)
}
func helperHash(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

// Shell commands are fixed strings with a locally computed lowercase hex
// digest. Paths and every other input travel separately over stdin.
func (p helperPlatform) scripts(hash string) (check, install, run string) {
	if p.os == "windows" {
		base := "$ErrorActionPreference='Stop'; $d=Join-Path $HOME '.quack-servers'; $f=Join-Path $d '" + hash + ".exe'; "
		verify := "if ((Get-FileHash -Algorithm SHA256 $f).Hash -ne '" + hash + "'){exit 1}"
		check = powerShell(base + verify)
		install = powerShell(base + "[IO.Directory]::CreateDirectory($d) | Out-Null; $tmp=Join-Path $d ([IO.Path]::GetRandomFileName()); try { $s=[IO.File]::Open($tmp,'CreateNew','Write'); try {[Console]::OpenStandardInput().CopyTo($s)} finally {$s.Dispose()}; if ((Get-FileHash -Algorithm SHA256 $tmp).Hash -ne '" + hash + "'){exit 1}; Move-Item -Force $tmp $f } finally {Remove-Item -Force -ErrorAction SilentlyContinue $tmp}")
		run = powerShell(base + verify + "; $p=Start-Process -FilePath $f -ArgumentList '-quack-server' -NoNewWindow -Wait -PassThru;exit $p.ExitCode")
		return
	}
	sum := "sha256sum"
	switch p.os {
	case "darwin":
		sum = "shasum -a 256"
	case "openbsd", "freebsd", "netbsd":
		sum = "sha256 -q"
	}
	verify := func(file string) string {
		return "result=$(" + sum + " < \"$" + file + "\") && test \"${result%% *}\" = " + hash
	}
	base := "set -e; umask 077; dir=\"$HOME/.quack-servers\"; file=\"$dir/" + hash + "\"; "
	check = base + "test -x \"$file\"; " + verify("file")
	install = base + "mkdir -p \"$dir\"; tmp=$(mktemp \"$dir/.new.XXXXXXXX\"); trap 'rm -f \"$tmp\"' EXIT; cat >\"$tmp\"; " + verify("tmp") + " || exit 1; chmod 700 \"$tmp\"; mv -f \"$tmp\" \"$file\""
	run = check + " || exit 1; exec \"$file\" -quack-server"
	return
}
func (r *sshProject) setupRemote(ctx context.Context) (*remoteServer, error) {
	platform, err := r.platform(ctx)
	if err != nil {
		return nil, err
	}
	data, err := remoteBinary(ctx, platform)
	if err != nil {
		return nil, err
	}
	return r.installRemote(ctx, platform, data)
}
func (r *sshProject) installRemote(ctx context.Context, p helperPlatform, data []byte) (*remoteServer, error) {
	check, install, run := p.scripts(helperHash(data))
	if r.sshCommand(ctx, check).Run() != nil {
		cmd := r.sshCommand(ctx, install)
		cmd.Stdin = bytes.NewReader(data)
		if err := cmd.Run(); err != nil {
			return nil, fmt.Errorf("Install remote helper: %w", err)
		}
	}
	s := &remoteServer{p, r, run}
	_, err := s.request(ctx, remotehost.Request{Op: "hello"})
	if err != nil {
		return nil, err
	}
	return s, nil
}
func (s *remoteServer) request(ctx context.Context, q remotehost.Request) (remotehost.Reply, error) {
	var reply remotehost.Reply
	q.Protocol, q.Root = remotehost.Protocol, s.project.root
	if q.Op == "git" {
		q.InputSize = len(q.Git.Result)
	}
	data, err := json.Marshal(q)
	if err != nil {
		return reply, err
	}
	cmd := s.project.sshCommand(ctx, s.command)
	cmd.Stdin = io.MultiReader(bytes.NewReader(append(data, '\n')), bytes.NewReader(q.Git.Result))
	out, err := startOutput(cmd)
	if err != nil {
		return reply, err
	}
	limit := int64(65536)
	if q.Op == "git" || q.Op == "trash-backup" {
		limit = 46 << 20 // include base64 encoding for a 32 MiB revision
	}
	if q.Op == "metadata" {
		limit = 14 << 20
	}
	b, e := io.ReadAll(io.LimitReader(out, limit))
	out.Close()
	if err = cmd.Wait(); err != nil {
		return reply, err
	}
	if e != nil {
		return reply, e
	}
	if json.Unmarshal(b, &reply) != nil || reply.Protocol != q.Protocol || reply.OS != s.platform.os || reply.Arch != s.platform.arch {
		return reply, errors.New("Remote helper platform or protocol mismatch")
	}
	if reply.Error != "" {
		return reply, errors.New(serverText(reply.Error))
	}
	return reply, nil
}
func (s *remoteServer) startLSP(c *lspClient) error {
	cmd := s.project.sshCommand(c.ctx, s.command)
	in, out, err := startHelper(c.ctx, cmd, 3*time.Second)
	if err != nil {
		return err
	}
	c.input = json.NewEncoder(in)
	reader := bufio.NewReaderSize(out, 65536)
	err = c.input.Encode(remotehost.Request{Op: "lsp", Protocol: remotehost.Protocol, Root: s.project.root})
	var reply remotehost.Reply
	if err == nil {
		var line []byte
		line, err = reader.ReadSlice('\n')
		if err == nil {
			err = json.Unmarshal(line, &reply)
		}
	}
	if err != nil || reply.Error != "" || reply.Protocol != remotehost.Protocol {
		in.Close()
		out.Close()
		cmd.Wait()
		return errors.New("Remote language service unavailable · " + serverText(reply.Error))
	}
	c.replies = make(chan lspbridge.Reply, 1)
	go func() { c.receive(reader); c.helperClosed(); c.stop(); cmd.Wait() }()
	return nil
}
func remoteApproval(r *sshProject) string {
	dir, err := localfile.StateHome()
	if err != nil {
		return ""
	}
	return filepath.Join(dir, "quack", "servers", sessionID(r.authority()), "approved")
}

type setupWork struct {
	cancel context.CancelFunc
	done   chan func()
}

func (a *app) autoRemote() {
	if a.remote != nil {
		a.initRemote(a.remote, a.remote.windowsPath())
	}
	if a.workspace != nil {
		for _, f := range a.workspace.folders {
			if f.ssh != nil && a.WorkspaceSSH[f.Path] {
				a.initRemote(f.ssh, false)
			}
		}
	}
}
func (a *app) initRemote(r *sshProject, ask bool) {
	if r == nil || a.restricted() || a.setups[r] != nil {
		return
	}
	if r.sftp.Load() {
		if ask {
			a.message("Remote tools are unavailable over SFTP")
		}
		return
	}
	approval := remoteApproval(r)
	if approval == "" {
		return
	}
	if _, err := os.Stat(approval); err != nil {
		if !ask {
			return
		}
		a.askMenu(choice(iconWarning, "Install Quack’s remote helper on "+r.authority()+"?", nil), cancelChoice(),
			choice(iconCheck, "Install and keep updated", func() {
				err := os.MkdirAll(filepath.Dir(approval), 0700)
				if err == nil {
					err = os.WriteFile(approval, []byte(r.authority()), 0600)
				}
				if a.messageError(err) {
					return
				}
				a.initRemote(r, true)
			}))
		return
	}
	if a.setups == nil {
		a.setups = map[*sshProject]*setupWork{}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	w := &setupWork{cancel, make(chan func(), 1)}
	a.setups[r] = w
	if ask {
		a.message("Setting up remote tools · " + r.title)
	}
	go func() {
		defer cancel()
		s, err := r.setupRemote(ctx)
		w.done <- func() {
			if err != nil {
				a.notify(iconWarning, "Remote tools unavailable · "+serverText(err.Error()))
				return
			}
			r.server = s
			a.git.requested = true
			if a.remote == r {
				a.extensionsFound()
			}
			if s.platform.os == "windows" {
				r.nativeFiles.Store(s)
				if a.remote == r {
					a.refreshRemote()
				} else {
					a.rebuild()
				}
			}
			if a.remoteFor(a.activeName()) == r {
				a.stopLSP()
			}
			if ask {
				a.message("Remote tools ready · " + r.title)
			}
			a.paint = true
		}
		postWake()
	}()
}
func (a *app) pollSetups() {
	for r, w := range a.setups {
		select {
		case finish := <-w.done:
			delete(a.setups, r)
			finish()
		default:
		}
	}
}
func (a *app) stopSetups() {
	for _, job := range a.setups {
		job.cancel()
	}
	for _, job := range a.setups {
		<-job.done
	}
	a.setups = nil
}
func (a *app) activeRemoteServer() *remoteServer {
	if r := a.remoteFor(a.activeName()); r != nil {
		return r.server
	}
	return nil
}
func (a *app) reviewRemoteTool(s *remoteServer, r toolRequest) {
	a.askRemoteTool(s, r, func(bool) {})
}
func (a *app) askRemoteTool(s *remoteServer, r toolRequest, done func(bool)) {
	cancelRequest := func() { done(false) }
	if a.restricted() {
		cancelRequest()
		return
	}
	a.asyncScan(func(ctx context.Context) func() {
		q, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		reply, err := s.request(q, remotehost.Request{Op: "resolve", Command: r.name})
		return func() {
			if s != a.activeRemoteServer() || r.root != a.languageRoot() || a.restricted() {
				cancelRequest()
				return
			}
			if err != nil {
				cancelRequest()
				a.message("Remote tool · " + err.Error())
				return
			}
			r.node = reply.Node
			allow := func(host bool) {
				if s != a.activeRemoteServer() || a.restricted() {
					cancelRequest()
					return
				}
				if host {
					g := r.grant(reply.Tool)
					g.Project = s.project.authority()
					if a.HostTools == nil {
						a.HostTools = map[string]toolGrant{}
					}
					a.HostTools[sessionID(g.Project)+r.key()] = g
				}
				a.rememberTool(r, reply.Tool)
				if r.group() != "" {
					a.stopLSP()
				}
				done(true)
			}
			a.askMenu(choice(iconWarning, "Run "+r.name+" on "+s.project.authority()+"?", nil), choice(iconBack, "Cancel", cancelRequest),
				choice(iconFolder, s.project.root, nil), choice(iconTerminal, serverText(reply.Tool.Path), nil),
				choice(iconCheck, "Allow for this folder", func() { allow(false) }),
				choice(iconCheck, "Allow for this host", func() { allow(true) }))
			a.picker.cancel = cancelRequest
		}
	})
}
func (a *app) projectGrant(r toolRequest) (toolGrant, bool) {
	g, ok := a.ToolGrants[a.toolGrantKey(r)]
	if !ok && len(a.HostTools) > 0 && remoteURL(r.root) {
		if remote, err := parseSSH(r.root); err == nil {
			host := remote.authority()
			g, ok = a.HostTools[sessionID(host)+r.key()]
			if !ok || g.Project != host {
				return toolGrant{}, false
			}
			g.Project = r.root
		}
	}
	return g, ok
}
