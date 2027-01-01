package main

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"

	"github.com/QuackEditor/Quack/internal/localfile"
)

const commandHistoryFile = "recent-commands.json"

// Resolve names against the current palette. Command IDs can change between
// builds and an extension or project action may no longer be available.
func readCommandHistory(dir string) ([]string, error) {
	data, err := os.ReadFile(filepath.Join(dir, commandHistoryFile))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var names []string
	if json.Unmarshal(data, &names) != nil {
		return nil, nil
	}
	return names, nil
}

func commandRecency() map[string]int {
	ranks := make(map[string]int)
	if base, err := localfile.StateHome(); err == nil {
		names, _ := readCommandHistory(filepath.Join(base, "quack"))
		for i, name := range names {
			ranks[name] = len(names) - i
		}
	}
	return ranks
}

func rememberCommand(c command) {
	switch c.id {
	case tabNumber, recentCommands, toggleLSP, toggleSemantic, lspDefinition, lspTypeDefinition, lspImplementation, lspReferences, lspRename, lspSignature, lspActions, lspSymbols, lspRefactor, lspExtract, lspInline, lspRewrite, lspOrganizeImports, lspFixAll:
		return
	}
	// Re-read under the lock so another window's choices survive.
	_ = withRecentLock("recent-commands.lock", func(dir string) error {
		names, err := readCommandHistory(dir)
		if err != nil {
			return err
		}
		if i := slices.Index(names, c.name); i == 0 {
			return nil
		} else if i > 0 {
			names = slices.Delete(names, i, i+1)
		}
		names = slices.Insert(names, 0, c.name)
		names = names[:min(len(names), recentLimit)]
		return atomicWrite(filepath.Join(dir, commandHistoryFile), 0600, func(w io.Writer) error { return json.NewEncoder(w).Encode(names) }, nil)
	})
}
