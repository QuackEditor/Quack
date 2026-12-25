package main

import (
	"strings"
	"time"
	"unicode/utf8"
)

type input struct {
	multiline  bool
	text       string
	at, anchor int
	scroll     position
	undo, redo []inputState
	lastType   time.Time
}

type inputState struct {
	text       string
	at, anchor int
}

func (i *input) set(s string) { *i = input{text: s, at: len(s)} }
func (i *input) selectAll() {
	i.anchor, i.at = 0, len(i.text)
	i.lastType = time.Time{}
}

func (i *input) len() int { return len(i.text) }

// Conflict results keep the file's line endings. Never stop inside a CRLF.
func (i *input) prev(at int) int {
	if strings.HasSuffix(i.text[:at], "\r\n") {
		return at - 2
	}
	return at - previousUnit(i.text[:at])
}
func (i *input) next(at int) int {
	if strings.HasPrefix(i.text[at:], "\r\n") {
		return at + 2
	}
	return at + nextUnit(i.text[at:])
}
func (i *input) kind(at int) int {
	r, _ := utf8.DecodeRuneInString(i.text[at:])
	return wordKind(r)
}

func (i *input) push(stack *[]inputState) {
	// Bound short-lived histories, including fields that receive large pastes.
	s := *stack
	keep, bytes := len(s), len(i.text)
	for keep > 0 && len(s)-keep < 99 {
		bytes += len(s[keep-1].text)
		if bytes > 1<<20 {
			break
		}
		keep--
	}
	if keep > 0 {
		n := copy(s, s[keep:])
		clear(s[n:])
		s = s[:n]
	}
	*stack = append(s, inputState{i.text, i.at, i.anchor})
}

func (i *input) history(redo bool) {
	i.lastType = time.Time{}
	from, to := &i.undo, &i.redo
	if redo {
		from, to = to, from
	}
	if n := len(*from); n > 0 {
		i.push(to)
		state := (*from)[n-1]
		(*from)[n-1] = inputState{}
		*from = (*from)[:n-1]
		i.text, i.at, i.anchor = state.text, state.at, state.anchor
	}
}

var multiLine = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\x00", "")
var singleLine = strings.NewReplacer("\n", "", "\r", "", "\x00", "")

func (i *input) insert(s string) {
	i.replace(min(i.at, i.anchor), max(i.at, i.anchor), s, true)
}

func (i *input) replace(a, b int, s string, typing bool) {
	if s != "" {
		if i.multiline {
			s = multiLine.Replace(s)
			if n := strings.IndexByte(i.text, '\n'); n > 0 && i.text[n-1] == '\r' {
				s = strings.ReplaceAll(s, "\n", "\r\n")
			}
		} else {
			s = singleLine.Replace(s)
		}
		if s == "" {
			return
		}
	}
	i.splice(a, b, s, typing)
}

// splice keeps the line endings of text that comes from the file itself.
func (i *input) splice(a, b int, s string, typing bool) {
	if a == b && s == "" {
		return
	}
	if !debounceUndo(&i.lastType, typing) || i.anchor != i.at {
		i.push(&i.undo)
	}
	i.redo = nil
	i.text = i.text[:a] + s + i.text[b:]
	i.at = a + len(s)
	i.anchor = i.at
}

func (i *input) key(e event) {
	a, b := min(i.at, i.anchor), max(i.at, i.anchor)
	if e.ctrl {
		switch e.key {
		case "A":
			i.selectAll()
		case "Z", "Y":
			i.history(e.shift || e.key == "Y")
		case "V":
			if s := clipboard(); s != "" {
				i.replace(a, b, s, false)
			}
		case "X", "C":
			i.lastType = time.Time{}
			if a != b {
				copyText(i.text[a:b])
				if e.key == "X" {
					i.replace(a, b, "", false)
				}
			}
		}
	}
	switch e.key {
	case "Left":
		if e.ctrl {
			i.at = wordLeft(i, i.at)
		} else if a != b && !e.shift {
			i.at = a
		} else {
			i.at = i.prev(i.at)
		}
	case "Right":
		if e.ctrl {
			i.at = wordRight(i, i.at)
		} else if a != b && !e.shift {
			i.at = b
		} else {
			i.at = i.next(i.at)
		}
	case "Home":
		i.at = 0
	case "End":
		i.at = len(i.text)
	case "Backspace", "Delete":
		if a == b {
			if e.key == "Backspace" {
				if e.ctrl {
					a = runStart(i, i.prev(a), 0)
				} else {
					a = i.prev(a)
				}
			} else if e.ctrl {
				b = runEnd(i, b, i.len())
			} else {
				b = i.next(b)
			}
		}
		i.replace(a, b, "", true)
		return
	default:
		return
	}
	i.lastType = time.Time{}
	if !e.shift {
		i.anchor = i.at
	}
}

// Click coordinates are relative to the same padded text box used to draw.
func (a *app) clickInput(f *input, r box, e event) {
	f.lastType = time.Time{}
	if e.clicks >= 3 {
		f.selectAll()
		return
	}
	a.drag, a.grab = "input", r.x+1
	a.dragUnit = dragChars
	if e.clicks == 2 {
		a.dragUnit = dragWords
	}
	a.dragStart = a.inputHit(f, e.x-a.grab)
	f.at = a.dragStart.Head
	if !e.shift || a.dragUnit == dragWords {
		f.anchor = a.dragStart.Anchor
	}
}
