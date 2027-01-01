package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/localfile"
	"github.com/QuackEditor/Quack/internal/lspbridge"
	"github.com/QuackEditor/Quack/internal/toolpath"
)

// A format job only reads the captured revision. The editor owns applying
// the result, including when a Save All has moved on to a background tab.
type formatJob struct {
	rel             string
	server          *remoteServer
	rules           fileRules
	tools           map[string]toolRequest
	pending         *toolRequest
	root, name, eol string
	ext             *installedExtension
	text            *tree
	version         uint64
	selection       *cursor
	ops             []change
	err             error
}

func formatSuffix(name string) string { return strings.ToLower(filepath.Ext(name)) }

func (a *app) newFormatJob(t *tab, ext *installedExtension, selection bool) *formatJob {
	d := t.doc
	j := &formatJob{root: a.root, name: t.Name, eol: d.eol, ext: ext, text: d.root, version: d.version}
	j.tools = map[string]toolRequest{}
	root, rel, r, err := a.fileTarget(t.Name)
	if err != nil {
		j.err = err
		return j
	}
	j.root = root
	if a.workspace != nil || r != nil {
		j.rel = rel
	}
	if r != nil {
		j.server = r.server
	}
	for _, f := range ext.Permissions.Formatters {
		if slices.Contains(f.Files, formatSuffix(t.Name)) {
			name := f.Command[0]
			j.tools[name], j.err = a.extensionTool(ext, name, "formatter", t.Name)
			if j.err != nil {
				return j
			}
		}
	}
	if selection {
		v := d.main()
		j.selection = &v
	}
	return j
}

func (j *formatJob) current(a *app, t *tab) bool {
	return t != nil && t.Name == j.name && t.doc != nil && t.doc.root == j.text && t.doc.version == j.version && !t.doc.readOnly && t.doc.src.ready == nil && (j.ext == nil || a.extensions.byID(j.ext.ID) == j.ext && a.extensionAllowed(j.ext))
}

func (j *formatJob) apply(a *app, d *document) {
	if len(j.ops) == 0 {
		return
	}
	d.applyLineEdits(j.ops)
	if a.doc() == d {
		a.extensionEdited()
	} else {
		a.scheduleSearch()
		a.paint = true
	}
}

func (c *extensionClient) formatFor(a *app, r *extensionRun, run, id uint64, action string) {
	reject := func(message string) { c.reply(id, nil, extbridge.Errorf(extbridge.InvalidArgument, message)) }
	t := a.current()
	if len(r.ext.Permissions.Formatters) == 0 {
		c.reply(id, nil, extbridge.Errorf(extbridge.PermissionDenied, "No declared formatters"))
		return
	}
	if t == nil || t.Untitled || t.doc == nil || a.doc() != t.doc || t.doc.readOnly || a.privateToolFile() || t.doc.binary() || t.diff != nil || !a.desktopExtensions() {
		reject("Open an editable file")
		return
	}
	suffix := formatSuffix(t.Name)
	if !slices.ContainsFunc(r.ext.Permissions.Formatters, func(f extbridge.Formatter) bool { return slices.Contains(f.Files, suffix) }) {
		reject("No formatter for " + t.Name)
		return
	}
	switch action {
	case "toggleOnSave":
		// Turning off this extension's own save hook needs no confirmation.
		if a.FormatOnSave[suffix] == r.ext.ID {
			delete(a.FormatOnSave, suffix)
			a.checkpointSoon()
			a.message("Format on save disabled for " + suffix + " in this project")
			c.reply(id, nil, nil)
			return
		}
		c.askFormatOnSave(a, r, run, id, suffix)
		return
	case "selection":
		if len(t.doc.carets) != 1 || t.doc.main().empty() {
			reject("Select one block of text")
			return
		}
	case "document":
	default:
		reject("Unknown format action")
		return
	}
	select {
	case c.work <- struct{}{}:
	default:
		c.reply(id, nil, extbridge.Errorf(extbridge.Busy, "A formatter is busy"))
		return
	}
	job := a.newFormatJob(t, r.ext, action == "selection")
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	if r.stopFormat != nil {
		r.stopFormat()
	}
	r.stopFormat = cancel
	go func() {
		defer func() { <-c.work; cancel() }()
		job.run(ctx)
		c.post(func(a *app) {
			if a.extensions.client != c || a.extensions.runs[run] != r {
				return
			}
			if job.pending != nil {
				a.reviewTool(*job.pending, func(ok bool) {
					if !ok {
						c.reply(id, nil, errToolDenied)
						return
					}
					if a.extensions.runs[run] != r || a.current() != t || !job.current(a, t) {
						c.reply(id, nil, extbridge.Errorf(extbridge.StaleDocument, "The file changed"))
						return
					}
					r.origin = a.extensionOrigin()
					c.formatFor(a, r, run, id, action)
				})
				return
			}
			if job.err != nil {
				c.reply(id, nil, job.err)
				return
			}
			if a.current() != t || !job.current(a, t) || a.doc() != t.doc || r.origin != a.extensionOrigin() {
				c.reply(id, nil, extbridge.Errorf(extbridge.StaleDocument, "The file changed while formatting"))
				return
			}
			job.apply(a, t.doc)
			if len(job.ops) == 0 {
				a.message("No formatting changes")
			}
			c.reply(id, nil, nil)
		})
	}()
}

