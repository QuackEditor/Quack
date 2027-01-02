package main

import (
	"bufio"
	"context"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/remotehost"
	"github.com/pkg/sftp"
)

// SSH owns authentication, host keys and ~/.ssh/config. Nothing from the URL,
// including the project path, is interpolated into the remote shell command.
//
//go:embed ssh.py
var sshHelper string

type sshProject struct {
	sftp        atomic.Bool
	nativeFiles atomic.Pointer[remoteServer]
	server      *remoteServer
	url         string
	title       string
	root        string
	args        []string
	shared      []string
	controlDir  string
	initial     []entry

	sshChannel              // file list, checks and opening files
	saves      sshChannel   // uploads, so a large save never blocks the window
	checks     sshChannel   // background refresh
	watch      *remoteWatch // reports changes on a connection of its own

	// Set while a window can handle input during a request.
	wait    func(done <-chan struct{}, cancel func())
	stopped bool // the user gave up, until the next pass of the main loop
	listed  int  // file lists requested by the window

	uploads struct {
		sync.Mutex
		stopped bool
		cancel  context.CancelFunc
	}
}

type sshChannel struct {
	mu   sync.Mutex
	conn *sshConn
}

func remoteURL(s string) bool {
	return strings.HasPrefix(s, "ssh:") || strings.HasPrefix(s, "sftp://")
}

func (r *sshProject) displayTitle() string {
	if r.sftp.Load() {
		return strings.Replace(r.title, " · SSH · ", " · SFTP · ", 1)
	}
	return r.title
}

func parseSSH(arg string) (*sshProject, error) {
	invalid := errors.New("expected ssh:// or sftp://[user@]host[:port]/absolute/folder (use SSH keys, no passwords)")
	scheme, rest, _ := strings.Cut(arg, ":")
	if !remoteURL(arg) {
		return nil, invalid
	}
	u, err := url.Parse(scheme + "://" + strings.TrimPrefix(rest, "//"))
	if err != nil || u.Hostname() == "" || !path.IsAbs(u.Path) || strings.ContainsAny(rest, "?#") ||
		!utf8.ValidString(u.Path) || strings.ContainsAny(u.Path, "\x00\r\n") {
		return nil, invalid
	}
	valid := func(s string, ipv6 bool) bool {
		if s == "" || s[0] == '-' {
			return false
		}
		for _, c := range s {
			if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._-", c) || ipv6 && c == ':' {
				continue
			}
			return false
		}
		return true
	}
	host := u.Hostname()
	if !valid(host, strings.HasPrefix(u.Host, "[")) {
		return nil, invalid
	}
	args := []string{
		"-T", "-a", "-x", "-oBatchMode=yes", "-oStrictHostKeyChecking=yes", "-oClearAllForwardings=yes",
		"-oConnectTimeout=12", "-oServerAliveInterval=10", "-oServerAliveCountMax=3",
	}
	if u.User != nil {
		if _, pass := u.User.Password(); pass || !valid(u.User.Username(), false) {
			return nil, invalid
		}
		args = append(args, "-l", u.User.Username())
	}
	if port := u.Port(); port != "" {
		n, e := strconv.ParseUint(port, 10, 16)
		if e != nil || n == 0 {
			return nil, invalid
		}
		args = append(args, "-p", port)
	}
	u.Host = strings.TrimSuffix(u.Host, ":") // also accept ssh:user@host:/path
	u.Path = path.Clean(u.Path)
	u.RawPath = ""
	label := u.Host
	if u.User != nil {
		label = u.User.String() + "@" + label
	}
	r := &sshProject{url: u.String(), title: path.Base(u.Path) + " · SSH · " + label, root: u.Path, args: append(args, "--", host)}
	r.sftp.Store(scheme == "sftp")
	return r, nil
}

type sshConn struct {
	ftp    *sftp.Client
	cmd    *exec.Cmd
	in     io.WriteCloser
	out    *bufio.Reader
	stderr sshErrors
	cancel context.CancelFunc
}

// Keep draining stderr for the lifetime of the connection, but retain
// only the beginning of the diagnostic used by failure.
type sshErrors []byte

