package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type compareSpec struct {
	kind commandID
	name string
}
type comparison struct {
	compareSpec
	label             string
	source, reference *tree
	other             *tab
}

func (a *app) compareTab() {
	var names, labels []string
	for _, t := range a.Tabs {
		if t != a.current() && t.diff == nil {
			names = append(names, t.Name)
			labels = append(labels, t.label())
		}
	}
	a.choices("Compare with tab", labels, func(i int) { a.startCompare(compareSpec{compareTab, names[i]}) })
}

func (a *app) endComparison() {
	if a.comparison == nil {
		return
	}
	a.closeHunk()
	a.changes.stop()
	a.changes = diffTracker{}
	a.comparison = nil
	a.paint = true
}
func (a *app) comparisonCurrent(c *comparison) bool {
	d := a.doc()
	if d == nil || d.root != c.source {
		return false
	}
	switch c.kind {
	case compareSave:
		return d.saved == c.reference
	case compareTab:
		return c.other != nil && c.other.doc != nil && c.other.doc.root == c.reference
	}
	return true
}
func (a *app) startCompare(spec compareSpec) {
	if a.revision != nil {
		a.message("Close file history to start another comparison")
		return
	}
	d := a.doc()
	if d == nil {
		// The file list stays open after the last tab closes.
		a.message("Open a text file")
		return
	}
	if spec.kind == 0 {
		a.message("Choose a comparison first")
		return
	}
	if d.src != nil && d.src.ready != nil {
		a.message("Wait for indexing")
		return
	}
	name := a.activeName()
	c := &comparison{compareSpec: spec, source: d.root}
	switch spec.kind {
	case compareSave:
		c.label, c.reference = name+" · Last save", d.saved
	case compareTab:
		for _, t := range a.Tabs {
			if t.Name == spec.name && t != a.current() {
				if err := a.loadTab(t); err != nil {
					a.message(err.Error())
					return
				}
				if t.doc.binary() {
					a.message("Choose a text tab")
					return
				}
				c.label, c.reference, c.other = t.label()+" · Draft", t.doc.root, t
				break
			}
		}
		if c.other == nil {
			a.message("Tab closed")
			return
		}
	case compareFile:
		if !filepath.IsLocal(spec.name) {
			a.message("Choose a project file")
			return
		}
		c.label = spec.name + " · Disk"
	}
	a.endComparison()
	a.lastComparison = spec
	root, remote := a.root, a.remote
	a.asyncScan(func(ctx context.Context) func() {
		var ref []byte
		var err error
		if spec.kind == compareFile {
			if remote != nil {
				var buf bytes.Buffer
				_, err = remote.receive(ctx, spec.name, maxDiffBytes, limitedBuffer{&buf})
				var large largeDownload
				if errors.As(err, &large) {
					err = errPreviewLarge
				}
				ref = buf.Bytes()
			} else {
				if path, e := resolveProjectPath(root, spec.name); e == nil {
					var f *os.File
					f, err = openShared(path)
					if err == nil {
						ref, err = readBounded(f)
						f.Close()
					}
				} else {
					err = os.ErrNotExist
				}
			}
			ref = ref[bomSize(ref):] // documents leave the mark out of their text
		} else {
			ref, err = treeBytes(ctx, c.reference)
		}
		var diff gitDiff
		if err == nil {
			diff, err = compareText(ctx, ref, c.source)
		}
		return func() {
			if err != nil {
				a.message(err.Error())
				return
			}
			if !a.comparisonCurrent(c) {
				a.message("Draft changed · Refresh Comparison")
				return
			}
			if len(diff.hunks) == 0 {
				a.message("Files are identical")
				return
			}
			a.closeHunk()
			a.changes.stop()
			a.changes = diffTracker{diffKey: diffKey{name: name, snapshot: d.root}, gitDiff: diff}
			a.comparison = c
			a.openDifference(&diff.hunks[0])
		}
	})
}
func (a *app) openDifference(h *gitHunk) {
	a.gotoPosition(h.line+1, 1)
	a.toggleHunk(h)
}
func (a *app) stepDifference(reverse bool) {
	g := &a.changes
	i := 0
	if g.open != nil {
		for j := range g.hunks {
			if &g.hunks[j] == g.open {
				i = j
				break
			}
		}
		if reverse {
			i--
		} else {
			i++
		}
	} else {
		row := a.doc().root.prefix(a.doc().main().Head).lines
		i = sort.Search(len(g.hunks), func(j int) bool { return g.hunks[j].line > row })
		if reverse {
			i--
		}
	}
	a.openDifference(&g.hunks[(i+len(g.hunks))%len(g.hunks)])
}

var errPreviewLarge = errors.New("Comparison exceeds preview limit")

