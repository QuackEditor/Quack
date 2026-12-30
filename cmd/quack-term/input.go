package main

import (
	tb "github.com/QuackEditor/Quack/internal/termbridge"
	te "github.com/ricochet1k/termemu"
	"strconv"
	"strings"
	"unicode/utf8"
)

var special = map[string]te.KeyCode{
	"Return": te.KeyEnter, "Enter": te.KeyEnter, "Escape": te.KeyEscape, "Backspace": te.KeyBackspace,
	"Tab": te.KeyTab, "Up": te.KeyUp, "Down": te.KeyDown, "Left": te.KeyLeft, "Right": te.KeyRight,
	"Home": te.KeyHome, "End": te.KeyEnd, "PageUp": te.KeyPageUp, "PageDown": te.KeyPageDown, "Insert": te.KeyInsert, "Delete": te.KeyDelete,
	"Keypad Enter": te.KeyKPEnter, "Keypad +": te.KeyKPAdd, "Keypad -": te.KeyKPSubtract, "Keypad *": te.KeyKPMultiply, "Keypad /": te.KeyKPDivide, "Keypad .": te.KeyKPDecimal,
}

func keyCode(s string) te.KeyCode {
	if code := special[s]; code != 0 {
		return code
	}
	if strings.HasPrefix(s, "F") {
		if n, err := strconv.Atoi(s[1:]); err == nil && n > 0 && n <= 24 {
			return te.KeyF1 + te.KeyCode(n-1)
		}
	}
	if digit, ok := strings.CutPrefix(s, "Keypad "); ok && len(digit) == 1 && digit[0] >= '0' && digit[0] <= '9' {
		return te.KeyKP0 + te.KeyCode(digit[0]-'0')
	}
	return 0
}
func (t *emulator) input(q tb.Request) {
	var mod te.KeyMod
	var mouse te.MouseFlag
	if q.Ctrl {
		mod |= te.ModCtrl
		mouse |= te.MControl
	}
	if q.Shift {
		mod |= te.ModShift
		mouse |= te.MShift
	}
	if q.Alt {
		mod |= te.ModAlt
		mouse |= te.MMeta
	}
	switch q.Op {
	case "open":
		// A replacement editor has no cached rows.
		t.previous = nil
	case "text":
		for _, r := range q.Text {
			t.SendKey(te.KeyEvent{Rune: r})
		}
	case "paste":
		s := strings.ReplaceAll(q.Text, "\r\n", "\n")
		if t.GetViewFlag(te.VFBracketedPaste) {
			s = "\x1b[200~" + strings.ReplaceAll(s, "\x1b", "") + "\x1b[201~"
		} else {
			s = strings.ReplaceAll(s, "\n", "\r")
		}
		t.Write([]byte(s))
	case "key":
		code := keyCode(q.Text)
		if code != 0 {
			t.SendKey(te.KeyEvent{Code: code, Mod: mod})
			return
		}
		if q.Text == "Space" {
			q.Text = " "
		}
		if utf8.RuneCountInString(q.Text) == 1 {
			r, _ := utf8.DecodeRuneInString(strings.ToLower(q.Text))
			t.SendKey(te.KeyEvent{Rune: r, Mod: mod})
		}
	case "view":
		if q.Offset > 0 {
			q.Offset += t.borrowed
		}
		t.history.setOffset(q.Offset)
	case "copy":
		t.copySelection(q)
	case "press", "motion", "wheel", "release":
		btn := te.MouseBtn(q.Button - 1)
		if q.Op == "motion" {
			mouse |= te.MMotion
		}
		if q.Op == "wheel" {
			mouse |= te.MWheel
			btn = te.MouseBtn(q.Button - 4)
		}
		t.SendMouseRaw(btn, q.Op != "release", mouse, q.X+1, q.Y+1)
	}
}
