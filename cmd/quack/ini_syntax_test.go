package main

import (
	"context"
	"strings"
	"testing"
)

func TestINIHighlighting(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "server.ini", `  ; settings
  [server] ; section
  host = "localhost"
port = 8080  ; local only
enabled = true
accent = #ffcc00
help = https://example.org/?x=1#intro
alias: 'x ; y # z' # note
text = "a \"#b\" ; c"
empty =
rate = -1.5e+2
cache.max-size = OFF
list = a;b;c;
version = 1.2.3
path = C:\Users\me
command = --message="keep # this" ; tail
title = Always on
  # done`, map[string]ink{
		"; settings": p.muted, "[server]": p.blue, "; section": p.muted,
		"host": p.teal, `"localhost"`: p.green, "port": p.teal, "=": p.dim, "8080": p.gold,
		"; local only": p.muted, "true": p.gold, "#ffcc00": p.fg, "https://example.org/?x=1#intro": p.fg,
		"alias": p.teal, "'x ; y # z'": p.green, "# note": p.muted, `"a \"#b\" ; c"`: p.green,
		"empty": p.teal, "-1.5e+2": p.gold, "cache.max-size": p.teal, "OFF": p.gold,
		"a;b;c;": p.fg, "1.2.3": p.fg, `C:\Users\me`: p.fg, "# done": p.muted,
		`"keep # this"`: p.green, "; tail": p.muted, "Always": p.fg,
	})
	checkTokens(t, "other.conf", " [unfinished\nnext: \"unfinished\n  café = yes\r\n", map[string]ink{
		"[unfinished": p.blue, "next": p.teal, ":": p.dim, "\"unfinished": p.green, "café": p.teal, "yes": p.gold,
	})
	checkTokens(t, "example.cfg", "state = Always on\ntext = 1 minute", map[string]ink{"on": p.fg, "1": p.fg})
}

func TestINIFormats(t *testing.T) {
	p := &themes[0]
	checkTokens(t, ".gitconfig", `[remote "up]stream"] # fetch
	url = "https://example.org/#path";literal
	mirror
	enabled = yes#active`, map[string]ink{
		`[remote "up]stream"]`: p.blue, "# fetch": p.muted, "url": p.teal, `"https://example.org/#path"`: p.green,
		";literal": p.muted, "mirror": p.teal, "yes": p.gold, "#active": p.muted,
	})
	checkTokens(t, ".editorconfig", "root = true\n[lib/[ab]*.go]\nindent_size = 4\nname = Quack # local ; literal\n ; comment", map[string]ink{
		"root": p.teal, "true": p.gold, "[lib/[ab]*.go]": p.blue, "indent_size": p.teal,
		"4": p.gold, "#": p.fg, "local": p.fg, ";": p.fg, "literal": p.fg, "; comment": p.muted,
	})
	checkTokens(t, "quack.desktop", "[Desktop Entry]\n# launcher\nName[de] = Quack\nKeywords=quack;code;editor;\nTerminal=false\n; plain", map[string]ink{
		"[Desktop Entry]": p.blue, "# launcher": p.muted, "Name[de]": p.teal,
		"quack;code;editor;": p.fg, "false": p.gold, "plain": p.fg,
	})
	checkTokens(t, "worker.service.d/local.conf", "[Service]\n ; disabled\nDescription=Worker #1 ; live\nExecStart=/bin/app --port=123", map[string]ink{
		"[Service]": p.blue, "; disabled": p.muted, "Description": p.teal, "#1": p.fg, "live": p.fg,
		"ExecStart": p.teal, "--port=123": p.fg,
	})
}

func TestINIFencesAndAssociations(t *testing.T) {
	p := &themes[0]
	checkTokens(t, "example.md", "~~~INI\n[server]\nport=80 ; local\n~~~\n~~~gitconfig\nx=1#flag\n~~~\n# End", map[string]ink{
		"[server]": p.blue, "port": p.teal, "80": p.gold, "; local": p.muted, "#flag": p.muted, "# End": p.blue,
	})
	d := &document{}
	d.setAssociations(&fileAssociations{".conf": plainCode})
	if k, _ := d.languageFor("other.conf"); k != plainCode {
		t.Fatal("ignored explicit association")
	}
	d.setAssociations(nil)
	if k, _ := d.languageFor("other.conf"); k != iniCode {
		t.Fatal("did not restore INI")
	}
}

func TestINIDirectUnitOverride(t *testing.T) {
	a := scrollApp()
	a.current().Name = "local.conf"
	d := a.doc()
	d.path = "system/worker.service.d/local.conf"
	if k, label := d.languageFor(a.activeName()); k != systemdCode || label != "systemd" || a.mapKey(d).kind != systemdCode {
		t.Fatal("opening an override directly lost its unit directory", k, label)
	}
	if k, _ := d.languageFor("other/local.conf"); k != iniCode {
		t.Fatal("override rules leaked to a different directory")
	}
}

func TestINIWrappedMinimap(t *testing.T) {
	text := "message = \"" + strings.Repeat("word ", 14) + "end\""
	a := wrappedMapApp("server.ini", text)
	k := a.mapKey(a.doc())
	job := k.wrap.mapLayout()
	pixels := k.rasterWrapped(context.Background(), job, 0, mapRows, nil)
	if len(pixels) < 2*mapStride {
		t.Fatal("expected a wrapped value")
	}
	row := pixels[mapStride:]
	start := job.segment(1, 0).indent * 4
	if row[start] != byte(a.green>>16) || row[start+1] != byte(a.green>>8) || row[start+2] != byte(a.green) {
		t.Fatal("wrapped value lost its string color")
	}
}
