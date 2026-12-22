package main

import "bytes"

type jsMode uint8

const (
	jsBody jsMode = iota
	templateText
	jsxText
	jsxTag
	jsxClose
)

type jsContext uint8

const (
	jsStart jsContext = iota // an expression can start here
	jsValue
	jsMember
	jsFunctionName
	jsTypeName
	jsNew
	jsConstructor
	jsNewMember
	jsBinding
)

// Most template strings fit on one line. Look farther back only for a
// split pair of backticks or an interpolation without its opening quote.
func jsMultilineTemplate(b []byte) bool {
	if bytes.IndexByte(b, 96) < 0 && !bytes.Contains(b, []byte("${")) {
		return false
	}
	for len(b) > 0 {
		var line []byte
		line, b, _ = bytes.Cut(b, []byte{'\n'})
		n := bytes.Count(line, []byte{96})
		if n%2 != 0 || n == 0 && bytes.Contains(line, []byte("${")) {
			return true
		}
	}
	return false
}

// Cache by value along with the other line state. A fixed stack bounds
// the cost of incomplete or very deeply nested expressions.
type jsState struct {
	mode    jsMode
	prev    jsContext
	comment bool
	quote   byte
	depth   int
	parents [24]jsMode
}

func (j *jsState) enter(mode jsMode) {
	if j.depth < len(j.parents) {
		j.parents[j.depth] = j.mode
	}
	j.depth++
	j.mode, j.prev = mode, jsStart
}

func (j *jsState) leave() {
	from := j.mode
	j.mode, j.prev = jsBody, jsValue
	if j.depth > 0 {
		j.depth--
		if j.depth < len(j.parents) {
			j.mode = j.parents[j.depth]
		} else if from == jsxTag || from == jsxClose {
			j.mode = jsxText
		}
	}
}

func (j *jsState) next(p *palette, b []byte, kind syntaxKind) (int, ink) {
	if j.mode == templateText {
		return j.template(p, b, 0)
	}
	if j.mode != jsBody {
		return j.jsx(p, b)
	}
	if j.comment {
		return commentEnd(b, "*/", &j.comment), p.muted
	}
	c := b[0]
	if space(c) {
		return skipSpace(b), p.fg
	}
	if c == '/' && len(b) > 1 {
		switch b[1] {
		case '/':
			return len(b), p.muted
		case '*':
			return 2 + commentEnd(b[2:], "*/", &j.comment), p.muted
		}
		if j.prev == jsStart {
			if n := jsRegexp(b); n > 0 {
				j.prev = jsValue
				return n, p.green
			}
		}
	}
	typed := kind == tsCode || kind == tsxCode
	if c == '<' && (kind == jsxCode || kind == tsxCode) && j.prev == jsStart && startsJSX(b, typed) {
		return j.openTag(p, b)
	}
	if ident(c) {
		return j.word(p, b, typed)
	}
	if digit(c) || c == '.' && len(b) > 1 && digit(b[1]) {
		j.prev = jsValue
		return jsNumber(b), p.gold
	}
	switch c {
	case '#', '@':
		if c == '#' && len(b) > 1 && b[1] == '!' {
			return len(b), p.muted
		}
		j.prev = jsValue
		n := 1 + jsIdent(b[1:])
		if c == '@' {
			return n, p.gold
		}
		return n, p.teal
	case '\'', '"':
		j.prev = jsValue
		return p.token(b)
	case 96:
		j.mode = templateText
		return j.template(p, b, 1)
	case '{':
		// Nested object literals and blocks must balance before a JSX
		// or template expression can return to its enclosing text.
		if j.depth > 0 {
			j.enter(jsBody)
		}
		j.prev = jsStart
	case '}':
		j.leave()
		if j.mode != jsBody {
			return 1, p.purple
		}
	case ')', ']':
		j.prev = jsValue
	case '.':
		if bytes.HasPrefix(b, []byte("...")) {
			j.prev = jsStart
			return 3, p.teal
		}
		if j.prev == jsConstructor {
			j.prev = jsNewMember
		} else {
			j.prev = jsMember
		}
	default:
		if (c == '+' || c == '-') && len(b) > 1 && b[1] == c {
			return 2, p.teal
		}
		if c != '*' || j.prev != jsFunctionName {
			j.prev = jsStart
		}
		if bytes.IndexByte([]byte("+-*/%!=&|:<>?~^"), c) >= 0 {
			return 1, p.teal
		}
	}
	return 1, p.dim
}

func jsIdent(b []byte) int {
	i := 0
	for i < len(b) && (ident(b[i]) || digit(b[i])) {
		i++
	}
	return i
}

