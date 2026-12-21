//go:build !linux

package main

import (
	"context"
	"time"
)

type gitWatch struct{}

func newGitWatch() *gitWatch                          { return nil }
func (*gitWatch) quiet(time.Time) bool                { return false }
func (*gitWatch) close()                              {}
func (*gitWatch) arm(context.Context, string, string) {}
