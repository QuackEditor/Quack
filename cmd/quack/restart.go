package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/QuackEditor/Quack/internal/localfile"
)

const (
	restartEnv         = "_QUACK_RESTART"
	terminalRestartEnv = "_QUACK_TERM_RESTART"
	restartAck         = 4
)

// A restart travels through the same queue as SIGTERM, so both event loops
// save and shut down as they would for a normal quit.
type restartRequest struct {
	terminal string
	exe      string
	all      bool
}

func (restartRequest) String() string { return "restart" }
func (restartRequest) Signal()        {}

func (a *app) quitFor(sig os.Signal) {
	a.restart, _ = sig.(restartRequest)
	a.quit = true
}

func (a *app) restartFromPalette(all bool) {
	exe, err := os.Executable()
	if err == nil {
		// The running binary may have been removed since launch.
		_, err = exec.LookPath(exe)
	}
	if err != nil {
		a.notify(iconWarning, "Could not restart Quack · "+err.Error())
		return
	}
	a.quitFor(restartRequest{exe: exe, all: all})
}

// Every window, including welcome, records its socket under the state
// directory. Windows with a separate state home stay independent.
func restartDir() (string, error) {
	base, err := localfile.StateHome()
	return filepath.Join(base, "quack", "windows"), err
}

func listenForRestart(requests chan<- os.Signal) (func(), error) {
	dir, err := restartDir()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	// Pin the launch path before a rebuild replaces the running binary.
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	entry := filepath.Join(dir, strconv.Itoa(os.Getpid()))
	return listenLocal("quack-restart-", func(path string) error {
		return os.WriteFile(entry, []byte(path), 0600)
	}, func() { os.Remove(entry) }, func(_ context.Context, conn net.Conn) {
		defer conn.Close()
		conn.SetDeadline(time.Now().Add(time.Second))
		request, err := bufio.NewReader(io.LimitReader(conn, 64<<10)).ReadString(0)
		if err != nil {
			return
		}
		if request[:len(request)-1] != exe {
			return
		}
		select {
		case requests <- restartRequest{exe: exe}:
			conn.Write([]byte{restartAck})
		default:
		}
	})
}

func restartWindows(exe string) error {
	dir, err := restartDir()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	var failed error
	for _, entry := range entries {
		name := filepath.Join(dir, entry.Name())
		path, err := os.ReadFile(name)
		if err != nil {
			continue // The window just closed.
		}
		conn, err := net.DialTimeout("unix", string(path), time.Second)
		if err != nil {
			var timeout net.Error
			if !errors.As(err, &timeout) || !timeout.Timeout() {
				os.Remove(name) // Left behind by a crash.
				continue
			}
		} else {
			err = requestRestart(conn, exe)
		}
		if err != nil {
			failed = errors.Join(failed, fmt.Errorf("restart window %s: %w", entry.Name(), err))
		}
	}
	return failed
}

func requestRestart(conn net.Conn, exe string) error {
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(conn, exe+"\x00"); err != nil {
		return err
	}
	var ack [1]byte
	if _, err := io.ReadFull(conn, ack[:]); err != nil {
		return err
	}
	if ack[0] != restartAck {
		return errors.New("unexpected reply")
	}
	return nil
}

type relaunch struct {
	restartRequest
	view     string
	args     []string
	detached bool
}

// Capture window state before SDL closes it. The session holds the rest.
func (a *app) relaunch(detached bool) *relaunch {
	if a.restart.exe == "" {
		return nil
	}
	r := &relaunch{restartRequest: a.restart, view: a.focus, detached: detached}
	if !detached {
		// Keep -wait and trace output for the process that started this window.
		flag.Visit(func(f *flag.Flag) {
			if f.Name != "maximized" && f.Name != "fullscreen" {
				r.args = append(r.args, "-"+f.Name+"="+f.Value.String())
			}
		})
	}
	maximized, fullscreen, minimized := a.win.placement()
	if fullscreen {
		r.args = append(r.args, "-fullscreen")
	} else if maximized {
		r.args = append(r.args, "-maximized")
	}
	if minimized {
		r.view += ",minimized"
	}
	if a.welcome == nil {
		r.args = append(r.args, a.root)
	}
	return r
}

// The project lock and the window are released by now.
func (r *relaunch) start() error {
	// Our listener is gone. Notify the remaining windows before replacing
	// this process so every request has time to reach its destination.
	if r.all {
		if err := restartWindows(r.exe); err != nil {
			fmt.Fprintln(os.Stderr, "quack:", err)
		}
	}
	os.Setenv(restartEnv, r.view)
	if r.terminal != "" {
		os.Setenv(terminalRestartEnv, r.terminal)
	}
	if r.detached {
		return launchProgram(context.Background(), r.exe, r.args)
	}
	return replaceProcess(r.exe, r.args)
}

type savedView struct {
	focus     string
	minimized bool
	failed    error
}

func restartedView() *savedView {
	value, ok := os.LookupEnv(restartEnv)
	if !ok {
		return nil
	}
	os.Unsetenv(restartEnv)
	focus, state, _ := strings.Cut(value, ",")
	return &savedView{focus: focus, minimized: state == "minimized"}
}

func (a *app) restoreView(v *savedView) {
	if v == nil {
		return
	}
	if a.welcome != nil {
		if v.failed != nil {
			a.welcome.message = strings.Join(strings.Fields(v.failed.Error()), " ")
		}
	} else if v.focus == "code" && a.doc() != nil {
		a.focus = "code"
	}
}

func (v *savedView) minimize(w *window) {
	if v != nil && v.minimized {
		w.minimize()
	}
}