func (b *sshErrors) Write(p []byte) (int, error) {
	*b = append(*b, p[:min(len(p), 4096-len(*b))]...)
	return len(p), nil
}

// On Unix a private OpenSSH control socket lets cancellable searches share
// the authenticated transport. The primary connection owns its lifetime.
// Saves use a transport of their own, so nothing waits behind an upload.
func (r *sshProject) multiplex() {
	if runtime.GOOS == "windows" {
		return
	}
	dir, err := os.MkdirTemp("/tmp", "quack-ssh-")
	if err != nil {
		return
	}
	r.controlDir = dir
	r.shared = []string{"-oControlMaster=auto", "-oControlPersist=no", "-S", filepath.Join(dir, "c")}
}

func (r *sshProject) connect(ctx context.Context, own bool) (*sshConn, error) {
	script := fmt.Sprintf("python3 -I -S -c 'import sys; exec(sys.stdin.buffer.read(%d))'", len(sshHelper))
	native := r.nativeFiles.Load()
	ftp := r.sftp.Load()
	if ftp {
		script = "sftp"
	} else if native != nil {
		script = native.command
	} else if r.windowsPath() {
		return nil, errors.New("Set up remote tools to connect to Windows")
	}
	args := append([]string(nil), r.shared...)
	if own && len(args) > 0 {
		args = []string{"-S", "none"}
	}
	if ftp {
		args = append(args, "-s")
	}
	args = append(append(args, r.args...), script)
	c := &sshConn{cmd: backgroundCommand(ctx, "ssh", args...)}
	c.cmd.Stderr = &c.stderr
	// A proxy or other child can keep stderr open after ssh itself is gone.
	c.cmd.WaitDelay = time.Second
	var err error
	if c.in, err = c.cmd.StdinPipe(); err != nil {
		return nil, err
	}
	out, err := c.cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	c.out = bufio.NewReader(out)
	if err = c.cmd.Start(); err != nil {
		return nil, err
	}
	if ftp {
		c.ftp, err = sftp.NewClientPipe(c.out, c.in)
	} else if native != nil {
		err = json.NewEncoder(c.in).Encode(remotehost.Request{Op: "files", Protocol: remotehost.Protocol})
	} else {
		_, err = io.WriteString(c.in, sshHelper)
	}
	if err != nil {
		c.close()
		return nil, c.failure(err)
	}
	return c, nil
}

// Connect for longer than one request. The context only limits connecting.
func (r *sshProject) dial(ctx context.Context, own bool) (*sshConn, error) {
	life, cancel := context.WithCancel(context.Background())
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	c, err := r.connect(life, own)
	if err != nil {
		cancel()
		return nil, err
	}
	c.cancel = cancel
	return c, nil
}