func (c *extensionClient) askFormatOnSave(a *app, r *extensionRun, run, id uint64, suffix string) {
	reply := func(err error) {
		p, ask := r.picker, r.ask
		r.ask, r.picker = 0, nil
		if p != nil && a.picker == p {
			a.finishCommands(false)
		}
		if ask == 0 {
			return
		}
		if a.extensions.client == c && a.extensions.runs[run] == r {
			c.reply(ask, nil, err)
		}
		r.origin = a.extensionOrigin()
	}
	cancel := func() { reply(extbridge.Errorf(extbridge.Cancelled, "Format on save cancelled")) }
	allow := func() {
		if a.extensions.client != c || a.extensions.runs[run] != r || a.extensions.byID(r.ext.ID) != r.ext || !a.extensionAllowed(r.ext) {
			cancel()
			return
		}
		if a.FormatOnSave == nil {
			a.FormatOnSave = make(map[string]string)
		}
		a.FormatOnSave[suffix] = r.ext.ID
		a.checkpointSoon()
		a.message("Format on save enabled for " + suffix + " in this project")
		reply(nil)
	}
	list := []menuAction{
		choice(iconClose, "Cancel", cancel),
		choice(iconCheck, "Format "+suffix+" on save with "+r.ext.Name, allow),
	}
	info := func(heading, text string) {
		list = append(list, section(heading, choice(iconRight, text, cancel))...)
	}
	info("Files", suffix+" files in this project")
	var matching []extbridge.Formatter
	for _, f := range r.ext.Permissions.Formatters {
		if slices.Contains(f.Files, suffix) {
			matching = append(matching, f)
		}
	}
	heading := "Runs on every save, with your full access"
	if len(matching) > 1 {
		heading = "One of these runs on every save, with your full access"
	}
	for _, f := range matching {
		line := f.Name + " · " + extbridge.CommandLine(f.Command)
		if f.Local {
			line += " (select project tools in Settings)"
		}
		info(heading, line)
	}
	if prev := a.FormatOnSave[suffix]; prev != "" {
		name := prev
		if other := a.extensions.byID(prev); other != nil {
			name = other.Name + " (" + prev + ")"
		}
		info("Replaces", name)
	}
	a.askMenu(choice(iconWarning, "Format "+suffix+" on save?", nil), list...)
	r.ask, r.picker = id, a.picker
	a.picker.cancel = cancel
}

func hasFormatConfig(root *os.Root, dir, spec string) bool {
	name, key, _ := strings.Cut(spec, "#")
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return false
	}
	path := filepath.Join(dir, name)
	if key == "" {
		info, err := root.Stat(path)
		return err == nil && info.Mode().IsRegular()
	}
	data, err := localfile.Read(root, path, extbridge.MaxText)
	if err != nil {
		return false
	}
	var obj map[string]json.RawMessage
	return json.Unmarshal(data, &obj) == nil && obj[key] != nil
}

