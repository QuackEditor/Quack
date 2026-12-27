package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/QuackEditor/Quack/internal/lspbridge"
)

type outlineRequest struct {
	root   *tree
	kind   syntaxKind
	list   []declaration
	cached bool
}

type extensionSymbol struct {
	Name string `json:"name"`
	Line int    `json:"line"`
}

func (q outlineRequest) run(ctx context.Context) (any, error) {
	if !q.cached {
		var err error
		q.list, err = scanSymbolsLimit(ctx, q.root, q.kind, maxExtensionChoices+1)
		if err != nil {
			return nil, err
		}
	}
	out := extensionResults[extensionSymbol]{Items: []extensionSymbol{}}
	for _, v := range q.list {
		if !out.add(extensionSymbol{v.name, v.row - 1}, len(v.name)) {
			break
		}
	}
	return out, nil
}

type reportedProblem struct {
	Path     string             `json:"path"`
	Position lspbridge.Position `json:"position"`
	Severity string             `json:"severity"`
	Message  string             `json:"message"`
	Code     string             `json:"code,omitempty"`
}

// Copy only bounded values from the UI-owned report. Never start a server,
// load a tab or recompute diagnostics because an extension requested them.
func (a *app) extensionDiagnostics() extensionResults[reportedProblem] {
	out := extensionResults[reportedProblem]{Items: []reportedProblem{}}
	for name, items := range a.session.problems.shown {
		if !extensionPath(name) {
			continue
		}
		path := filepath.ToSlash(name)
		for _, v := range items {
			severity := "error"
			if v.Severity == lspbridge.Warning {
				severity = "warning"
			}
			if !out.add(reportedProblem{path, v.Range.Start, severity, v.Message, v.Code}, len(path)+len(v.Message)+len(v.Code)) {
				return out
			}
		}
	}
	return out
}

type gitPatch struct {
	Patch         string `json:"patch"`
	Truncated     bool   `json:"truncated"`
	SkippedDrafts int    `json:"skippedDrafts"`
}

const patchLimit = 512 << 10

// Stop Git as soon as the reply budget is spent, even with a huge diff.
func readGitOutput(cmd *exec.Cmd, limit int) ([]byte, bool, error) {
	cancelGitChildren(cmd)
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, false, err
	}
	if err = cmd.Start(); err != nil {
		return nil, false, err
	}
	data, err := io.ReadAll(io.LimitReader(pipe, int64(limit)+1))
	extra := len(data) > limit
	if extra || err != nil {
		_ = cmd.Cancel()
	}
	done := cmd.Wait()
	if err != nil {
		return nil, false, err
	}
	if extra {
		return data[:limit], true, nil
	}
	return data, false, done
}

// Worktree changes use the index as their base. A named dirty draft replaces
// its disk path, including when its content matches the index exactly.
func extensionPatch(ctx context.Context, root, name string, staged bool, drafts map[string]*tree, skipped map[string]bool) (any, error) {
	args := []string{"diff", "--relative", "--no-color", "--no-ext-diff", "--no-textconv", "--no-renames", "--src-prefix=a/", "--dst-prefix=b/"}
	if staged {
		args = append(args, "--cached")
	}
	args = append(args, "--")
	if name != "" {
		args = append(args, ":(literal)"+filepath.ToSlash(name))
	} else {
		args = append(args, ".")
	}
	var buf bytes.Buffer
	result := gitPatch{SkippedDrafts: len(skipped)}
	// Bound both the command line and the number of index lookups.
	if len(drafts) > 64 {
		return nil, extbridge.Errorf(extbridge.TooLarge, "Choose a file when more than 64 drafts are open")
	}
	pathBytes := 0
	for _, file := range sortedPaths(drafts) {
		path := filepath.ToSlash(file)
		pathBytes += len(path)
		if pathBytes > 8192 {
			return nil, extbridge.Errorf(extbridge.TooLarge, "Choose a single project path")
		}
		args = append(args, ":(exclude,literal)"+path)
		draft := drafts[file]
		if skipped[file] {
			continue
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		base, large, err := readGitOutput(gitCommand(ctx, root, "cat-file", "blob", ":./"+path), extbridge.MaxText)
		if err != nil || large || bytes.IndexByte(base, 0) >= 0 || !utf8.Valid(base) || draft.len() > extbridge.MaxText {
			result.SkippedDrafts++
			continue
		}
		now, err := treeBytes(ctx, draft)
		if err != nil {
			return nil, err
		}
		base = base[bomSize(base):]
		if bytes.Equal(now, base) {
			continue
		}
		fmt.Fprintf(&buf, "diff --git a/%s b/%s\n--- a/%s\n+++ b/%s\n", path, path, path, path)
		if err = writeDiff(ctx, &buf, base, now); err != nil {
			return nil, err
		}
		if buf.Len() > patchLimit {
			result.Truncated = true
			break
		}
	}
	if !result.Truncated {
		data, extra, err := readGitOutput(gitCommand(ctx, root, args...), patchLimit-buf.Len())
		if err != nil {
			return nil, extbridge.Errorf(extbridge.Failed, "Could not read the Git diff")
		}
		buf.Write(data)
		result.Truncated = extra
	}
	result.Patch = strings.ToValidUTF8(string(buf.Bytes()[:min(buf.Len(), patchLimit)]), "?")
	return result, nil
}

// Use the editor's comparison engine for both draft patches and edit previews.
// Keep the diff literal. Extension output never becomes executable Markdown.
func writeDiff(ctx context.Context, out *bytes.Buffer, old, next []byte) error {
	diff, err := compareLines(ctx, old, textTree(next))
	if err != nil {
		return err
	}
	split := func(b []byte) [][]byte {
		rows := bytes.SplitAfter(b, []byte{'\n'})
		if len(rows[len(rows)-1]) == 0 {
			rows = rows[:len(rows)-1]
		}
		return rows
	}
	before, after := split(old), split(next)
	start := func(at, count int) int {
		if count == 0 {
			return at
		}
		return at + 1
	}
	lines := func(prefix byte, rows [][]byte) {
		for _, b := range rows {
			if out.Len() > patchLimit {
				return
			}
			out.WriteByte(prefix)
			out.Write(b)
			if len(b) > 0 && b[len(b)-1] != '\n' {
				out.WriteString("\n\\ No newline at end of file\n")
			}
		}
	}
	// Group nearby edits and use three context lines on each side, like Git.
	const margin = 3
	for rest := diff.hunks; len(rest) > 0 && out.Len() <= patchLimit; {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		first, last := rest[0], rest[0]
		n := 1
		for n < len(rest) && rest[n].old-(last.old+last.removed) <= 2*margin {
			last = rest[n]
			n++
		}
		lead := min(margin, first.old)
		trail := min(margin, len(before)-last.old-last.removed)
		x, y := first.old-lead, first.line-lead
		end := last.old + last.removed + trail
		removed, added := end-x, last.line+last.added+trail-y
		fmt.Fprintf(out, "@@ -%d,%d +%d,%d @@\n", start(x, removed), removed, start(y, added), added)
		for _, h := range rest[:n] {
			lines(' ', before[x:h.old])
			lines('-', before[h.old:h.old+h.removed])
			lines('+', after[h.line:h.line+h.added])
			x = h.old + h.removed
		}
		lines(' ', before[x:end])
		rest = rest[n:]
	}
	return nil
}
