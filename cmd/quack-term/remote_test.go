package main

import (
	"os/exec"
	"runtime"
	"strings"
	"testing"

	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

func TestRemoteTaskArguments(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX SSH launch")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("needs python3")
	}
	dir := t.TempDir()
	literal := "an argument ' with $HOME and ; echo hello"
	cmd := remoteLaunch(tb.Request{Dir: dir, Task: []string{"printf", "%s", literal}})
	if strings.Contains(cmd, literal) {
		t.Fatal("raw argument in script")
	}
	result, err := exec.Command("sh", "-c", cmd).Output()
	if err != nil || string(result) != literal {
		t.Fatal(string(result), err)
	}
}