// Text from the server ends up in a one-line notice.
func serverText(s string) string {
	s = strings.ToValidUTF8(s[:min(len(s), 400)], "")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

func (c *sshConn) failure(err error) error {
	if c.cmd != nil && c.cmd.ProcessState != nil && c.cmd.ProcessState.ExitCode() == 127 && strings.Contains(string(c.stderr), "python3") {
		return errNoPython
	}
	// A server cut off for sending too much can complain about that too.
	if msg := serverText(string(c.stderr)); msg != "" && !errors.Is(err, errSSHTooMuch) {
		return errors.New("SSH: " + msg)
	}
	return fmt.Errorf("SSH connection lost: %w", err)
}

func (c *sshConn) close() error {
	c.in.Close()
	timer := time.AfterFunc(time.Second, func() { c.cmd.Process.Kill() })
	defer timer.Stop()
	if c.cancel != nil {
		defer c.cancel()
	}
	return c.cmd.Wait()
}

func (r *sshProject) close() {
	if r.watch != nil {
		r.watch.stop()
	}
	for _, ch := range []*sshChannel{&r.checks, &r.saves, &r.sshChannel} {
		ch.mu.Lock()
		if ch.conn != nil {
			ch.conn.close()
			ch.conn = nil
		}
		ch.mu.Unlock()
	}
	if r.controlDir != "" {
		os.Remove(filepath.Join(r.controlDir, "c"))
		os.Remove(r.controlDir)
	}
}

type sshRequest struct {
	Settings bool          `json:",omitempty"`
	Options  *matchOptions `json:",omitempty"`
	Op       string
	Root     string
	Name     string   `json:",omitempty"`
	To       string   `json:",omitempty"`
	Rev      string   `json:",omitempty"`
	Parents  bool     `json:",omitempty"` // create missing folders
	Size     int      `json:",omitempty"`
	Limit    int64    `json:",omitempty"`
	Expanded []string `json:",omitempty"`
	Files    []string `json:",omitempty"`
	Query    string   `json:",omitempty"`
	Before   int      `json:",omitempty"`
	Window   int      `json:",omitempty"`
}
type sshRow struct {
	Name  string
	Dir   bool
	Depth int
}
type sshReply struct {
	Settings             map[string][]byte
	Files                map[string]sshReply
	Error                string
	Missing              bool
	Rev                  string
	OldRev               string
	Size                 int64
	Mtime                int64
	Rows                 []sshRow
	Name                 string
	Offset, Length, Line int
	Preview              []byte
	PreviewAt            int
	Done                 bool
	Dir                  bool
	Changed              bool
}

var errSSHTooMuch = errors.New("the server sent too much data")

// The file list arrives as a single line. Leave room for about a million rows.
const sshReplyLimit = 64 << 20

func (c *sshConn) reply() (sshReply, error) {
	var v sshReply
	var line []byte
	for {
		part, err := c.out.ReadSlice('\n')
		if len(line)+len(part) > sshReplyLimit {
			return v, errSSHTooMuch
		}
		line = append(line, part...)
		if err == nil {
			err = json.Unmarshal(line, &v)
			if err == nil && max(len(v.Rev), len(v.OldRev)) > 256 {
				err = errSSHTooMuch // these are kept in the session
			}
			return v, err
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return v, err
		}
	}
}

func (v sshReply) problem() error {
	if v.Missing {
		return os.ErrNotExist
	}
	if v.Error != "" {
		return errors.New(serverText(v.Error))
	}
	return nil
}

// Ask from the window thread. The window stays responsive, and the user can
// give up on a server that does not answer.
func (r *sshProject) call(q sshRequest, dst io.Writer, src *tree) (v sshReply, err error) {
	if r.wait == nil {
		return r.exchange(context.Background(), &r.sshChannel, q, dst, src)
	}
	if r.stopped {
		return v, errRemoteStopped
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		v, err = r.exchange(ctx, &r.sshChannel, q, dst, src)
		close(done)
		postWake()
	}()
	r.wait(done, func() {
		r.stopped = true
		cancel()
	})
	<-done
	return v, err
}

// Three persistent connections per window, for the window itself, saves and
// background checks. The watch has another one. Requests and their optional
// raw file payloads are serialized on each. A lost or cancelled connection
// invalidates the stream. Never replay a write automatically once its contents
// were sent, since the server may already have committed it.
func (r *sshProject) exchange(ctx context.Context, ch *sshChannel, q sshRequest, dst io.Writer, src *tree) (sshReply, error) {
	v, err := r.exchangeOnce(ctx, ch, q, dst, src)
	// A missing interpreter means no helper ran. Never retry a failed write.
	if !errors.Is(err, errNoPython) || r.nativeFiles.Load() != nil {
		return v, err
	}
	switch q.Op {
	case "list", "stats", "stat", "read":
		r.sftp.Store(true)
		return r.exchangeOnce(ctx, ch, q, dst, src)
	}
	return v, err
}

func (r *sshProject) exchangeOnce(ctx context.Context, ch *sshChannel, q sshRequest, dst io.Writer, src *tree) (sshReply, error) {
	ch.mu.Lock()
	defer ch.mu.Unlock()
	gaveUp := func() error {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errRemoteTimeout
		}
		return errRemoteStopped
	}
	q.Root = r.root
	var c *sshConn
	var v sshReply
	var err error
	for {
		if ctx.Err() != nil {
			return sshReply{}, gaveUp()
		}
		idle := ch.conn != nil
		if !idle {
			if ch.conn, err = r.dial(ctx, ch == &r.saves); err != nil {
				ch.conn = nil
				if ctx.Err() != nil {
					err = gaveUp()
				}
				return sshReply{}, err
			}
		}
		c = ch.conn
		stop := context.AfterFunc(ctx, c.cancel)
		defer stop()
		if c.ftp != nil {
			v, err = c.sftpRequest(q, dst, src)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				ch.conn = nil
				c.close()
				if ctx.Err() != nil {
					return v, gaveUp()
				}
			}
			return v, err
		}
		if err = json.NewEncoder(c.in).Encode(q); err == nil {
			v, err = c.reply()
		}
		// The save connection can die unnoticed between two saves. Without
		// its contents the server cannot have saved anything yet, so it is
		// safe to ask again. An empty file has no contents to wait for.
		if err == nil || !idle || q.Op != "save" || q.Size == 0 {
			break
		}
		ch.conn = nil
		c.close()
	}
	if err == nil && v.problem() == nil {
		switch q.Op {
		case "read":
			if v.Size < 0 {
				err = os.ErrInvalid
			} else if v.Size > q.Limit {
				// The helper sends no contents, so the connection stays usable.
				return v, largeDownload(v.Size)
			} else {
				_, err = io.CopyN(dst, c.out, v.Size)
			}
		case "save", "newContent":
			w := bufio.NewWriterSize(c.in, 64<<10)
			if err = src.stream(w); err == nil {
				err = w.Flush()
			}
		}
		if err == nil && (q.Op == "read" || q.Op == "save" || q.Op == "newContent") {
			v, err = c.reply()
		}
	}
	if err != nil {
		ch.conn = nil
		c.close()
		if ctx.Err() != nil {
			return v, gaveUp()
		}
		return v, c.failure(err)
	}
	return v, v.problem()
}

