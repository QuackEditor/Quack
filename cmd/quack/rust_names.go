package main

import (
	"bytes"
	"maps"
)

// Only exceptions to Rust naming conventions need a lookup. Scan a bounded
// draft prefix once per revision. Reuse an unchanged table for cached rows.
type rustNames map[string]wordClass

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

func rustDeclarations(root *tree, previous *rustNames) *rustNames {
	var names *rustNames
	var state lexState
	scan := func(row []byte) {
		if len(row) > syntaxLineLimit || !state.mayChange(rustCode, row) && !rustItemLine(row) {
			return
		}
		state.want = 0
		for len(row) > 0 {
			want := state.want
			n, _ := state.next(&themes[0], row, rustCode, false)
			if (want == wordFunction || want == wordType) && ident(row[0]) && n <= 128 {
				upper := row[0] >= 'A' && row[0] <= 'Z'
				if want == wordType && !upper || want == wordFunction && upper {
					if names == nil {
						names = &rustNames{}
					}
					(*names)[string(row[:n])] = want
				}
			}
			row = row[n:]
		}
	}
	// Borrow source pages even in an edited draft. Only copy a line if
	// it straddles a page or a piece, with one extra byte to flag overflow.
	const limit = 64 << 10
	var buf [syntaxLineLimit + 1]byte
	pending := buf[:0]
	root.walk(0, min(root.len(), limit), func(s *source, i, j int) bool {
		for i < j {
			end := min(j, (i/pageSize+1)*pageSize)
			src := s.slice(i, end)
			i = end
			for len(src) > 0 {
				row, rest, complete := bytes.Cut(src, []byte{'\n'})
				src = rest
				if !complete || len(pending) > 0 {
					pending = append(pending, row[:min(len(row), cap(pending)-len(pending))]...)
					if !complete {
						break
					}
					row, pending = pending, buf[:0]
				}
				scan(row)
				if names != nil && len(*names) >= 256 {
					return false
				}
			}
		}
		return true
	})
	if len(pending) > 0 && root.len() <= limit {
		scan(pending)
	}
	if names != nil && previous != nil && maps.Equal(*previous, *names) {
		return previous
	}
	return names
}

func (names rustNames) refine(p *palette, word, tail []byte, color ink, want wordClass) ink {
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
