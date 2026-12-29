package main

import (
	"bufio"
	"errors"
	"io"
	"path/filepath"
	"strings"
)

// Git's -z output comes either from a live log/patch or from a status
// snapshot we already hold. Slice the latter without copying each field.
type gitReader struct {
	*bufio.Reader
	data string
	err  error
}

func (r *gitReader) field() string {
	if r.err != nil {
		return ""
	}
	var s string
	if r.Reader != nil {
		s, r.err = r.ReadString(0)
		return strings.TrimSuffix(s, "\x00")
	}
	var ok bool
	s, r.data, ok = strings.Cut(r.data, "\x00")
	if !ok {
		r.err = io.ErrUnexpectedEOF
	}
	return s
}

// Split only the fixed metadata. The last field may be a path containing
// spaces or newlines. Callers keep the small field arrays on the stack.
func splitGitFields(record string, fields []string) bool {
	for i := range len(fields) - 1 {
		fields[i], record, _ = strings.Cut(record, " ")
		if fields[i] == "" {
			return false
		}
	}
	fields[len(fields)-1] = record
	return record != ""
}

// --raw -z has five space-separated fields, then one or two verbatim
// paths. Git log prefixes the first record with a newline.
func (r *gitReader) change(record string) (f stagedFile, name string, code byte) {
	if r.err != nil {
		return
	}
	header, ok := strings.CutPrefix(strings.TrimPrefix(record, "\n"), ":")
	var fields [5]string
	if !ok || !splitGitFields(header, fields[:]) || strings.Contains(fields[4], " ") {
		r.err = errors.New("Invalid Git change record")
		return
	}
	code = fields[4][0]
	f = stagedFile{oldMode: fields[0], mode: fields[1], before: fields[2], after: fields[3], kind: trackedKind(code, '.')}
	name = r.field()
	if f.kind == gitRenamed || f.kind == gitCopied {
		f.from = filepath.FromSlash(name)
		name = r.field()
	}
	return
}

// Read the entire index without walking working files outside a nested project.
func (g *gitStatus) readStaged(data string) bool {
	g.staged = make(map[string]stagedFile)
	r := gitReader{data: data}
	for r.data != "" {
		f, name, code := r.change(r.field())
		if r.err != nil {
			return false
		}
		if code == 'U' {
			g.conflicts = true
			continue
		}
		g.staged[filepath.FromSlash(name)] = f
	}
	return true
}