func (r *sshProject) list(expanded map[string]bool) ([]entry, error) {
	r.listed++
	v, err := r.call(listRequest(expanded), nil, nil)
	if err != nil {
		return nil, err
	}
	return v.entries(), nil
}

func (v sshReply) entries() []entry {
	entries := make([]entry, 0, len(v.Rows))
	for _, row := range v.Rows {
		if name, ok := sshName(row.Name); ok {
			entries = append(entries, entry{name: name, dir: row.Dir, depth: strings.Count(row.Name, "/")})
		}
	}
	return entries
}

// Report the temporary file of an upload that is still running.
func uploading(e entry) bool {
	id, ok := strings.CutPrefix(filepath.Base(e.name), ".quack-")
	raw, err := hex.DecodeString(id)
	return ok && !e.dir && err == nil && len(raw) == 12
}

// Do not reinterpret a literal backslash in a Unix filename as a separator
// on Windows, or accept an absolute path or a parent directory from a server.
func sshName(raw string) (string, bool) {
	name := filepath.FromSlash(raw)
	return name, name != "." && filepath.IsLocal(name) && filepath.ToSlash(filepath.Clean(name)) == raw
}

// Remote identity belongs to the saved revision, independent of the private
// local file backing the immutable piece tree and its undo history.
type sshFile struct {
	project     *sshProject
	name        string
	rev         string
	size, mtime int64
	stale       atomic.Bool // a save detected a conflict invisible to SFTP metadata
}

func (f *sshFile) Name() string       { return filepath.Base(f.name) }
func (f *sshFile) Mode() os.FileMode  { return 0600 }
func (f *sshFile) IsDir() bool        { return false }
func (f *sshFile) Size() int64        { return f.size }
func (f *sshFile) ModTime() time.Time { return time.Unix(0, f.mtime) }
func (f *sshFile) Sys() any           { return nil }

func (r *sshProject) file(name string, v sshReply) *sshFile {
	return &sshFile{project: r, name: name, rev: v.Rev, size: v.Size, mtime: v.Mtime}
}

// Refresh all open tabs in a single round trip.
func (r *sshProject) tabStats(tabs []*tab) (func(string) (os.FileInfo, error), error) {
	v, err := r.call(statsRequest(tabs), nil, nil)
	if err != nil {
		return nil, err
	}
	return r.tabInfo(v), nil
}

