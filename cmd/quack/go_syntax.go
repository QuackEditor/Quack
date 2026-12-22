package main

import "bytes"

// Receivers, struct fields and var declarations share the same type syntax.
func (s *lexState) goPunctuation(b []byte, want wordClass) {
	switch b[0] {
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
		switch want {
		case wordFunction, goSignature, goResult:
			if s.goParams < 255 {
				s.goParams++
			}
			s.want = goField
		case goSelector, goBuiltin:
			s.want = goType // x.(T), new(T), make([]T, n)
		default:
			if bytes.HasPrefix(b, []byte("(*")) {
				i := 2 + jsIdent(b[2:])
				if i < len(b) && b[i] == '.' {
					i += 1 + jsIdent(b[i+1:])
				}
				if i+1 < len(b) && b[i] == ')' {
					switch b[i+1] {
					case '(':
						s.want = goType
					case '.':
						s.want = goMethodExpr
					}
				}
			}
		}
	case ')':
		if s.goParams > 0 {
			s.goParams--
			s.want = goResult
		}
	case ',':
		if want == goType || s.goParams != 0 {
			s.want = goField
		}
	case '.':
		s.want = goSelector
		if want == goTypeSelector {
			s.want = goType
		}
	case '*', '<', '-':
		if want == goMethodExpr {
			s.want = goMethodExpr
		} else if want == goField || want == goType || want == goResult {
			s.want = goType
		}
	case '[':
		// Track type brackets so rows[i] * scale stays an expression.
		if (want == goMapKey || want == goType || want == goResult || s.marks != 0 || len(b) > 1 && b[1] == ']') && s.marks < 255 {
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

// In a grouped const declaration the name and type precede a single '='.
func goTypedConstant(tail []byte) bool {
	i := skipSpace(tail)
	if i == len(tail) || !ident(tail[i]) {
		return false
	}
	i += jsIdent(tail[i:])
	i += skipSpace(tail[i:])
	return i < len(tail) && tail[i] == '=' && (i+1 == len(tail) || tail[i+1] != '=')
}

func (s *lexState) goWord(p *palette, word, tail []byte, class, want wordClass) ink {
	if class == wordKeyword {
		switch string(word) {
		case "func":
			s.want = wordFunction
		case "type":
			s.want = wordType
		case "var", "const":
			s.want = goField
		case "struct":
			s.want = goStruct
		case "map":
			s.want = goMapKey
		case "chan":
			s.want = goType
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
	if len(tail) > 0 && tail[0] == '.' && !bytes.HasPrefix(tail, []byte("...")) {
		s.want = goTypeSelector
		return p.fg // package qualifier
	}
	if want == goResult && len(tail) > 0 && tail[0] == '(' {
		s.want = goSignature // method name after a receiver
		return p.function
	}
	if want == goType || want == goResult {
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
		if s.goParams != 0 && (class == wordType || goUnnamed(tail)) {
			return p.teal
		}
	case '(':
		return p.function
	}
	s.want = goType
	return p.fg
}

// Common conversions through package selectors. Require the qualifier so
// methods such as r.Duration() keep their ordinary call color.
func goQualifiedType(b []byte, dot int) bool {
	end := dot + 1 + jsIdent(b[dot+1:])
	if end == len(b) || b[end] != '(' {
		return false
	}
	switch string(b[:end]) {
	case "time.Duration", "time.Month", "time.Weekday", "unsafe.Pointer",
		"os.FileMode", "fs.FileMode", "os.Signal", "syscall.Errno", "syscall.Signal",
		"syscall.Handle", "windows.Handle", "cgo.Handle", "json.Delim", "json.Number",
		"json.RawMessage", "net.IP", "net.IPMask", "net.HardwareAddr", "http.HandlerFunc",
		"sort.IntSlice", "sort.StringSlice", "sort.Float64Slice", "template.HTML", "template.URL":
		return true
	}
	if dot == 1 && b[0] == 'C' {
		name := b[2:end]
		switch string(name) {
		case "char", "schar", "uchar", "short", "ushort", "int", "uint", "long", "ulong",
			"longlong", "ulonglong", "float", "double", "_Bool", "bool":
			return true
		case "GLenum", "GLboolean", "GLbitfield", "GLint", "GLuint", "GLsizei", "GLfloat",
			"GLdouble", "GLintptr", "GLsizeiptr", "SDL_InitFlags", "SDL_WindowFlags":
			return true
		}
		return bytes.HasSuffix(name, []byte("_t"))
	}
	return false
}

// In (x, y point) the first identifier is a name. In (point, error)
// all identifiers are types. Stop at the first unambiguous parameter.
func goUnnamed(tail []byte) bool {
	for i := 0; i < 16 && len(tail) > 0 && tail[0] == ','; i++ {
		tail = tail[1:]
		tail = tail[skipSpace(tail):]
		if len(tail) == 0 || !ident(tail[0]) {
			return true
		}
		tail = tail[jsIdent(tail):]
		tail = tail[skipSpace(tail):]
	}
	return len(tail) > 0 && (tail[0] == ')' || tail[0] == '.' || tail[0] == '(')
}

// A local function can shadow a package type. Only a single argument
// can be converted. Ignore commas inside strings and nested expressions.
func goConversion(p *palette, tail []byte) bool {
	tail = tail[skipSpace(tail):]
	if len(tail) == 0 || tail[0] != '(' {
		return false
	}
	tail = tail[1:]
	tail = tail[skipSpace(tail):]
	if len(tail) == 0 || tail[0] == ')' {
		return false
	}
	if bytes.IndexByte(tail, ',') < 0 {
		return true
	}
	var s lexState
	depth := 0
	for len(tail) > 0 {
		switch tail[0] {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth == 0 {
				return true
			}
			depth--
		case ',':
			if depth == 0 {
				i := 1 + skipSpace(tail[1:])
				return i < len(tail) && tail[i] == ')'
			}
		}
		n, _ := s.next(p, tail, goCode, false)
		tail = tail[n:]
	}
	return true
}
