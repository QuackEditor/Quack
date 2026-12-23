package main

import (
	"bytes"
	"maps"
)

// A bounded prefix supplies declaration hints even when the first visible
// row is far from the declaration. Keep the table immutable for cached rows.
type draftNames map[string]wordClass

func (names *draftNames) add(word []byte, class wordClass) {
	if len(word) == 0 || len(word) > 128 || (*names)[string(word)] == class {
		return
	}
	if *names == nil {
		*names = make(draftNames)
	}
	(*names)[string(word)] = class
}

func declarations(root *tree, kind syntaxKind, previous *draftNames) *draftNames {
	var names draftNames
	var state lexState
	var decl cTypedef
	scan := func(row []byte) {
		if len(row) > syntaxLineLimit {
			return
		}
		switch kind {
		case rustCode:
			names.rustLine(&state, row)
		case pythonCode:
			names.pythonLine(&state, row)
		default:
			names.cLine(&state, kind, row, &decl)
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
				if len(names) >= 256 {
					return false
				}
			}
		}
		return true
	})
	if len(pending) > 0 && root.len() <= limit {
		scan(pending)
	}
	if len(names) == 0 {
		return nil
	}
	if previous != nil && maps.Equal(*previous, names) {
		return previous
	}
	table := names
	return &table
}
