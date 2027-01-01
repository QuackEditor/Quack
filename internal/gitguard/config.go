// Package gitguard checks Git configuration before local and remote operations.
package gitguard

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

var ErrProgram = errors.New("Git rejected unsafe repository settings · review local Git configuration")

func Hooks(data []byte) (string, error) {
	hooks := os.DevNull
	for len(data) > 0 {
		scope, rest, ok := bytes.Cut(data, []byte{0})
		entry, tail, found := bytes.Cut(rest, []byte{0})
		if !ok || !found {
			return "", errors.New("invalid Git configuration response")
		}
		data = tail
		name, value, _ := bytes.Cut(entry, []byte{'\n'})
		key := strings.ToLower(string(name))
		switch string(scope) {
		case "system", "global", "command":
			// Only explicit absolute user hook directories can replace
			// the default. Never run a repository's .git/hooks.
			if key == "core.hookspath" {
				hooks = os.DevNull
				if filepath.IsAbs(string(value)) {
					hooks = string(value)
				}
			}
		case "local", "worktree":
			if ProgramSetting(key) {
				return "", ErrProgram
			}
		default:
			return "", errors.New("unknown Git configuration scope")
		}
	}
	return hooks, nil
}

func ProgramSetting(key string) bool {
	section, _, _ := strings.Cut(key, ".")
	option := key[strings.LastIndexByte(key, '.')+1:]
	switch section {
	case "filter", "gpg", "credential", "difftool", "mergetool", "include", "includeif", "protocol", "interactive":
		return true
	case "http":
		// Match both [http] and URL-specific [http "..."] settings.
		if strings.HasPrefix(option, "ssl") || strings.HasPrefix(option, "proxy") {
			return true
		}
		switch option {
		case "pinnedpubkey", "extraheader", "cookiefile", "savecookies", "followredirects":
			return true
		}
	case "remote":
		switch option {
		case "uploadpack", "receivepack", "vcs", "proxy", "proxyauthmethod", "proxycommand":
			return true
		}
	case "branch":
		// Local merge options can select an external strategy or silently
		// replace a reviewed merge with a different operation.
		return option == "mergeoptions"
	case "merge", "diff":
		switch option {
		case "driver", "command", "textconv", "external", "tool", "guitool":
			return true
		}
	}
	switch key {
	case "core.hookspath", "core.sshcommand", "core.gitproxy", "core.askpass", "core.editor", "core.pager", "core.alternaterefscommand", "sequence.editor", "commit.gpgsign", "tag.gpgsign", "tag.forcesignannotated", "uploadpack.packobjectshook", "tar.tar.gz.command", "ssh.variant":
		return true
	}
	return false
}
