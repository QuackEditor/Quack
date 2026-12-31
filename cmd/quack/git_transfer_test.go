package main

import (
	"bytes"
	"context"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestSyncCredentials(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	ch := make(chan authPrompt, 1)
	path, closeFn, e := askSocket(ctx, "origin", ch)
	must(t, e)
	defer closeFn()
	c, e := net.Dial("unix", path)
	must(t, e)
	defer c.Close()
	_, e = io.WriteString(c, "Password")
	must(t, e)
	select {
	case p := <-ch:
		p.reply <- "example"
	case <-ctx.Done():
		t.Fatal("no prompt")
	}
	b, e := io.ReadAll(c)
	must(t, e)
	if string(b) != "example" {
		t.Fatal("missing response")
	}
	if strings.Contains(transferError(ctx, "origin", []byte("https://example:token@host")).Error(), "token") {
		t.Fatal("credential leaked")
	}
}

func TestSyncAskpass(t *testing.T) {
	exe, err := os.Executable()
	must(t, err)
	prompts := make(chan authPrompt, 1)
	path, stop, err := askSocket(t.Context(), "origin", prompts)
	must(t, err)
	defer stop()
	if runtime.GOOS != "windows" {
		info, err := os.Stat(filepath.Dir(path))
		must(t, err)
		if info.Mode().Perm()&0077 != 0 {
			t.Fatal("authentication socket directory is not private")
		}
	}
	for _, tc := range []struct{ question, kind string }{
		{"Username for 'https://private@example.invalid':", "Username"},
		{"Password for 'https://private@example.invalid':", "Password or token"},
		{"Enter passphrase for key '/private/key':", "Key passphrase"},
		{"Verification code for private:", "Verification code"},
		{"Are you sure you want to continue connecting (yes/no)?", ""},
		{"Unrecognized private question", ""},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		cmd := exec.CommandContext(ctx, exe, tc.question)
		cmd.Env = append(os.Environ(), "QUACK_TEST_ASKPASS="+path)
		var out bytes.Buffer
		cmd.Stdout = &out
		done := make(chan error, 1)
		go func() { done <- cmd.Run() }()
		var hint string
		select {
		case p := <-prompts:
			hint = p.hint
			p.reply <- "fixture-response"
			err = <-done
		case err = <-done:
		}
		cancel()
		if tc.kind == "" {
			if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 1 || hint != "" || out.Len() != 0 {
				t.Fatal("unexpected question prompted the user or received a response")
			}
			continue
		}
		must(t, err)
		if hint != "origin · "+tc.kind || strings.TrimSpace(out.String()) != "fixture-response" {
			t.Fatalf("expected only the generic %s prompt and its response", tc.kind)
		}
	}
}

func TestSyncCredentialCancellation(t *testing.T) {
	a := previewApp(t)
	a.open("a.go")
	d := a.doc()
	original := contents(d.root)
	prompts := make(chan authPrompt, 1)
	a.syncUI.prompts = prompts
	for _, action := range []string{"queued", "interrupted", "escape", "submit"} {
		t.Run(action, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			a.syncUI.cancel = cancel
			reply := make(chan string, 1)
			prompts <- authPrompt{ctx: ctx, hint: "origin · Password or token", reply: reply}
			if action == "queued" {
				cancel()
				a.pollCredentials()
				if a.picker != nil || len(prompts) != 0 || len(reply) != 0 {
					t.Fatal("cancelled prompt was displayed or answered")
				}
				return
			}
			a.pollCredentials()
			if a.picker == nil || a.picker.auth == nil || a.picker.field.text != "" {
				t.Fatal("expected a fresh credential field")
			}
			const text = "fixture entry"
			a.typed(text)
			press(a, "A", ctrl)
			press(a, "X", ctrl)
			press(a, "P", ctrl)
			if a.picker == nil || a.picker.auth == nil || a.picker.field.text != text {
				t.Fatal("editor shortcut acted on the credential field")
			}
			want := ""
			switch action {
			case "interrupted":
				cancel()
				a.pollCredentials()
			case "escape":
				press(a, "Escape", 0)
			case "submit":
				want = text
				press(a, "Return", 0)
			}
			if a.picker != nil || len(reply) != 1 || <-reply != want || (ctx.Err() == nil) != (action == "submit") {
				t.Fatal("incorrect credential submission or cancellation")
			}
			if a.doc() != d || d.dirty() || contents(d.root) != original {
				t.Fatal("credential input reached the document")
			}
		})
	}
}