func (r *sshProject) tabInfo(v sshReply) func(string) (os.FileInfo, error) {
	return func(name string) (os.FileInfo, error) {
		st, ok := v.Files[filepath.ToSlash(name)]
		if !ok {
			return nil, os.ErrInvalid
		}
		return r.file(name, st), st.problem()
	}
}

func (s *session) stat(name string) (os.FileInfo, error) {
	root, name, r, err := s.fileTarget(name)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return os.Stat(filepath.Join(root, name))
	}
	v, err := r.call(sshRequest{Op: "stat", Name: filepath.ToSlash(name)}, nil, nil)
	if err != nil {
		return nil, err
	}
	return r.file(name, v), nil
}

// The size comes from the server, and the contents land in a local temporary
// file. Ask before a download could fill the disk.
var askDownloadSize int64 = 100 << 20

type largeDownload int64

func (n largeDownload) Error() string {
	return "Large remote file · " + fileSize(int(n)) + " · refresh to download"
}

// Contents received from the server, not opened yet.
type sshDownload struct {
	path  string
	reply sshReply
}

// Only hand a completed download to the editor. Failed transfers and
// close errors must leave no partial file for a later reload.
func storeSSHDownload(write func(*os.File) (sshReply, error)) (*sshDownload, error) {
	f, err := os.CreateTemp("", "quack-ssh-*")
	if err != nil {
		return nil, err
	}
	v, err := write(f)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(f.Name())
		return nil, err
	}
	return &sshDownload{f.Name(), v}, nil
}

// Small files load on the UI thread. Anything larger goes through fetch.
func (r *sshProject) load(name string, binary bool) (*document, error) {
	f, err := storeSSHDownload(func(dst *os.File) (sshReply, error) {
		return r.call(sshRequest{Op: "read", Settings: true, Name: filepath.ToSlash(name), Limit: askDownloadSize}, dst, nil)
	})
	if err != nil {
		return nil, err
	}
	return r.loadDownload(f, name, binary)
}

func (r *sshProject) loadDownload(f *sshDownload, name string, binary bool) (*document, error) {
	defer os.Remove(f.path)
	d, err := loadNamedDocument(f.path, name, binary)
	if err != nil {
		return nil, err
	}
	d.disk = r.file(name, f.reply)
	d.remoteSettings = f.reply.Settings
	return d, nil
}

// Download on a cancellable connection of its own, so neither a slow transfer
// nor a server that stops sending can hold up other files.
func (r *sshProject) fetch(ctx context.Context, name string, limit int64, got *atomic.Int64) (*sshDownload, error) {
	return storeSSHDownload(func(dst *os.File) (sshReply, error) {
		return r.receive(ctx, name, limit, io.MultiWriter(dst, byteCounter{got}))
	})
}

func (r *sshProject) receive(ctx context.Context, name string, limit int64, dst io.Writer) (sshReply, error) {
	var none sshReply
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c, err := r.connect(ctx, false)
	if err != nil {
		return none, err
	}
	defer func() { cancel(); c.close() }()
	if c.ftp != nil {
		return c.sftpRequest(sshRequest{Op: "read", Root: r.root, Name: filepath.ToSlash(name), Limit: limit}, dst, nil)
	}
	if err = json.NewEncoder(c.in).Encode(sshRequest{Op: "read", Settings: limit > 1<<20, Root: r.root, Name: filepath.ToSlash(name), Limit: limit}); err != nil {
		return none, c.lost(err)
	}
	c.in.Close()
	v, err := c.reply()
	if err != nil {
		return none, c.lost(err)
	}
	if err = v.problem(); err != nil {
		return none, err
	}
	if v.Size < 0 {
		return none, os.ErrInvalid
	}
	if v.Size > limit {
		return none, largeDownload(v.Size)
	}
	if _, err = io.CopyN(dst, c.out, v.Size); err == nil {
		v, err = c.reply()
	}
	if err != nil {
		return none, c.lost(err)
	}
	return v, v.problem()
}

