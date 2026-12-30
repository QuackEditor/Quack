package extbridge

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/QuackEditor/Quack/internal/toolpath"
)

// Args distinguishes API 15's explicit array (including []) from an older
// command ID. The editor reconstructs fixed and target arguments itself.
type Exec struct {
	Args    *[]string `json:"args,omitempty"`
	Stream  bool      `json:"stream,omitempty"`
	Output  string    `json:"output,omitempty"`
	Run     uint64    `json:"run"`
	Program string    `json:"program"`
	Target  *Target   `json:"target,omitempty"`
}

type ExecResult struct {
	Code      int    `json:"code"` // -1 after a signal
	Output    string `json:"output"`
	Truncated bool   `json:"truncated"`
}

const (
	MaxOutput    = 1 << 20 // of a program
	MaxProblems  = 2000
	maxProgram   = 300 // bytes, so that people can read all of it
	maxPrograms  = 10
	MaxTypedLine = 1000
)

type Problem struct {
	Path     string   `json:"path"`
	Position Position `json:"position"`
	Severity string   `json:"severity"` // error or warning
	Message  string   `json:"message"`
	Code     string   `json:"code,omitempty"`
}

// SetProblems replaces all problems of an extension.
type SetProblems struct {
	Problems []Problem `json:"problems"`
}

// A name on PATH, or a file in the project such as ./gradlew.
var projectProgram = regexp.MustCompile(`^(\./)?[a-zA-Z0-9_][a-zA-Z0-9._+-]*(/[a-zA-Z0-9_][a-zA-Z0-9._+-]*)*$`)

func checkProgram(name string) error {
	if !projectProgram.MatchString(name) || strings.Contains(name, "/") && !strings.HasPrefix(name, "./") {
		return fmt.Errorf("%q must be a program name, or a file in the project such as ./gradlew", name)
	}
	return nil
}

func checkCommand(args []string) error {
	if len(args) == 0 {
		return errors.New("list the program and its arguments")
	}
	if err := checkProgram(args[0]); err != nil {
		return err
	}
	if !visible(strings.Join(args, "")) {
		return errors.New("an argument has a line break or an invisible character")
	}
	if len(CommandLine(args)) > maxProgram {
		return fmt.Errorf("must have at most %d bytes, so that the user can read all of it", maxProgram)
	}
	return nil
}

// Invisible characters could hide a part of the command from the user.
func visible(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return !unicode.IsPrint(r) })
}

func (p Permissions) validatePrograms() error {
	if len(p.Executables) > maxPrograms {
		return errors.New("permissions.executables: at most 10")
	}
	for i, n := range p.Executables {
		if !toolpath.Valid(n) || slices.Contains(p.Executables[:i], n) {
			return fmt.Errorf("permissions.executables: invalid or repeated executable %q", n)
		}
	}
	if len(p.Programs) > maxPrograms || len(p.CustomPrograms) > maxPrograms {
		return fmt.Errorf("permissions.programs and permissions.customPrograms: at most %d each", maxPrograms)
	}
	for id, args := range p.Programs {
		at := "permissions.programs." + id + ": "
		if !commandPattern.MatchString(id) {
			return errors.New(at + "use letters, digits and dashes, starting with a lowercase letter")
		}
		if err := checkCommand(args); err != nil {
			return errors.New(at + err.Error())
		}
	}
	for id, title := range p.CustomPrograms {
		if !commandPattern.MatchString(id) {
			return fmt.Errorf("permissions.customPrograms.%s: use letters, digits and dashes, starting with a lowercase letter", id)
		}
		if !oneLine(title, 40) || !visible(title) {
			return fmt.Errorf("permissions.customPrograms.%s: the title must be one line of at most 40 bytes", id)
		}
		if p.Programs[id] != nil {
			return fmt.Errorf("permissions.customPrograms.%s: is also in programs", id)
		}
	}
	return nil
}

// CheckExec returns why an extension can't run a program.
func (p Permissions) CheckExec(id string) error {
	if p.Programs[id] == nil && p.CustomPrograms[id] == "" && p.Targets[id] == nil {
		return Errorf(PermissionDenied, fmt.Sprintf("Add %q to permissions.programs, permissions.targets or permissions.customPrograms in quack.json", id))
	}
	return nil
}

