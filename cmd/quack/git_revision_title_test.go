package main

import "testing"

func TestHashColor(t *testing.T) {
	a := keyApp(t, regularMode, "")
	prepareStatusPainter(a)
	if got := a.hashColor("abc1234"); got != a.blue {
		t.Fatal("without history", got)
	}
	a.history = &gitHistory{selected: 1, rows: []historyCommit{{id: "0000000aa"}, {id: "abc1234aa", lane: 1}, {id: "def5678aa", lane: 2}}}
	for hash, want := range map[string]ink{"abc1234": a.laneColor(1), "def5678": a.laneColor(2), "9999999": a.blue} {
		if got := a.hashColor(hash); got != want {
			t.Error(hash, got, want)
		}
	}
	if !shortHash("e99fd38") || shortHash("Staged") || shortHash("Current") {
		t.Error("hash detection")
	}
}

func TestHashColorFromPanel(t *testing.T) {
	a := keyApp(t, regularMode, "")
	prepareStatusPainter(a)
	a.graph = &gitHistory{selected: 1, rows: []historyCommit{{id: "0000000aa"}, {id: "abc1234aa", lane: 1}, {id: "def5678aa", lane: 2}}}
	v := &commitInspector{}
	v.id = "abc1234aa"
	a.history = &gitHistory{fromPanel: true, inspect: v}
	// Arrow keys in the panel move the selection, not the open commit.
	for _, a.graph.selected = range []int{-1, 0, 1, 2} {
		for hash, want := range map[string]ink{v.id: a.laneColor(1), "def5678": a.laneColor(2), "9999999": a.blue} {
			if got := a.hashColor(hash); got != want {
				t.Error(a.graph.selected, hash, got, want)
			}
		}
	}
	a.graph = nil // folded
	if got := a.hashColor(v.id); got != a.blue {
		t.Error("without a graph", got)
	}
}