// Explain an unexpected end with whatever ssh printed. Other errors, such as
// a full local disk, already say what went wrong.
func (c *sshConn) lost(err error) error {
	if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, syscall.EPIPE) {
		return err
	}
	c.close()
	return c.failure(err)
}

type byteCounter struct{ n *atomic.Int64 }

func (c byteCounter) Write(p []byte) (int, error) {
	c.n.Add(int64(len(p)))
	return len(p), nil
}

var errSaveStopped = errors.New("save stopped · it may not have reached the server")

func (r *sshProject) saveContext() (context.Context, func(), error) {
	u := &r.uploads
	u.Lock()
	defer u.Unlock()
	if u.stopped {
		return nil, nil, errSaveStopped
	}
	ctx, cancel := context.WithCancel(context.Background())
	u.cancel = cancel
	return ctx, cancel, nil
}

// Stop this save and the rest of its batch.
func (r *sshProject) stopSaves() {
	u := &r.uploads
	u.Lock()
	defer u.Unlock()
	u.stopped = true
	cancelIfSet(u.cancel)
}

func (r *sshProject) allowSaves() {
	r.uploads.Lock()
	r.uploads.stopped = false
	r.uploads.Unlock()
}

func (f *sshFile) save(d *document) error {
	if err := d.src.err(); err != nil {
		return err
	}
	data := d.root.fileTree(d.hasBOM())
	ctx, done, err := f.project.saveContext()
	if err != nil {
		return err
	}
	defer done()
	v, err := f.project.exchange(ctx, &f.project.saves, sshRequest{Op: "save", Name: filepath.ToSlash(d.path), Rev: f.rev, Size: data.len()}, nil, data)
	if errors.Is(err, errSFTPChanged) {
		f.stale.Store(true)
	}
	if errors.Is(err, errRemoteStopped) {
		return errSaveStopped
	}
	if err != nil {
		return err
	}
	d.disk = f.project.file(d.path, v)
	d.saved, d.savedBOM = d.root, d.bom
	d.lastType = time.Time{}
	return nil
}

func (r *sshProject) fileURL(name string) string {
	u, _ := url.Parse(r.url)
	u.Path = path.Join(u.Path, filepath.ToSlash(name))
	return u.String()
}

// A row holds one path and a short preview, so a longer line is not an answer
// from our helper. Rows that are skipped never count towards maxResults, so the
// whole answer needs a limit too, with room for listing millions of files.
const sshSearchLine = 64 << 10

var sshSearchTotal = 1 << 30

// Searches have their own cancellable SSH channel so a large walk never
// occupies the connection used for opening and saving files.
func (r *sshProject) search(ctx context.Context, query string, emit func(sshReply) bool, opts ...matchOptions) error {
	var o *matchOptions
	if len(opts) > 0 {
		copy := opts[0]
		copy.Folder = filepath.ToSlash(copy.Folder)
		o = &copy
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c, err := r.connect(ctx, false)
	if err != nil {
		return err
	}
	defer func() { cancel(); c.close() }()
	if c.ftp != nil {
		return errors.New("SFTP search covers open files only")
	}
	if err = json.NewEncoder(c.in).Encode(sshRequest{Op: "search", Root: r.root, Query: query, Options: o, Before: excerptBefore + maxEmojiBytes, Window: excerptWindow}); err != nil {
		return err
	}
	c.in.Close()
	out := bufio.NewReaderSize(c.out, sshSearchLine)
	for left := sshSearchTotal; ; {
		line, err := out.ReadSlice('\n')
		left -= len(line)
		if errors.Is(err, bufio.ErrBufferFull) || left < 0 {
			return fmt.Errorf("SSH search: %w", errSSHTooMuch)
		}
		var v sshReply
		if err == nil {
			err = json.Unmarshal(line, &v)
		}
		if err != nil {
			if ctx.Err() == nil {
				err = c.lost(err)
			}
			return fmt.Errorf("SSH search: %w", err)
		}
		if v.Done || v.problem() != nil {
			return v.problem()
		}
		name, ok := sshName(v.Name)
		if !ok {
			continue
		}
		v.Name = name
		if !emit(v) {
			return nil
		}
	}
}
