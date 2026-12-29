package main

import (
	"strings"
	"testing"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

const counterExtension = `{"id":"test.ext","name":"Test","version":"1.0.0","api":10,"main":"src/main.ts",
 "commands":{"run":{"title":"Running"},"approve":{"title":"Waiting"},"read":{"title":"Unread"}},
 "statusBar":{
   "running":{"icon":"clock","command":"run","priority":1,"order":1},
   "approvals":{"icon":"warning","command":"approve","priority":3,"order":2},
   "unread":{"icon":"check","command":"read","priority":2,"order":3}
 }}`

func TestStatusItemManifest(t *testing.T) {
	for _, bad := range []string{
		strings.Replace(counterExtension, `"api":10`, `"api":9`, 1),
		strings.Replace(counterExtension, "clock", "bogus", 1),
		strings.Replace(counterExtension, `"command":"approve"`, `"command":"undeclared"`, 1),
		strings.Replace(counterExtension, `"icon":"clock"`, `"icon":"clock","process":"absent"`, 1),
		strings.Replace(counterExtension, `"icon":"clock"`, `"icon":"clock","persistent":true`, 1),
	} {
		if _, err := extbridge.ParseManifest([]byte(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestExtensionStatusCounters(t *testing.T) {
	a := manifestApp(t, counterExtension)
	prepareStatusPainter(a)
	a.allowTestExtension()
	c := connectExtension(a)
	counts := extbridge.StatusCounts{"running": 2, "approvals": 1, "unread": 3}
	if m := askQuack(t, a, c, "ui.setStatusCounts", counts); m.Error != nil {
		t.Fatal(m.Error)
	}
	for _, test := range []struct {
		width int
		want  string
	}{{1200, "read approve run"}, {700, "read approve run"}, {500, "read approve"}, {460, "approve"}, {320, ""}} {
		a.w = test.width
		a.drawStatus()
		var got []string
		for _, v := range a.status.extensions {
			if v.w == 0 {
				continue
			}
			if v.x < 0 || v.x+v.w > a.status.language.x || v.tip == "" {
				t.Fatalf("bad bounds or tooltip %+v", v)
			}
			got = append(got, v.command)
		}
		if strings.Join(got, " ") != test.want {
			t.Fatalf("at %d: %v, want %s", test.width, got, test.want)
		}
	}
	a.w = 1200
	a.drawStatus()
	for _, v := range a.status.extensions[:3] {
		a.mouse(event{kind: evDown, button: 1, x: v.x + 3, y: v.y + 5, clicks: 1})
		q := answerQuack(t, a, c, extbridge.RunCommand, nil)
		if q.Command != v.command {
			t.Errorf("clicked %s, ran %s", v.command, q.Command)
		}
	}
	if err := a.setStatusCounts("test.ext", extbridge.StatusCounts{"missing": 1}); err == nil {
		t.Fatal("undeclared counter")
	}
	if err := a.setStatusCounts("test.ext", extbridge.StatusCounts{"running": -1}); err == nil {
		t.Fatal("negative count")
	}
	must(t, a.setStatusCounts("test.ext", extbridge.StatusCounts{"running": 0}))
	if len(a.extensions.counters) != 0 {
		t.Fatal("zero counters still displayed")
	}
}
