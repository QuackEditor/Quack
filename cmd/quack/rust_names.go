package main

import "bytes"

// Quickly rule out ordinary statements. Let the lexer handle visibility,
// attributes, modifiers, comments and quoted examples on candidate lines.
func rustItemLine(row []byte) bool {
	row = row[skipSpace(row):]
	if len(row) == 0 {
		return false
	}
	switch string(row[:jsIdent(row)]) {
	case "fn", "type", "struct", "enum", "union", "trait", "impl", "mod",
		"pub", "unsafe", "async", "extern", "const", "default":
		return true
	}
	return row[0] == '#'
}

func (names *draftNames) rustLine(state *lexState, row []byte) {
	if !state.mayChange(rustCode, row) && !rustItemLine(row) {
		return
	}
	state.want = 0
	for len(row) > 0 {
		want := state.want
		n, _ := state.next(&themes[0], row, rustCode, false)
		if (want == wordFunction || want == wordType) && ident(row[0]) && n <= 128 {
			upper := row[0] >= 'A' && row[0] <= 'Z'
			if want == wordType && !upper || want == wordFunction && upper {
				names.add(row[:n], want)
			}
		}
		row = row[n:]
	}
}

func (names draftNames) rustColor(p *palette, word, tail []byte, color ink, want wordClass) ink {
	switch names[string(word)] {
	case wordFunction:
		if color == p.teal && want != wordType && want != rustType {
			if rustCall(tail) {
				return p.function
			}
			return p.fg
		}
	case wordType:
		if color == p.fg || color == p.function && want != wordFunction {
			rest := tail[skipSpace(tail):]
			if want == rustAnnotation || len(rest) > 0 && (rest[0] == '{' || rest[0] == '(' || bytes.HasPrefix(rest, []byte("::"))) {
				return p.teal
			}
		}
	}
	return color
}