// Walk out from the file to the project root, so a package can override its
// workspace. Ties follow declaration order. Never silently change style if a
// configured formatter is missing.
func (j *formatJob) provider() (extbridge.Formatter, error) {
	base := filepath.Clean(j.root)
	start := filepath.Dir(filepath.Join(base, firstText(j.rel, j.name)))
	var choices []extbridge.Formatter
	for _, f := range j.ext.Permissions.Formatters {
		if slices.Contains(f.Files, formatSuffix(j.name)) {
			choices = append(choices, f)
		}
	}
	if j.server != nil && len(choices) > 0 {
		for _, f := range choices {
			if j.tools[f.Command[0]].approved.Path != "" {
				return f, nil
			}
		}
		return choices[0], nil
	}
	if len(choices) > 0 {
		root, err := os.OpenRoot(base)
		if err != nil {
			return extbridge.Formatter{}, errors.New("Could not read the project folder")
		}
		defer root.Close()
		for dir := start; ; dir = filepath.Dir(dir) {
			rel, err := filepath.Rel(base, dir)
			if err != nil || !filepath.IsLocal(rel) {
				break
			}
			for _, f := range choices {
				for _, spec := range f.Config {
					if hasFormatConfig(root, rel, spec) {
						return f, nil
					}
				}
			}
			if dir == base || dir == filepath.Dir(dir) {
				break
			}
		}
	}
	for _, f := range choices {
		if _, err := j.executable(f); err == nil || j.tools[f.Command[0]].lookup.Override != "" {
			return f, nil
		}
	}
	if len(choices) > 0 {
		return choices[0], nil
	}
	return extbridge.Formatter{}, errors.New("No formatter installed for " + formatSuffix(j.name))
}

func (j *formatJob) executable(f extbridge.Formatter) (string, error) {
	loc, err := j.tools[f.Command[0]].resolve()
	return loc.Path, err
}

func (j *formatJob) run(ctx context.Context) {
	if j.err != nil {
		return
	}
	if j.ext != nil {
		j.ops, j.err = j.compute(ctx)
	}
	if j.rules == nil || j.err != nil || ctx.Err() != nil {
		return
	}
	old, err := documentText(j.text)
	if err != nil {
		j.err = err
		return
	}
	next := old
	if len(j.ops) > 0 {
		next, err = documentText(j.text.replaceMany(j.ops))
		if err != nil {
			j.err = err
			return
		}
	}
	if clean := j.rules.normalize(next, j.eol); clean != next {
		j.ops = formatChanges(old, clean, 0)
	}
}