func (p Permissions) describePrograms() (list []string) {
	for _, id := range slices.Sorted(maps.Keys(p.Targets)) {
		list = append(list, "Run “"+CommandLine(p.Targets[id])+"” with your full access. Quack supplies project paths and literal name filters.")
	}
	for _, f := range p.Formatters {
		list = append(list, "Format drafts and ask to format on save with “"+CommandLine(f.Command)+"” with your full access"+f.describeDetails())
	}
	for _, id := range slices.Sorted(maps.Keys(p.Processes)) {
		if entry := p.BackgroundProcesses[id]; entry != "" {
			list = append(list, "Run “"+CommandLine(p.Processes[id])+"” with your full access. "+entry+" can keep it running, send input and read output after closing the view or quitting Quack.")
			continue
		}
		list = append(list, "Run “"+CommandLine(p.Processes[id])+"” with your full access, send input and read its output while the WebView is open")
	}
	for _, name := range p.Executables {
		list = append(list, "Request "+name+" with arbitrary arguments. This can run code with your full access. Each executable needs separate approval.")
	}
	for _, id := range slices.Sorted(maps.Keys(p.Programs)) {
		list = append(list, "Run “"+CommandLine(p.Programs[id])+"” on your computer, with your full access")
	}
	for _, id := range slices.Sorted(maps.Keys(p.CustomPrograms)) {
		list = append(list, "Run a command that you type in, with your full access: "+p.CustomPrograms[id])
	}
	return list
}

// CommandLine shows arguments so that each one can be told from the next.
func CommandLine(args []string) string {
	list := make([]string, len(args))
	for i, s := range args {
		if list[i] = s; s == "" || strings.ContainsAny(s, " \t'\"\\"+operators+"$*?") || strings.HasPrefix(s, "#") || strings.HasPrefix(s, "~") {
			list[i] = "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
		}
	}
	return strings.Join(list, " ")
}

const operators = "|&;<>()`"

// SplitCommand turns a typed line into a program and its arguments. Quotes
// work as in a shell. What only a shell can do is refused, since it would
// reach the program as plain text. backslash says whether one escapes the next
// character, which it doesn't on Windows.
func SplitCommand(line string, backslash bool) ([]string, error) {
	noShell := func(s string) error {
		return fmt.Errorf("Quack runs this without a shell, so %s doesn’t work. Put quotes around it, or use a script", s)
	}
	if len(line) > MaxTypedLine {
		return nil, fmt.Errorf("The command is over %d bytes", MaxTypedLine)
	}
	if line = strings.TrimSpace(line); !visible(line) {
		return nil, errors.New("The command has an invisible character")
	}
	var args []string
	var word strings.Builder
	in, quoted, quote := false, false, rune(0) // in a word, one with quotes
	text := []rune(line)
	for i := 0; i < len(text); i++ {
		r := text[i]
		next := rune(0)
		if i+1 < len(text) {
			next = text[i+1]
		}
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote == '\'':
			word.WriteRune(r)
		case r == '\\' && backslash && (quote == 0 || strings.ContainsRune("\\\"$`", next)):
			if next == 0 {
				return nil, errors.New("The command ends with a backslash")
			}
			word.WriteRune(next)
			in, quoted = true, true
			i++
		case r == '$' || r == '`':
			return nil, noShell(string(r))
		case quote != 0:
			word.WriteRune(r)
		case r == '"' || r == '\'':
			quote, in, quoted = r, true, true
		case r == ' ':
			if in {
				args = append(args, word.String())
				word.Reset()
				in, quoted = false, false
			}
		case strings.ContainsRune(operators+"*?", r), !in && (r == '~' || r == '#'):
			return nil, noShell(string(r))
		case r == '=' && len(args) == 0 && !quoted:
			return nil, errors.New("Quack runs this without a shell. Use “env NAME=value program” to set a variable")
		default:
			word.WriteRune(r)
			in = true
		}
	}
	if quote != 0 {
		return nil, errors.New("A quote is missing its end")
	}
	if in {
		args = append(args, word.String())
	}
	if len(args) == 0 || args[0] == "" {
		return nil, errors.New("Enter a command")
	}
	return args, nil
}

func (p Permissions) ExecArguments(q Exec) ([]string, error) {
	if q.Args == nil {
		return p.Arguments(q.Program, q.Target)
	}
	if !toolpath.Valid(q.Program) || q.Target != nil {
		return nil, Errorf(InvalidArgument, "Expected an executable name and argument array")
	}
	if !slices.Contains(p.Executables, q.Program) {
		return nil, Errorf(PermissionDenied, "Declare "+q.Program+" in permissions.executables")
	}
	for _, arg := range *q.Args {
		if strings.IndexByte(arg, 0) >= 0 {
			return nil, Errorf(InvalidArgument, "NUL in argument")
		}
	}
	return append([]string{q.Program}, *q.Args...), nil
}