func (j *jsState) word(p *palette, b []byte, typed bool) (int, ink) {
	n := jsIdent(b)
	prev := j.prev
	j.prev = jsValue
	if prev == jsFunctionName {
		return n, p.function
	}
	if prev == jsTypeName {
		return n, p.teal
	}
	tail := b[n+skipSpace(b[n:]):]
	// A binding can reuse a contextual keyword or a primitive type name.
	if prev == jsBinding && len(tail) > 0 && (tail[0] == '=' || tail[0] == ':') && b[0] >= 'a' && b[0] <= 'z' {
		return n, p.fg
	}
	member := prev == jsMember || prev == jsNewMember
	if !member {
		switch string(b[:n]) {
		case "function":
			j.prev = jsFunctionName
			return n, p.purple
		case "class":
			j.prev = jsTypeName
			return n, p.purple
		case "new":
			j.prev = jsNew
			return n, p.purple
		}
	}
	// Follow a constructor through its qualifiers, including new this.C().
	if prev == jsNew || prev == jsNewMember {
		j.prev = jsConstructor
		if len(tail) == 0 || tail[0] != '.' {
			return n, p.teal
		}
		if !member && string(b[:n]) == "this" {
			return n, p.purple
		}
	} else if !member {
		switch string(b[:n]) {
		case "true", "false", "null", "undefined", "NaN", "Infinity":
			return n, p.gold
		case "this", "super":
			return n, p.purple
		case "const", "let", "var":
			j.prev = jsBinding
			return n, p.purple
		case "Number", "String", "Boolean", "Object", "Array", "Date", "RegExp", "Error", "Function":
			// These global constructors can also be called without new.
			return n, p.teal
		case "from":
			// Outside an import or export, from is an ordinary identifier.
			if len(tail) == 0 || tail[0] == '\'' || tail[0] == '"' {
				j.prev = jsStart
				return n, p.purple
			}
		case "as", "async", "await", "break", "case", "catch", "continue", "debugger",
			"default", "delete", "do", "else", "export", "extends", "finally", "for", "if",
			"import", "in", "instanceof", "of", "return", "static", "switch", "throw",
			"try", "typeof", "void", "while", "with", "yield":
			j.prev = jsStart
			return n, p.purple
		}
		if typed {
			switch string(b[:n]) {
			case "interface", "type", "enum", "namespace":
				j.prev = jsTypeName
				return n, p.purple
			case "abstract", "asserts", "declare", "implements", "infer", "is", "keyof", "module",
				"override", "private", "protected", "public", "readonly", "satisfies", "unique", "using":
				j.prev = jsStart
				return n, p.purple
			case "any", "bigint", "boolean", "never", "number", "object", "string", "symbol", "unknown":
				if jsCall(tail, true) {
					return n, p.function
				}
				return n, p.teal
			}
		}
	}
	// Assigning an arrow does not turn its binding or annotation into a call.
	if jsCall(tail, typed && n < len(b) && !space(b[n])) {
		return n, p.function
	}
	if member || b[0] >= 'A' && b[0] <= 'Z' {
		return n, p.teal
	}
	return n, p.fg
}

// Both the lexer and the semantic overlay recognize fn!?.<T>(arg).
func jsCall(tail []byte, typed bool) bool {
	if typed {
		tail = bytes.TrimPrefix(tail, []byte("!"))
	}
	tail = bytes.TrimPrefix(tail, []byte("?."))
	if typed && len(tail) > 0 && tail[0] == '<' {
		tail = tail[typeArguments(tail):]
	}
	i := skipSpace(tail)
	return i < len(tail) && tail[i] == '('
}

// Stop at the matching slash, ignoring escaped slashes and character classes.
func jsRegexp(b []byte) int {
	class := false
	for i := 1; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case '[':
			class = true
		case ']':
			class = false
		case '/':
			if !class {
				i++
				for i < len(b) && bytes.IndexByte([]byte("dgimsuvy"), b[i]) >= 0 {
					i++
				}
				return i
			}
		}
	}
	return 0
}

func jsNumber(b []byte) int {
	i := 0
	if b[0] == '0' && len(b) > 1 && bytes.IndexByte([]byte("xXoObB"), b[1]) >= 0 {
		i = 2
		for i < len(b) && (digit(b[i]) || b[i] == '_' || bytes.IndexByte([]byte("abcdefABCDEF"), b[i]) >= 0) {
			i++
		}
	} else {
		for i < len(b) && (digit(b[i]) || b[i] == '_') {
			i++
		}
		if i < len(b) && b[i] == '.' {
			i++
			for i < len(b) && (digit(b[i]) || b[i] == '_') {
				i++
			}
		}
		if i < len(b) && (b[i] == 'e' || b[i] == 'E') {
			i++
			if i < len(b) && (b[i] == '+' || b[i] == '-') {
				i++
			}
			for i < len(b) && (digit(b[i]) || b[i] == '_') {
				i++
			}
		}
	}
	if i < len(b) && b[i] == 'n' {
		i++
	}
	return i
}

func (j *jsState) template(p *palette, b []byte, start int) (int, ink) {
	for i := start; i < len(b); i++ {
		switch b[i] {
		case '\\':
			i++
		case 96:
			j.mode, j.prev = jsBody, jsValue
			return i + 1, p.green
		case '$':
			if i+1 < len(b) && b[i+1] == '{' {
				if i > 0 {
					return i, p.green
				}
				j.enter(jsBody)
				return 2, p.purple
			}
		}
	}
	return len(b), p.green
}
