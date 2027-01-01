package main

import (
	"bytes"
	"context"
	"fmt"
)

func (a *app) askText(hint, text string, submit func(string)) {
	p := &commandPalette{focus: a.focus, hint: hint, submit: submit}
	p.field.set(text)
	p.field.selectAll()
	a.showPicker(p)
}

// Visit a bounded prefix of each line from an immutable snapshot. The
// callback can scan a longer line separately, without buffering it all.
func visitLines(ctx context.Context, t *tree, visit func(row, at, end int, line []byte) bool) error {
	return visitLinesFrom(ctx, t, 0, 4096, visit)
}

func visitLinesFrom(ctx context.Context, t *tree, start, prefix int, visit func(row, at, end int, line []byte) bool) error {
	buf := make([]byte, min(128<<10, t.len()-start))
	var line []byte
	row, at := 1, start
	for p := start; p < t.len(); {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		b := buf[:min(len(buf), t.len()-p)]
		if err := readWindow(t, p, b); err != nil {
			return err
		}
		for len(b) > 0 {
			n := bytes.IndexByte(b, '\n')
			if n < 0 {
				n = len(b)
			}
			line = append(line, b[:min(prefix-len(line), n)]...)
			p += n
			if n == len(b) {
				break
			}
			if !visit(row, at, p, line) {
				return nil
			}
			p++
			at = p
			row++
			line = line[:0]
			b = b[n+1:]
		}
	}
	if at < t.len() {
		visit(row, at, t.len(), line)
	}
	return nil
}

func (a *app) filterLines(q string, exclude bool) {
	d := a.doc()
	t, m := d.root, a.textMatcher(q)
	a.scanFile(t.len(), func(ctx context.Context) func() {
		var labels []string
		var offsets []int
		var scanErr error
		err := visitLines(ctx, t, func(row, at, end int, b []byte) bool {
			i, _ := m.next(b, 0)
			found := i >= 0
			if end-at > len(b) && (!found || m.word) {
				found = false
				scanErr = m.scan(ctx, t, at, end, func(i, j int) bool { found = true; return false })
				if scanErr != nil {
					return false
				}
			}
			if found != exclude {
				labels = append(labels, fmt.Sprintf("%d   %s", row, excerpt(b, 0)))
				offsets = append(offsets, at)
			}
			return len(labels) < maxResults
		})
		return func() {
			if err == nil {
				err = scanErr
			}
			if err != nil {
				a.message(err.Error())
				return
			}
			hint := "Filtered lines"
			if len(labels) == maxResults {
				hint = "Filtered lines · first 3,000"
			}
			a.choices(hint, labels, func(i int) {
				if a.doc() == d && d.root == t {
					a.goTo(jumpTarget{at: offsets[i]}, a.location())
				}
			})
		}
	})
}
