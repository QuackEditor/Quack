//go:build !darwin

package main

func (a *app) watchRedraw() func() { return func() {} }
