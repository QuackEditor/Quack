package main

import "bytes"

// Rust uses ::<...> for explicit arguments at a call site. A qualified
// function on its own (e.g. map(parse::<u32>)) is still a reference.
func rustCall(tail []byte) bool {
	tail = tail[skipSpace(tail):]
	if len(tail) < 2 || tail[0] != ':' || tail[1] != ':' {
		return len(tail) > 0 && tail[0] == '('
	}
	tail = tail[2:]
	tail = tail[skipSpace(tail):]
	if len(tail) == 0 || tail[0] != '<' {
		return false
	}
	// Bound lookahead in unfinished code. Arrays can contain semicolons
	// and function pointers can contain return arrows inside the arguments.
	depth := 0
	for i, c := range tail[:min(len(tail), syntaxLineLimit)] {
		switch c {
		case '<':
			depth++
		case '>':
			if i > 0 && tail[i-1] == '-' {
				continue
			}
			depth--
			if depth == 0 {
				tail = tail[i+1:]
				j := skipSpace(tail)
				return j < len(tail) && tail[j] == '('
			}
		}
	}
	return false
}

func (s *lexState) rustPunctuation(b []byte, want wordClass) int {
	switch b[0] {
	case '.':
		if len(b) > 1 && b[1] == '.' {
			return 2
		}
		s.want = rustMember
	case '-':
		if len(b) > 1 && b[1] == '>' {
			s.want = rustType
			return 2
		}
	case ':':
		if len(b) > 1 && b[1] == ':' {
			if want == rustType || want == rustAnnotation {
				s.want = want
			}
			return 2
		}
		s.want = rustAnnotation
	case '&', '*', '[':
		if want == rustType || want == rustAnnotation {
			s.want = want
		}
	}
	return 0
}

func (s *lexState) rustWord(p *palette, b []byte, want wordClass) (int, ink) {
	// Keep the raw identifier prefix inside rust-analyzer's token range.
	n := jsIdent(b)
	word := b[:n]
	raw := n == 1 && b[0] == 'r' && len(b) > 2 && b[1] == '#' && ident(b[2])
	if raw {
		n = 2 + jsIdent(b[2:])
		word = b[2:n]
	}
	switch want {
	case wordFunction:
		return n, p.function
	case wordType:
		return n, p.teal
	}
	tail := b[n:]
	if len(tail) > 0 && tail[0] == '!' && (len(tail) == 1 || tail[1] != '=') {
		if !raw && string(word) == "macro_rules" {
			s.want = wordFunction
			return n + 1, p.purple
		}
		return n + 1, p.function
	}

	var class wordClass
	if !raw {
		class = languages[rustCode].classify(word)
		// The weak keyword union is also a common variable and method.
		if string(word) == "union" {
			i := skipSpace(tail)
			next := tail[i : i+jsIdent(tail[i:])]
			if i == 0 || len(next) == 0 || languages[rustCode].classify(next) == wordKeyword {
				class = 0
			}
		}
	}
	switch class {
	case wordKeyword:
		switch string(word) {
		case "fn":
			s.want = wordFunction
		case "struct", "enum", "trait", "type", "union":
			s.want = wordType
		case "impl", "dyn", "as":
			s.want = rustType
		case "for":
			// impl Trait for target { ... }, but for item in iter.
			i := skipSpace(tail)
			i += jsIdent(tail[i:])
			i += skipSpace(tail[i:])
			if i < len(tail) && (tail[i] == '{' || tail[i] == '<') {
				s.want = rustType
			}
		case "const", "mut":
			if want == rustType || want == rustAnnotation {
				s.want = want
			}
		}
		return n, p.purple
	case wordLiteral:
		return n, p.gold
	}

	// Tuple structs and Fn(...), FnMut(...) and FnOnce(...) are types.
	// An explicit method call can share a primitive's name, e.g. .char().
	if want == rustType || want == rustAnnotation {
		if bytes.HasPrefix(tail, []byte("::")) {
			s.want = want
		} else if want == rustType {
			return n, p.teal
		}
	}
	if want != rustMember && word[0] >= 'A' && word[0] <= 'Z' {
		return n, p.teal
	}
	if rustCall(tail) {
		return n, p.function
	}
	if want != rustMember && class == wordType {
		return n, p.teal
	}
	return n, p.fg
}

// Rust block comments may nest. The raw-string counter is free while
// inside a comment, so nesting adds no space to cached lexer states.
func (s *lexState) rustCommentEnd(b []byte) int {
	for i := 1; i < len(b); i++ {
		switch {
		case b[i-1] == '/' && b[i] == '*':
			if s.marks < 255 {
				s.marks++
			}
			i++
		case b[i-1] == '*' && b[i] == '/':
			if s.marks == 0 {
				s.span = 0
				return i + 1
			}
			s.marks--
			i++
		}
	}
	return len(b)
}
