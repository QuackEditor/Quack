package main

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProjectRegexp(t *testing.T) {
	root, url := sshFixture(t)
	s := sshOpen(t, url)
	const body = "foo foobar\r\nÉfoo user_12\nif x {\n\\x{41}\nfoo"
	must(t, os.WriteFile(filepath.Join(root, "disk"), []byte(body), 0600))
	for _, tc := range []struct {
		query string
		o     matchOptions
		want  []string
	}{
		{`fo+`, matchOptions{}, []string{"foo", "foo", "foo", "foo"}},
		{`^foo`, matchOptions{}, []string{"foo", "foo"}},
		{`bar$`, matchOptions{}, []string{"bar"}},
		{`\Afoo\z`, matchOptions{}, []string{"foo"}},
		{`foo|foobar`, matchOptions{WholeWord: true}, []string{"foo", "foobar", "foo"}},
		{`FOO`, matchOptions{IgnoreCase: true, WholeWord: true}, []string{"foo", "foo"}},
		{`user_\d+`, matchOptions{}, []string{"user_12"}},
		{`\bfoo`, matchOptions{}, []string{"foo", "foo", "foo", "foo"}},
		{`x {`, matchOptions{}, []string{"x {"}},
		{`\Q\x{41}\E`, matchOptions{}, []string{`\x{41}`}},
		{`z*`, matchOptions{}, nil},
		{`[^\x{0}-\x{7f}]`, matchOptions{}, []string{"É"}},
		{`x\s+\{\s`, matchOptions{}, nil},
	} {
		tc.o.Regexp = true
		m := tc.o.compile(tc.query)
		for _, source := range []string{"disk", "draft", "ssh"} {
			dirty, remote := map[string]*tree{}, (*sshProject)(nil)
			switch source {
			case "draft":
				dirty["disk"] = tiny(body)
			case "ssh":
				remote = s.remote
			}
			out := make(chan result, 100)
			searchProject(context.Background(), root, tc.query, dirty, out, remote, tc.o)
			var got []string
			for v := range out {
				if v.problem != "" {
					t.Errorf("%s %q: %s", source, tc.query, v.problem)
					continue
				}
				hit := body[v.pos : v.pos+v.length]
				got = append(got, hit)
				if _, shown, _ := v.excerptParts(); shown != hit {
					t.Errorf("%s %q: preview highlights %q, not %q", source, tc.query, shown, hit)
				}
				if want := strings.Count(body[:v.pos], "\n") + 1; v.line != want {
					t.Errorf("%s %q: line %d, want %d", source, tc.query, v.line, want)
				}
				if !m.matches(tiny(body), v.selection(tc.query)) {
					t.Errorf("%s %q: jump to %q looks stale", source, tc.query, hit)
				}
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("%s %q: got %q, want %q", source, tc.query, got, tc.want)
			}
		}
	}
	out := make(chan result, 10)
	searchProject(context.Background(), root, "foo(", nil, out, nil, matchOptions{Regexp: true})
	if v := <-out; !strings.HasPrefix(v.problem, "Invalid regular expression: missing closing )") {
		t.Error(v.problem)
	}
}

func TestRegexpAcrossReads(t *testing.T) {
	src := strings.Repeat("x", 200<<10) + "ab12\nab3\n" + strings.Repeat("y\n", 100<<10) + "ab4"
	m := matchOptions{Regexp: true}.compile(`ab\d+`)
	line := 1
	var got []string
	must(t, m.scanLines(context.Background(), tiny(src), &line, func(pos int, row []byte, lo, hi int) bool {
		got = append(got, src[pos:pos+hi-lo])
		return true
	}))
	if !slices.Equal(got, []string{"ab12", "ab3", "ab4"}) || line != 3+100<<10 {
		t.Fatal(got, line)
	}
}

func TestSearchFilterButtons(t *testing.T) {
	a := previewApp(t)
	a.h = 600
	a.search.set("hel+o")
	a.focus = "search"
	for i, on := range []func() bool{
		func() bool { return a.options.IgnoreCase },
		func() bool { return a.options.WholeWord },
		func() bool { return a.options.Regexp },
	} {
		b := a.searchFilterButtons()[i]
		a.mouse(event{kind: evDown, button: 1, x: b.x + b.w/2, y: b.y + b.h/2})
		if !on() || a.focus != "search" {
			t.Fatal("button", i, a.options, a.focus)
		}
	}
	press(a, "R", alt)
	if a.options.Regexp {
		t.Fatal("Alt+R did not toggle")
	}
	a.options = matchOptions{Regexp: true}
	if !a.searchMatcher().matches(tiny("hello"), cursor{0, 5}) || a.textMatcher("hel+o").matches(tiny("hello"), cursor{0, 5}) {
		t.Fatal("Find should stay literal")
	}
}

func TestFindRegexReplacement(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "aa1\naa2\naa3"})
	a.open("a.go")
	a.prompt("replace")
	press(a, "R", alt)
	if !a.finder.regex || a.options.Regexp {
		t.Fatal("regex modes must be independent")
	}
	a.field.set(`aa(\d)\naa(\d)`)
	a.replacement.set(`$2\n$1`)
	a.find(true, true)
	if got := contents(a.doc().root); got != "2\n1\naa3" {
		t.Fatal(got)
	}
}

func TestProjectReplaceSelectionAndFilters(t *testing.T) {
	a := replaceApp(t, map[string]string{"a.go": "a1\nb2\na1\nb2", "other/a.go": "a1\nb2", "a_test.go": "a1\nb2", "skip.js": "a1\nb2"})
	a.open("a.go")
	a.options = matchOptions{Regexp: true, Globs: "*.go, !*_test.go"}
	a.search.set(`a(\d)\nb(\d)`)
	a.openProjectReplace()
	a.projectReplace.field.set(`$2\n$1`)
	a.scheduleSearch()
	settleWorld(t, a)
	if a.matchCount != 3 {
		t.Fatal(a.matchCount, a.searchInfo, a.results)
	}
	a.toggleReplacement(1)
	a.toggleReplacement(3)
	a.confirmProjectReplace()
	if a.picker == nil || !strings.Contains(a.picker.all[0].name, "1 match in 1 file") {
		t.Fatal("wrong selection", a.results)
	}
	press(a, "Return", 0)
	if got := projectText(t, a, "a.go"); got != "a1\nb2\n2\n1" || projectText(t, a, "other/a.go") != "a1\nb2" {
		t.Fatal(got)
	}
}
