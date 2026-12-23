package main

import "bytes"

// Keep a typedef open across a struct body, ignoring the field names.
type cTypedef struct {
	active bool
	depth  int
}

// Skip expression statements, calls and assignments before lexing. The
// caller handles block comments and raw strings even on skipped lines.
func cDeclarationLine(row []byte) bool {
	if !ident(row[0]) {
		return false
	}
	n := jsIdent(row)
	switch string(row[:n]) {
	case "if", "switch", "for", "while", "return", "break", "continue", "delete", "throw", "case", "goto":
		return false
	}
	rest := row[n:]
	rest = rest[skipSpace(rest):]
	if len(rest) == 0 {
		return false
	}
	switch rest[0] {
	case '*', '&', '<', ':':
		return true
	case '(':
		return cFunctionPointer(rest) != nil
	}
	return ident(rest[0])
}

func (names *draftNames) cLine(s *lexState, kind syntaxKind, row []byte, decl *cTypedef) {
	row = row[skipSpace(row):]
	if len(row) == 0 {
		return
	}
	if !decl.active && !s.mayChange(kind, row) && !cDeclarationLine(row) {
		return
	}
	using, afterType := false, false
	s.want = 0
	for len(row) > 0 {
		want := s.want
		n, color := s.next(&themes[0], row, kind, false)
		word, tail := row[:n], row
		row = row[n:]
		if color == themes[0].muted || space(word[0]) {
			continue
		}
		// A named function with a return type can be passed by reference.
		// Disambiguate capitalized functions from C++ constructors.
		if afterType && color == themes[0].function && word[0] >= 'A' && word[0] <= 'Z' {
			names.add(word, wordFunction)
		}
		afterType = ident(word[0]) && color == themes[0].teal
		if color == themes[0].green {
			continue
		}
		if word[0] == ';' {
			using = false
		}
		if decl.active {
			switch word[0] {
			case '{':
				decl.depth++
			case '}':
				if decl.depth > 0 {
					decl.depth--
				}
			case ';':
				if decl.depth == 0 {
					decl.active = false
				}
			case '(':
				if name := cFunctionPointer(tail); decl.depth == 0 && name != nil {
					names.add(name, wordType)
					decl.active = false
				}
			}
		}
		if !ident(word[0]) {
			continue
		}
		if string(word) == "using" {
			using = true
		}
		if string(word) == "typedef" {
			decl.active = true
			continue
		}
		rest := row[skipSpace(row):]
		if decl.active && decl.depth == 0 && len(rest) > 0 && (rest[0] == ';' || rest[0] == '[' || rest[0] == ',') {
			names.add(word, wordType)
		}
		if using && want == cScope && cppLibraryType(word) {
			names.add(word, wordType)
		}
		if s.want == cType && (*names)[string(word)] != wordFunction {
			// A local can shadow an alias, as in "struct stat stat".
			after := bytes.TrimLeft(rest, "*& \t")
			if bytes.Equal(word, after[:jsIdent(after)]) {
				delete(*names, string(word))
			} else {
				names.add(word, wordType)
			}
		}
	}
}

// Member access can name a different symbol from the one in the draft.
func (names draftNames) cColor(p *palette, word, tail []byte, color ink, kind syntaxKind) ink {
	switch names[string(word)] {
	case wordType:
		if color == p.fg || color == p.function {
			return p.teal
		}
	case wordFunction:
		if color == p.teal {
			if cCall(tail, kind) {
				return p.function
			}
			return p.fg
		}
	}
	return color
}
