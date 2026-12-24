//go:build !linux

package main

import (
	"hash/crc32"
	"os"
)

var saveTable = crc32.MakeTable(crc32.Castagnoli)

func canSwap(*os.File) bool { return false }
func swapSave(string, *os.File, os.FileInfo, uint32, []saveEdit, func() error) (os.FileInfo, bool, error) {
	return nil, false, nil
}
func recoverSaves() []string                                     { return nil }
func recoveredSave(string, int64, int64, os.FileInfo) []saveEdit { return nil }