type limitedBuffer struct{ buf *bytes.Buffer }

func (b limitedBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > maxDiffBytes {
		return 0, errPreviewLarge
	}
	return b.buf.Write(p)
}
func readBounded(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxDiffBytes+1))
	if len(b) > maxDiffBytes {
		return nil, errPreviewLarge
	}
	return b, err
}
func treeBytes(ctx context.Context, t *tree) ([]byte, error) {
	if t.len() > maxDiffBytes {
		return nil, errPreviewLarge
	}
	b := make([]byte, t.len())
	for i := 0; i < len(b); i += 128 << 10 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if err := readWindow(t, i, b[i:min(len(b), i+128<<10)]); err != nil {
			return nil, err
		}
	}
	return b, nil
}

func compareText(ctx context.Context, ref []byte, current *tree) (gitDiff, error) {
	g, err := compareLines(ctx, ref, current)
	if err == nil && len(g.hunks) > 0 && len(ref) > 0 {
		g.before = leaf(region(inserted(ref), 0, len(ref)))
	}
	return g, err
}

// Patience diff uses unique lines as anchors. Trim common ends first and
// match short repeated runs directly. Bound recursion and retained metadata
// for adversarial input such as a file containing millions of blank lines.
func compareLines(ctx context.Context, ref []byte, current *tree) (gitDiff, error) {
	var g gitDiff
	now, err := treeBytes(ctx, current)
	if err != nil {
		return g, err
	}
	if bytes.IndexByte(ref, 0) >= 0 {
		return g, errors.New("Choose a text file")
	}
	if bytes.Equal(ref, now) {
		return g, nil
	}
	lines := func(b []byte) []string {
		if len(b) == 0 {
			return nil
		}
		s := strings.SplitAfter(string(b), "\n")
		if s[len(s)-1] == "" {
			s = s[:len(s)-1]
		}
		return s
	}
	if bytes.Count(ref, []byte{'\n'})+bytes.Count(now, []byte{'\n'}) > 2*maxDiffHunks {
		return g, errPreviewLarge
	}
	old, next := lines(ref), lines(now)
	type anchor struct{ x, y int }
	var walk func(int, int, int, int, int)
	walk = func(x, xe, y, ye, depth int) {
		if ctx.Err() != nil {
			return
		}
		for x < xe && y < ye && old[x] == next[y] {
			x++
			y++
		}
		for x < xe && y < ye && old[xe-1] == next[ye-1] {
			xe--
			ye--
		}
		if x == xe && y == ye {
			return
		}
		if x < xe && y < ye && depth < 32 {
			var chain []anchor
			if (xe - x) <= 4096/(ye-y) {
				best := 0
				var match anchor
				for i := x; i < xe; i++ {
					for j := y; j < ye; j++ {
						if old[i] != next[j] {
							continue
						}
						n := 1
						for i+n < xe && j+n < ye && old[i+n] == next[j+n] {
							n++
						}
						if n > best {
							best = n
							match = anchor{i, j}
						}
					}
				}
				if best > 0 {
					chain = append(chain, match)
				}
			} else {
				// Longest increasing subsequence of unique matching lines.
				index := make(map[string]int, xe-x)
				for i := x; i < xe; i++ {
					if _, ok := index[old[i]]; ok {
						index[old[i]] = -1
					} else {
						index[old[i]] = i
					}
				}
				var pairs []anchor
				for j := y; j < ye; j++ {
					if i, ok := index[next[j]]; ok && i >= 0 {
						pairs = append(pairs, anchor{i, j})
					}
				}
				var tails []int
				prev := make([]int, len(pairs))
				for i, p := range pairs {
					k := sort.Search(len(tails), func(k int) bool { return pairs[tails[k]].x >= p.x })
					prev[i] = -1
					if k > 0 {
						prev[i] = tails[k-1]
					}
					if k == len(tails) {
						tails = append(tails, i)
					} else {
						tails[k] = i
					}
				}
				if len(tails) > 0 {
					chain = make([]anchor, len(tails))
					i := tails[len(tails)-1]
					for k := len(chain) - 1; k >= 0; k-- {
						chain[k] = pairs[i]
						i = prev[i]
					}
				}
			}
			if len(chain) > 0 {
				for _, p := range chain {
					walk(x, p.x, y, p.y, depth+1)
					x, y = p.x+1, p.y+1
				}
				walk(x, xe, y, ye, depth+1)
				return
			}
		}
		g.hunks = append(g.hunks, gitHunk{line: y, added: ye - y, old: x, removed: xe - x, offset: x})
	}
	walk(0, len(old), 0, len(next), 0)
	if ctx.Err() != nil {
		return gitDiff{}, ctx.Err()
	}
	return g, nil
}