func (j *formatJob) compute(ctx context.Context) ([]change, error) {
	if ctx.Err() != nil {
		return nil, errors.New("Formatting timed out or was cancelled")
	}
	if j.text.len() > extbridge.MaxText {
		return nil, errors.New("File exceeds 1 MiB")
	}
	text, err := documentText(j.text)
	if err != nil || text == "" {
		return nil, err
	}
	f, err := j.provider()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(j.root, firstText(j.rel, j.name))
	tool := j.tools[f.Command[0]]
	var exe string
	if j.server != nil {
		path = strings.TrimSuffix(j.server.project.root, "/") + "/" + filepath.ToSlash(j.rel)
		if j.server.platform.os == "windows" {
			path = strings.TrimPrefix(path, "/")
		}
		if tool.approved.Path == "" {
			err = errToolDenied
		}
	} else {
		exe, err = tool.authorized()
	}
	if err != nil {
		j.pending = &tool
		return nil, err
	}
	args := slices.Clone(f.Command[1:])
	start, end := 0, len(text)
	input := text
	if v := j.selection; v != nil {
		start, end = v.lo(), v.hi()
		switch {
		case f.Fragment:
			input = text[start:end]
		case len(f.Range) > 0:
			args = append(args, f.Range...)
		default:
			return nil, fmt.Errorf("%s has no selection command · Use Format Document", f.Name)
		}
	}
	// Most formatters only use the filename or byte offsets. Count UTF-16
	// units only for commands that request them, without copying the draft.
	var first, last int
	for _, arg := range args {
		if strings.Contains(arg, "{start}") || strings.Contains(arg, "{end}") {
			first = lspbridge.UTF16Len(text[:start])
			last = first + lspbridge.UTF16Len(text[start:end])
			break
		}
	}
	n := strconv.Itoa
	replace := strings.NewReplacer("{path}", path, "{startByte}", n(start), "{length}", n(end-start),
		"{start}", n(first), "{end}", n(last),
		"{first}", n(strings.Count(text[:start], "\n")+1), "{last}", n(strings.Count(text[:end-1], "\n")+1))
	for i, v := range args {
		args[i] = replace.Replace(v)
	}
	var cmd *exec.Cmd
	var feed func()
	if j.server != nil {
		cmd, feed, err = tool.remoteCommand(ctx, args, input, "", false)
		if err != nil {
			return nil, err
		}
	} else {
		cmd = backgroundCommand(ctx, exe, args...)
		cmd.Dir = j.root
		cmd.Env = append(toolpath.InheritedEnvironment(), "NO_COLOR=1")
		cmd.Stdin = strings.NewReader(input)
	}
	var out, diagnostic programOutput
	cmd.Stdout, cmd.Stderr = &out, &diagnostic
	cmd.WaitDelay = 250 * time.Millisecond
	programGroup(cmd)
	cmd.Cancel = func() error { stopProgram(cmd, true); return cmd.Process.Kill() }
	if err = cmd.Start(); err == nil {
		if feed != nil {
			feed()
		}
		err = cmd.Wait()
	}
	if cmd.Process != nil {
		stopLeftovers(cmd)
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s timed out or was cancelled", f.Name)
	}
	if err != nil {
		msg := strings.TrimSpace(diagnostic.String())
		if msg == "" {
			msg = err.Error()
		}
		return nil, fmt.Errorf("%s · %s", f.Name, extensionText(msg, 180))
	}
	output := string(out.text)
	if out.extra || !utf8.ValidString(output) || strings.ContainsAny(output, "\x00\x1b") || strings.TrimSpace(output) == "" && strings.TrimSpace(input) != "" {
		return nil, fmt.Errorf("%s returned invalid or incomplete text", f.Name)
	}
	output = strings.ReplaceAll(output, "\r\n", "\n")
	if j.eol == "\r\n" {
		output = strings.ReplaceAll(output, "\n", "\r\n")
	}
	if j.selection != nil && !f.Fragment {
		if len(output) < start+len(text)-end || !strings.HasPrefix(output, text[:start]) || !strings.HasSuffix(output, text[end:]) {
			return nil, fmt.Errorf("%s would change text outside the selection", f.Name)
		}
		output = output[start : len(output)-(len(text)-end)]
	}
	return formatChanges(text[start:end], output, start), nil
}

// Preserve unchanged runs between whitespace and punctuation edits. Limit
// the search window so a very different result is still linear to apply.
func formatChanges(old, next string, base int) []change {
	var ops []change
	x, y := 0, 0
	for x < len(old) || y < len(next) {
		if x < len(old) && y < len(next) && old[x] == next[y] {
			x++
			y++
			continue
		}
		for x > 0 && x < len(old) && !utf8.RuneStart(old[x]) {
			x--
			y--
		}
		a, b := x, y
		for x < len(old) || y < len(next) {
			if len(ops) >= 8192 || x == len(old) || y == len(next) {
				x, y = len(old), len(next)
				break
			}
			found := false
			for k := 1; k <= 32; k++ {
				if x+k <= len(old) && strings.HasPrefix(old[x+k:], next[y:min(y+4, len(next))]) && y < len(next) {
					x += k
					found = true
					break
				}
				if y+k <= len(next) && strings.HasPrefix(next[y+k:], old[x:min(x+4, len(old))]) && x < len(old) {
					y += k
					found = true
					break
				}
			}
			if found {
				break
			}
			if x < len(old) {
				_, size := utf8.DecodeRuneInString(old[x:])
				x += size
			}
			if y < len(next) {
				_, size := utf8.DecodeRuneInString(next[y:])
				y += size
			}
			if x < len(old) && y < len(next) && old[x] == next[y] {
				break
			}
		}
		ops = append(ops, change{base + a, base + x, next[b:y]})
	}
	return ops
}
