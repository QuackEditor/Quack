package main

import "bytes"

// Seeing only the end of a docstring would turn the following code into
// string text. A delimiter followed immediately by a word opens a string,
// so common docstrings like """Return ... need no extra lookback.
func pythonLongString(b []byte) bool {
	_, b, _ = bytes.Cut(b, []byte{'\n'})
	i := bytes.Index(b, []byte(`"""`))
	if j := bytes.Index(b, []byte("'''")); i < 0 || j >= 0 && j < i {
		i = j
	}
	return i >= 0 && (i+3 == len(b) || !ident(b[i+3]))
}

// Keep the outer quote separate from ordinary strings inside a field.
// Parentheses, brackets and dictionary braces can all contain colons.
type pythonString struct {
	quote, flags, depth byte
}

const (
	pyTriple byte = 1 << iota
	pyField
	pyFormat
	pyWidth
)

func (f *pythonString) begin(b []byte, at int) int {
	f.quote = b[at]
	at++
	if at+1 < len(b) && b[at] == f.quote && b[at+1] == f.quote {
		f.flags = pyTriple
		at += 2
	}
	return f.text(b, at)
}

func (f *pythonString) text(b []byte, at int) int {
	for at < len(b) {
		switch b[at] {
		case '\\':
			if at+1 < len(b) && (b[at+1] == f.quote || b[at+1] == '\\') {
				at++
			}
		case '{', '}':
			if f.flags&pyFormat == 0 && at+1 < len(b) && b[at+1] == b[at] {
				at += 2
				continue
			}
			if b[at] == '{' || f.flags&pyFormat != 0 {
				return at
			}
		case f.quote:
			if f.flags&pyTriple == 0 {
				*f = pythonString{}
				return at + 1
			}
			if at+2 < len(b) && b[at+1] == f.quote && b[at+2] == f.quote {
				*f = pythonString{}
				return at + 3
			}
		}
		at++
	}
	return at
}

// A zero length leaves the next token to the normal Python lexer.
func (f *pythonString) next(p *palette, b []byte) (int, ink) {
	if f.flags&pyField == 0 {
		if n := f.text(b, 0); n != 0 {
			return n, p.green
		}
		if b[0] == '{' {
			if f.flags&pyFormat != 0 {
				f.flags |= pyWidth
			}
			f.flags |= pyField
		} else {
			f.flags &^= pyFormat
		}
		return 1, p.dim
	}
	switch b[0] {
	case '(', '[', '{':
		if f.depth < 255 {
			f.depth++
		}
	case ')', ']', '}':
		if f.depth > 0 {
			f.depth--
		} else if b[0] == '}' {
			f.flags &^= pyField | pyWidth
			return 1, p.dim
		}
	case ':', '!':
		if f.depth == 0 && f.flags&pyWidth == 0 && (b[0] == ':' || len(b) > 1 && b[1] != '=') {
			f.flags = f.flags&^pyField | pyFormat
			return f.text(b, 1), p.green
		}
	}
	return 0, 0
}
