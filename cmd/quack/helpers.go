package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func siblingHelper(name string) (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	return exec.LookPath(filepath.Join(filepath.Dir(exe), name))
}

func helperPath(name string) (string, error) {
	if path, err := siblingHelper(name); err == nil {
		return path, nil
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", errors.New("Install " + name + " beside quack or on PATH")
	}
	return path, nil
}
