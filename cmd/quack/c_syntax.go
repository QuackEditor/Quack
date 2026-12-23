package main

import "bytes"

// A template-id can also be a function reference. Require the opening
// parenthesis after the balanced arguments, and leave spaced comparisons
// such as x < y && z > (n) alone.
func cCall(tail []byte, kind syntaxKind) bool {
	if kind == cppCode && len(tail) > 0 && tail[0] == '<' {
		tail = tail[typeArguments(tail[:min(len(tail), syntaxLineLimit)]):]
	}
	i := skipSpace(tail)
	return i < len(tail) && tail[i] == '('
}

// Match the declarator in Result (*name)(Args) without confusing a
// dereferenced argument in f(*ptr) with a type.
func cFunctionPointer(rest []byte) []byte {
	if len(rest) < 4 || rest[0] != '(' {
		return nil
	}
	i := 1 + skipSpace(rest[1:])
	if i == len(rest) || rest[i] != '*' && rest[i] != '&' {
		return nil
	}
	i++
	i += skipSpace(rest[i:])
	start := i
	i += jsIdent(rest[i:])
	name := rest[start:i]
	i += skipSpace(rest[i:])
	if i == len(rest) || rest[i] != ')' {
		return nil
	}
	i++
	i += skipSpace(rest[i:])
	if i < len(rest) && rest[i] == '(' {
		return name
	}
	return nil
}

// Standard library names such as vector and set double as common variable
// and method names. Only recognize them in qualified or template positions.
func cppLibraryType(word []byte) bool {
	switch string(word) {
	case "string", "string_view", "array", "vector", "list", "deque", "queue", "stack", "map", "multimap", "unordered_map", "set", "unordered_set",
		"pair", "tuple", "optional", "variant", "unique_ptr", "shared_ptr", "weak_ptr", "span", "function", "thread", "mutex", "numeric_limits",
		"ios", "istream", "ostream", "ifstream", "ofstream", "stringstream", "ostringstream", "istringstream", "streamsize", "istreambuf_iterator",
		"iterator", "reverse_iterator", "const_iterator", "size_type", "exception", "invalid_argument", "runtime_error", "logic_error", "out_of_range", "length_error":
		return true
	}
	return false
}

func (s *lexState) cWord(p *palette, b []byte, kind syntaxKind, want wordClass) (int, ink) {
	n := jsIdent(b)
	word, tail := b[:n], b[n:]
	rest := tail[skipSpace(tail):]
	class := languages[kind].classify(word)
	switch class {
	case wordKeyword:
		switch string(word) {
		case "class", "enum", "struct", "union", "typename", "new", "operator", "explicit":
			s.want = wordType
		case "const", "volatile", "static", "extern", "inline", "typedef", "virtual", "constexpr":
			s.want = cQualifier
		case "public", "protected", "private":
			s.want = cAccess
		case "using":
			s.want = cUsing
		}
		return n, p.purple
	case wordLiteral:
		return n, p.gold
	}
	upper := word[0] >= 'A' && word[0] <= 'Z'
	scope := kind == cppCode && bytes.HasPrefix(rest, []byte("::"))
	if want == cMember && !scope {
		if cCall(tail, kind) {
			return n, p.function
		}
		return n, p.fg
	}
	if want == cMacro {
		if len(tail) > 0 && tail[0] == '(' {
			return n, p.function
		}
		if upper {
			return n, p.teal
		}
		return n, p.fg
	}
	if class == wordType || bytes.HasSuffix(word, []byte("_t")) {
		return n, p.teal
	}
	var next byte
	if len(rest) > 0 {
		next = rest[0]
	}
	if kind == cppCode {
		if (want == cScope || next == '<') && cppLibraryType(word) {
			return n, p.teal
		}
		if scope {
			if upper {
				s.want = cType
				return n, p.teal
			}
			return n, p.fg
		}
		if want == cUsing && next == '=' || upper && (want == cInitializer || next == '<' && want != cScope) {
			s.want = cType
			return n, p.teal
		}
	}
	// A visibility or attribute macro can separate a class keyword from
	// its name. Don't learn the macro as a constructor.
	if want == wordType && upper && bytes.IndexByte(word, '_') >= 0 {
		if next >= 'A' && next <= 'Z' {
			s.want = wordType
			return n, p.teal
		}
		if next == '(' {
			return n, p.function
		}
	}
	if want == wordType || want == cAccess && upper || cFunctionPointer(rest) != nil {
		// C tag names have a separate namespace from typedefs and variables.
		if kind == cppCode {
			s.want = cType
		}
		return n, p.teal
	}
	if cCall(tail, kind) {
		return n, p.function
	}
	if upper && kind == cCode {
		return n, p.teal
	}
	if ident(next) && languages[kind].classify(rest[:jsIdent(rest)]) != wordKeyword ||
		want == cQualifier && (next == 0 || next == '*' || next == '&' || next == '<') ||
		cPointerType(tail) || upper && next == '{' {
		s.want = cType
		return n, p.teal
	}
	if upper {
		return n, p.teal
	}
	return n, p.fg
}

// Prefer declarations with a pointer next to the type or the name over
// an ambiguous expression like a * b.
func cPointerType(tail []byte) bool {
	i := skipSpace(tail)
	if i == len(tail) || tail[i] != '*' && tail[i] != '&' {
		return false
	}
	if tail[i] == '&' && i+1 < len(tail) && tail[i+1] == '&' {
		return false
	}
	j := i + 1
	j += skipSpace(tail[j:])
	if j == len(tail) {
		return false
	}
	if tail[j] == ')' || tail[j] == '*' {
		return true
	}
	spaceBefore, spaceAfter := i > 0, j > i+1
	if !ident(tail[j]) || spaceBefore == spaceAfter {
		return false
	}
	// A selector after the operand, as in "scale* p->width", rules out
	// a declarator even when spacing looks like one.
	j += jsIdent(tail[j:])
	j += skipSpace(tail[j:])
	return j == len(tail) || tail[j] != '.' && tail[j] != '-'
}
