package extbridge

import (
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"
)

// Targets never supply flags or raw patterns. Each replacement occupies a
// complete argument and the manifest fixes both the program and the order.
type Target struct {
	Path  string   `json:"path,omitempty"`
	Names []string `json:"names,omitempty"`
}

type Formatter struct {
	Name     string   `json:"name"`
	Files    []string `json:"files"`
	Config   []string `json:"config,omitempty"`
	Command  []string `json:"command"`
	Range    []string `json:"range,omitempty"`
	Local    bool     `json:"local,omitempty"`
	Fragment bool     `json:"fragment,omitempty"`
}

func (f Formatter) describeDetails() string {
	prefix := ""
	if f.Local {
		prefix = " (prefer project node_modules/.bin)"
	}
	if len(f.Range) > 0 {
		prefix += " (selection adds " + CommandLine(f.Range) + ")"
	}
	if len(f.Config) > 0 {
		prefix += ". Quack looks for its config files in the project and the folders above it, to choose the formatter, and runs it in the project folder."
	}
	return prefix
}

func (p Permissions) validateTools() error {
	if len(p.Targets) > maxPrograms || len(p.Formatters) > maxPrograms {
		return errors.New("at most 10 targets and 10 formatters")
	}
	for id, args := range p.Targets {
		if !commandPattern.MatchString(id) || p.Programs[id] != nil || p.CustomPrograms[id] != "" {
			return fmt.Errorf("invalid or duplicate target %q", id)
		}
		if err := checkCommand(args); err != nil {
			return fmt.Errorf("targets.%s: %w", id, err)
		}
		paths, names := 0, 0
		for _, arg := range args[1:] {
			switch arg {
			case "{file}", "{directory}":
				paths++
			case "{names}", "{segments}":
				names++
			default:
				if strings.ContainsAny(arg, "{}") {
					return fmt.Errorf("targets.%s: use a whole argument for a placeholder", id)
				}
			}
		}
		if paths != 1 || names > 1 {
			return fmt.Errorf("targets.%s needs one project path and at most one name filter", id)
		}
	}
	seen := map[string]bool{}
	for _, f := range p.Formatters {
		if !oneLine(f.Name, 40) || !visible(f.Name) || seen[f.Name] || len(f.Files) == 0 || len(f.Files) > 100 || len(f.Config) > 50 || f.Fragment && len(f.Range) > 0 {
			return fmt.Errorf("invalid or duplicate formatter %q", f.Name)
		}
		seen[f.Name] = true
		if err := checkCommand(append(slices.Clone(f.Command), f.Range...)); err != nil || len(f.Command) == 0 || f.Local && strings.Contains(f.Command[0], "/") || strings.ContainsAny(f.Command[0], "{}") {
			return fmt.Errorf("invalid formatter command for %s", f.Name)
		}
		for _, ext := range f.Files {
			if !extensionPattern.MatchString(ext) || !visible(ext) || len(ext) > 60 {
				return fmt.Errorf("invalid formatter suffix %q", ext)
			}
		}
		for _, name := range f.Config {
			if !oneLine(name, 80) || strings.ContainsAny(name, "/\\*") || name == "." || name == ".." {
				return fmt.Errorf("invalid formatter config %q", name)
			}
		}
	}
	return nil
}

// Arguments builds the exact argv both for quack-ext test and for the
// editor. The editor also checks the file under os.Root before starting.
func (p Permissions) Arguments(id string, t *Target) ([]string, error) {
	if err := p.CheckExec(id); err != nil {
		return nil, err
	}
	args := slices.Clone(p.Targets[id])
	invalid := func() ([]string, error) { return nil, Errorf(InvalidArgument, "Invalid target for "+id) }
	if args == nil {
		if t != nil {
			return invalid()
		}
		return p.Programs[id], nil
	}
	if t == nil || !fs.ValidPath(t.Path) || len(t.Path) > 1024 || !visible(t.Path) || strings.ContainsAny(t.Path, "\\:") || strings.Contains(t.Path, "...") || len(t.Names) > 500 {
		return invalid()
	}
	quoted := make([]string, len(t.Names))
	size := 0
	for i, n := range t.Names {
		size += len(n)
		if size > 8192 || n == "" || !visible(n) {
			return invalid()
		}
		quoted[i] = regexp.QuoteMeta(n)
	}
	filtered := false
	for i, a := range args {
		switch a {
		case "{directory}", "{file}":
			if a == "{file}" && t.Path == "." {
				return invalid()
			}
			args[i] = "./" + t.Path
			if t.Path == "." {
				args[i] = "."
			}
		case "{names}":
			filtered = true
			args[i] = "^(" + strings.Join(quoted, "|") + ")$"
		case "{segments}":
			filtered = true
			for _, n := range quoted {
				if strings.Contains(n, "/") {
					return invalid()
				}
			}
			args[i] = "^" + strings.Join(quoted, "$/^") + "$"
		}
	}
	if filtered != (len(quoted) > 0) {
		return invalid()
	}
	return args, nil
}
