package main

import "bytes"

// A method receiver and a struct field both have an optional name
// followed by a type. Only struct bodies need context across lines.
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
		if want == goFieldType {
			s.want = goField
		}
	case '*', '<', '-':
		if want == goField || want == goFieldType {
			s.want = goFieldType
		}
	case '[':
		if want == goMapKey {
			s.want = goFieldType
		}
	case ']':
		if s.goDepth != 0 {
			s.want = goFieldType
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
		case "struct":
			s.want = goStruct
		case "map":
			if want == goFieldType {
				s.want = goMapKey
			}
		case "chan":
			if want == goFieldType {
				s.want = goFieldType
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
	if want == goFieldType {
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
	s.want = goFieldType
	return p.fg
}
