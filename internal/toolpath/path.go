// Package toolpath resolves user-selected programs without running them.
package toolpath

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

var simple = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_+.-]*$`)

func Valid(name string) bool {
	return simple.MatchString(name) && !strings.HasSuffix(name, ".") && filepath.IsLocal(name)
}

type Config struct {
	Paths     []string          `json:",omitempty"`
	Overrides map[string]string `json:",omitempty"`
	Env       map[string]string `json:",omitempty"`
}

type Settings map[string]Config // "" for all, extension ID, or server group prefixed with lsp:

// MergeEdits applies this window's edits to the copy just read under the
// settings lock. Only the on-disk copy may be mutated.
func MergeEdits(saved, before, after *Settings) *Settings {
	if after == nil {
		return nil
	}
	if saved == nil || *saved == nil {
		saved = &Settings{}
	}
	for id, next := range *after {
		var old Config
		if before != nil {
			old = (*before)[id]
		}
		dst := (*saved)[id]
		if !slices.Equal(old.Paths, next.Paths) {
			dst.Paths = next.Paths
		}
		dst.Overrides = mergeKeys(dst.Overrides, old.Overrides, next.Overrides)
		dst.Env = mergeKeys(dst.Env, old.Env, next.Env)
		if len(dst.Paths)+len(dst.Overrides)+len(dst.Env) == 0 {
			delete(*saved, id)
		} else {
			(*saved)[id] = dst
		}
	}
	return saved
}

func mergeKeys(dst, old, next map[string]string) map[string]string {
	for k := range old {
		if _, ok := next[k]; !ok {
			delete(dst, k)
		}
	}
	for k, v := range next {
		if prev, ok := old[k]; !ok || v != prev {
			if dst == nil {
				dst = make(map[string]string)
			}
			dst[k] = v
		}
	}
	return dst
}

type Location struct{ Path, Target string }

type Lookup struct {
	Override    string            `json:",omitempty"`
	Paths       []string          `json:",omitempty"`
	ServerPaths []string          `json:",omitempty"`
	Env         map[string]string `json:",omitempty"`
}

func Key(k string) string {
	if runtime.GOOS == "windows" {
		return strings.ToUpper(k)
	}
	return k
}

func override(c Config, name string) string {
	if v := c.Overrides[Key(name)]; v != "" || runtime.GOOS != "windows" {
		return v
	}
	for k, v := range c.Overrides {
		if strings.EqualFold(name, k) {
			return v
		}
	}
	return ""
}

func Merge(global, project Settings, ext, group, name string) Lookup {
	var l Lookup
	scopes := []string{""}
	if ext != "" {
		scopes = append(scopes, ext)
	}
	if group != "" {
		scopes = append(scopes, "lsp:"+group)
	}
	for _, id := range scopes {
		g, p := global[id], project[id]
		for _, c := range []Config{g, p} {
			if path := override(c, name); path != "" {
				l.Override = path
			}
		}
		dirs := g.Paths
		if p.Paths != nil {
			dirs = p.Paths
		}
		if id == "lsp:"+group {
			l.ServerPaths = dirs
			if len(g.Env)+len(p.Env) > 0 {
				l.Env = map[string]string{}
				for _, env := range []map[string]string{g.Env, p.Env} {
					for k, v := range env {
						l.Env[Key(k)] = v
					}
				}
			}
		} else if len(dirs) > 0 {
			l.Paths = append(slices.Clone(dirs), l.Paths...)
		}
	}
	// Old fixed commands may name ./wrappers. Only the project can select one.
	if strings.HasPrefix(name, "./") {
		l.Override = override(project[ext], name)
		if v := override(project["lsp:"+group], name); group != "" && v != "" {
			l.Override = v
		}
	}
	return l
}

func Expand(p string) string {
	if p == "~" || strings.HasPrefix(filepath.ToSlash(p), "~/") {
		if home, e := os.UserHomeDir(); e == nil && filepath.IsAbs(home) {
			return filepath.Join(home, p[1:])
		}
	}
	return p
}

func inspect(path string) (Location, error) {
	if !filepath.IsAbs(path) {
		return Location{}, errors.New("select an absolute executable path")
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(path), ".exe") && !strings.EqualFold(filepath.Ext(path), ".com") {
		return Location{}, errors.New("select a native .exe or .com file")
	}
	info, err := os.Stat(path)
	if err != nil {
		return Location{}, err
	}
	if !info.Mode().IsRegular() {
		return Location{}, fmt.Errorf("%s is not a regular file", path)
	}
	if runtime.GOOS != "windows" {
		if _, err = exec.LookPath(path); err != nil {
			return Location{}, err
		}
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Location{}, err
	}
	return Location{path, target}, nil
}

func inside(root, path string) bool {
	if root == "" {
		return false
	}
	if runtime.GOOS == "darwin" {
		r, e := Canonical(root)
		p, err := Canonical(path)
		if e != nil || err != nil {
			return true
		}
		root, path = r, p
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}

func suffixes(name string) []string {
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(name), ".exe") && !strings.EqualFold(filepath.Ext(name), ".com") {
		return []string{".exe", ".com"}
	}
	return []string{""}
}

func (l Lookup) Resolve(root, name string) (Location, error) {
	if l.Override != "" {
		return inspect(Expand(l.Override))
	}
	if !Valid(name) {
		return Location{}, fmt.Errorf("select an executable for %s in this project", name)
	}
	var extra []string
	switch name {
	case "bun":
		extra = []string{"~/.bun/bin"}
	case "gopls":
		bin := os.Getenv("GOBIN")
		if bin == "" {
			bin = "~/go/bin"
			if dirs := filepath.SplitList(os.Getenv("GOPATH")); len(dirs) > 0 {
				bin = filepath.Join(dirs[0], "bin")
			}
		}
		extra = []string{bin}
	}
	extensions := suffixes(name)
	for i, dirs := range [][]string{l.ServerPaths, l.Paths, filepath.SplitList(os.Getenv("PATH")), extra} {
		for _, dir := range dirs {
			if i != 2 {
				dir = Expand(dir)
			}
			if !filepath.IsAbs(dir) || inside(root, dir) {
				continue
			}
			for _, suffix := range extensions {
				loc, e := inspect(filepath.Join(dir, name+suffix))
				if e == nil && !inside(root, loc.Target) {
					return loc, nil
				}
			}
		}
	}
	return Location{}, &exec.Error{Name: name, Err: exec.ErrNotFound}
}

// Node uses the server's runtime search path, excluding discovery-only paths.
func (l Lookup) Node(root string) (Location, error) {
	l.Override = ""
	l.Paths = nil
	return l.Resolve(root, "node")
}

// Environment belongs to one server. Discovery-only paths stay out of it.
func (l Lookup) Environment(root string) []string {
	var paths, env []string
	for k, v := range l.Env {
		if Key(k) != "PATH" && k != "" && !strings.ContainsAny(k, "=\x00") {
			env = append(env, k+"="+v)
		}
	}
	for _, pair := range InheritedEnvironment() {
		k, _, _ := strings.Cut(pair, "=")
		if _, ok := l.Env[Key(k)]; !ok && Key(k) != "PATH" {
			switch strings.ToUpper(k) {
			case "PYTHONPATH", "NODE_PATH", "LD_LIBRARY_PATH", "DYLD_LIBRARY_PATH":
				_, value, _ := strings.Cut(pair, "=")
				var clean []string
				for _, path := range filepath.SplitList(value) {
					if filepath.IsAbs(path) && !inside(root, path) {
						clean = append(clean, path)
					}
				}
				if len(clean) == 0 {
					continue
				}
				pair = k + "=" + strings.Join(clean, string(os.PathListSeparator))
			}
			env = append(env, pair)
		}
	}
	for i, dirs := range [][]string{l.ServerPaths, filepath.SplitList(os.Getenv("PATH"))} {
		for _, dir := range dirs {
			if i == 0 {
				dir = Expand(dir)
			}
			if filepath.IsAbs(dir) && !inside(root, dir) {
				paths = append(paths, dir)
			}
		}
	}
	return append(env, "PATH="+strings.Join(paths, string(os.PathListSeparator)))
}
