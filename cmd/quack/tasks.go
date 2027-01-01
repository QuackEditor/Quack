package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/QuackEditor/Quack/internal/lspbridge"
	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

type buildTask struct {
	name string
	args []string
}

func (task buildTask) command() string {
	parts := slices.Clone(task.args)
	for i, arg := range parts {
		if arg == "" || strings.ContainsAny(arg, " \t\"'\\") {
			parts[i] = strconv.Quote(arg)
		}
	}
	return strings.Join(parts, " ")
}

var makeTarget = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9_.-]*$`)

// Inspect manifests only. Running make to list targets can execute recipes.
func discoverTasks(root string) []buildTask {
	var tasks []buildTask
	add := func(name string, args ...string) {
		if len(args) > 256 || len(args) == 0 || args[0] == "" || len(tasks) >= 1500 {
			return
		}
		for _, v := range append([]string{name}, args...) {
			if len(v) > 4096 || strings.IndexFunc(v, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) >= 0 {
				return
			}
		}
		tasks = append(tasks, buildTask{name, args})
	}
	cfg, _ := readProjectSettings(root)
	for _, name := range sortedPaths(cfg.Tasks) {
		add("Project · "+name, cfg.Tasks[name]...)
	}
	exists := func(name string) bool { _, err := projectMetadata(root, name); return err == nil }
	if exists("go.mod") {
		add("Go · build", "go", "build", "./...")
		add("Go · test", "go", "test", "./...")
		add("Go · vet", "go", "vet", "./...")
	}
	if exists("Cargo.toml") {
		for _, op := range []string{"build", "check", "run", "test"} {
			add("Cargo · "+op, "cargo", op)
		}
	}
	var pkg struct {
		Scripts        map[string]string
		PackageManager string
	}
	if data, err := projectMetadata(root, "package.json"); err == nil && json.Unmarshal(data, &pkg) == nil {
		runner := "npm"
		if strings.HasPrefix(pkg.PackageManager, "bun@") || exists("bun.lock") || exists("bun.lockb") {
			runner = "bun"
		}
		for _, name := range sortedPaths(pkg.Scripts) {
			if name != "" && !strings.HasPrefix(name, "-") {
				add(runner+" · "+name, runner, "run", name)
			}
		}
	}
	for _, file := range []string{"GNUmakefile", "makefile", "Makefile"} {
		data, err := projectMetadata(root, file)
		if err != nil {
			continue
		}
		add("Make · default", "make")
		seen := map[string]bool{}
		for line := range strings.SplitSeq(string(data), "\n") {
			if strings.HasPrefix(line, "\t") {
				continue
			}
			line, _, _ = strings.Cut(line, "#")
			targets, rest, ok := strings.Cut(line, ":")
			if !ok || strings.HasPrefix(rest, "=") {
				continue
			}
			for _, name := range strings.Fields(targets) {
				if makeTarget.MatchString(name) && !seen[name] {
					seen[name] = true
					add("Make · "+name, "make", name)
				}
			}
		}
		break
	}
	return tasks
}

func (a *app) taskCommand(id commandID) {
	if a.blockRestricted() {
		return
	}
	if a.remote != nil {
		a.message("Tasks require a local project")
		return
	}
	if id == cancelTask {
		var names []string
		var stops []func()
		if a.term != nil {
			for _, section := range a.term.sections {
				for _, p := range section.tabs {
					if p.task != "" && !p.finished && p.failure == "" {
						names = append(names, p.task)
						stops = append(stops, func() { a.closeTerminal(section, p) })
					}
				}
			}
		}
		if len(names) == 0 {
			a.message("No tasks running")
			return
		}
		a.choices("Stop task", names, func(i int) { stops[i]() })
		return
	}
	if id == runLastTask && a.lastTask.name != "" {
		a.startTask(a.lastTask)
		return
	}
	tasks := discoverTasks(a.root)
	if len(tasks) == 0 {
		a.message("No tasks found · add tasks to .quack/settings.json")
		return
	}
	names := make([]string, len(tasks))
	for i, v := range tasks {
		names[i] = v.name + "    " + v.command()
	}
	a.choices("Run Task", names, func(i int) {
		task := tasks[i]
		a.askMenu(choice(iconWarning, "Run in project terminal?", nil), cancelChoice(),
			choice(iconWarning, task.command(), nil), choice(iconCheck, "Run", func() { a.startTask(task) }))
	})
}

func (a *app) startTask(task buildTask) {
	if a.remote != nil || a.blockRestricted() {
		return
	}
	a.lastTask = task
	if a.term != nil {
	restart:
		for _, section := range a.term.sections {
			for _, p := range section.tabs {
				if p.task == task.name {
					a.closeTerminal(section, p)
					break restart
				}
			}
		}
	}
	a.newTerminal("", true, false)
	p := a.term.current.active
	p.task = task.name
	p.start.Task = slices.Clone(task.args)
	a.session.problems.publish(taskProblemID(task.name), nil)
}

func taskProblemID(name string) string { return "task:" + name }

func (a *app) taskPath(name string) string {
	if filepath.IsAbs(name) {
		rel, err := filepath.Rel(a.root, name)
		if err != nil {
			return ""
		}
		name = rel
	}
	name = filepath.Clean(name)
	if !filepath.IsLocal(name) || !a.projectFile(name) {
		return ""
	}
	return name
}

func (a *app) taskProblem(p *termPane, loc tb.TaskLocation) {
	name := a.taskPath(loc.Path)
	if name == "" || p.task == "" {
		return
	}
	severity := lspbridge.Error
	if strings.Contains(strings.ToLower(loc.Message), "warning") {
		severity = lspbridge.Warning
	}
	v := lspbridge.Diagnostic{Message: loc.Message, Severity: severity, Source: p.task}
	v.Range.Start = lspbridge.Position{Line: loc.Line - 1, Character: loc.Column - 1}
	v.Range.End = v.Range.Start
	v.Range.End.Character++
	if p.issues == nil {
		p.issues = map[string][]lspbridge.Diagnostic{}
	}
	p.issues[name] = append(p.issues[name], v)
	p.changed = true
}

func (a *app) taskLink(row []tb.Run) bool {
	var text strings.Builder
	for _, run := range row {
		text.WriteString(run.Text)
	}
	if loc, ok := tb.ParseTaskLocation(text.String()); ok {
		if name := a.taskPath(loc.Path); name != "" {
			a.blurTerminal()
			a.openLocation(fmt.Sprintf("%s:%d:%d", name, loc.Line, loc.Column))
			return true
		}
	}
	return false
}