func TestSyncFetch(t *testing.T) {
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	run("update-ref", "-d", s.Pull.ref())
	ctx, cancel := context.WithCancel(context.Background())
	_, err := transfer(ctx, s, "origin", nil, "fetch", "--", "origin")
	must(t, err)
	if snapshotFor(t, root).Pull.ID != s.Head {
		t.Fatal("failed to fetch")
	}
	cancel()
	if _, e := transfer(ctx, s, "origin", nil, "fetch", "--", "origin"); e == nil {
		t.Fatal("canceled fetch")
	}
	if defaults().AutoFetch || defaults().FetchMinutes != 5 {
		t.Fatal("unexpected network activity")
	}

}
func TestSyncBusyTransferKeepsChannels(t *testing.T) {
	a := previewApp(t)
	a.palette = &themes[0]
	s := syncSnapshot{Branch: "main", Head: "1234567"}
	prompts, progress := make(chan authPrompt, 1), make(chan string, 1)
	u := &a.syncUI
	u.busy, u.prompts, u.progress = make(chan func(), 1), prompts, progress
	a.fetchSync(s, []string{"origin"}, false, nil)
	a.fetchSync(s, []string{"origin"}, true, nil)
	a.checkPush(s, pushReceipt{Remote: "origin", Branch: "main"})
	a.pushTag(s, "origin", "v1")
	a.picker.choose(1) // Confirm
	a.showPush(pushReview{snapshot: s, target: syncTarget{Remote: "origin", Branch: "main"}})
	a.picker.choose(1) // Publish
	a.picker.choose(1) // Confirm
	if u.prompts != prompts || u.progress != progress {
		t.Fatal("a refused transfer detached the active transfer's prompts or progress")
	}
}

func TestSyncTransferProgress(t *testing.T) {
	progress := make(chan string, 1)
	log := transferLog{remote: "origin", progress: progress}
	io.WriteString(&log, "remote: Counting objects:  12% (12/100) secret\r")
	if len(progress) != 1 || <-progress != "12% · Counting objects · origin" {
		t.Fatal("unrecognized transfer progress")
	}
	io.WriteString(&log, strings.Repeat("x", 10000))
	if len(log.tail) > 8192 || len(progress) > 0 {
		t.Fatal("unbounded output")
	}
}

func TestSyncTransferMessagePrivacy(t *testing.T) {
	const private = "https://user:fixture-token@example.invalid/repo\x1b[31m"
	for _, tc := range []struct{ diagnostic, reason string }{
		{"authentication failed", "sign-in needed"},
		{"host key verification failed", "verify the SSH host key"},
		{"rejected (non-fast-forward)", "remote branch changed"},
		{"rejected (already exists)", "another tag"},
		{"rejected", "server rejected"},
		{"unexpected reply", "connection failed"},
	} {
		msg := transferError(t.Context(), "origin", []byte(tc.diagnostic+"\n"+private)).Error()
		if !strings.HasPrefix(msg, "origin · "+tc.reason) || strings.Contains(msg, "fixture-token") || strings.ContainsAny(msg, "\n\x1b") {
			t.Errorf("expected a safe message for %s", tc.diagnostic)
		}
	}
	progress := make(chan string, 1)
	log := transferLog{remote: "origin", progress: progress}
	for _, n := range []string{"-1", "101", "12" + private} {
		_, err := io.WriteString(&log, "Receiving objects: "+n+"% "+private)
		must(t, err)
		if len(progress) != 0 {
			t.Fatal("invalid progress reached the window")
		}
	}
	_, err := io.WriteString(&log, private+" Receiving objects: 100% "+private)
	must(t, err)
	if len(progress) != 1 || <-progress != "100% · Receiving objects · origin" {
		t.Fatal("progress should contain only the percentage, phase and remote name")
	}
}

func TestSyncTransferRespectsProtocolSettings(t *testing.T) {
	root, run := syncFixture(t)
	s := snapshotFor(t, root)
	ctx := context.Background()
	t.Run("narrow env", func(t *testing.T) {
		t.Setenv("GIT_ALLOW_PROTOCOL", "https:ssh")
		if _, err := transfer(ctx, s, "origin", nil, "ls-remote", "--", "origin"); err == nil {
			t.Fatal("ignored inherited GIT_ALLOW_PROTOCOL")
		}
	})
	t.Run("empty env", func(t *testing.T) {
		t.Setenv("GIT_ALLOW_PROTOCOL", "")
		if _, err := transfer(ctx, s, "origin", nil, "ls-remote", "--", "origin"); err == nil {
			t.Fatal("ignored empty GIT_ALLOW_PROTOCOL")
		}
	})
	t.Run("config", func(t *testing.T) {
		run("config", "protocol.file.allow", "never")
		if _, err := transfer(ctx, s, "origin", nil, "ls-remote", "--", "origin"); err == nil {
			t.Fatal("ignored protocol.file.allow=never")
		}
	})
}
