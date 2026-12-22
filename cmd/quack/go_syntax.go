package main

import "bytes"

// Receivers, struct fields and var declarations share the same type syntax.
func (s *lexState) goPunctuation(c byte, want wordClass) {
	switch c {
	case '{':
		if want == goStruct || s.goDepth != 0 {
			if s.goDepth < 255 {
				s.goDepth++
			}
			s.want = goField
		}
	case '}':
		if s.goDepth != 0 {
			s.goDepth--
		}
	case ';':
		if s.goDepth != 0 {
			s.want = goField
		}
	case '(':
		if want == wordFunction {
			s.want = goField
		}
	case ',':
		if want == goType {
			s.want = goField
		}
	case '*', '<', '-':
		if want == goField || want == goType {
			s.want = goType
		}
	case '[':
		// Track type brackets so rows[i] * scale stays an expression.
		if (want == goMapKey || want == goType || s.marks != 0) && s.marks < 255 {
			s.marks++
		}
		if want == goMapKey {
			s.want = goType
		}
	case ']':
		if s.marks != 0 {
			s.marks--
			s.want = goType
		}
	}
}

func (s *lexState) goWord(p *palette, word, tail []byte, class, want wordClass) ink {
	if class == wordKeyword {
		switch string(word) {
		case "func":
			s.want = wordFunction
		case "type":
			s.want = wordType
		case "var":
			s.want = goField
		case "struct":
			s.want = goStruct
		case "map":
			s.want = goMapKey
		case "chan":
			if want == goType {
				s.want = goType
			}
		}
		return p.purple
	}

	tail = tail[skipSpace(tail):]
	for bytes.HasPrefix(tail, []byte("/*")) {
		i := bytes.Index(tail[2:], []byte("*/"))
		if i < 0 {
			break
		}
		tail = tail[i+4:]
		tail = tail[skipSpace(tail):]
	}
	if len(tail) > 0 && tail[0] == '.' {
		return p.fg // package qualifier
	}
	if want == goType {
		return p.teal
	}
	// Distinguish an embedded cache[key] from a named items []entry.
	if len(tail) > 0 && tail[0] == '[' {
		tail = tail[typeArguments(tail):]
		tail = tail[skipSpace(tail):]
	}
	if len(tail) == 0 {
		return p.teal
	}
	switch tail[0] {
	case ')', ';', '}', '/', '`', '"':
		return p.teal
	case ',':
		// A function type may have unnamed parameters, e.g. func(string, int).
		if class == wordType || s.goDepth == 0 && word[0] >= 'A' && word[0] <= 'Z' {
			return p.teal
		}
	case '(':
		return p.function
	}
	s.want = goType
	return p.fg
}
