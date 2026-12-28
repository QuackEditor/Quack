package main

import (
	"bytes"
	"strings"
)

type wordClass uint8

const (
	wordKeyword wordClass = iota + 1
	wordType
	wordLiteral
	wordFunction
	includePath
	goStruct
	goField
	goType
	goMapKey
	goSignature
	goResult
	goSelector
	goTypeSelector
	goBuiltin
	goMethodExpr
	rustType
	rustAnnotation
	rustMember
	cMember
	cScope
	cUsing
	cQualifier
	cType // evidence for a draft-local type name
	cInitializer
	cAccess
	cMacro
	pyStart
	pyMember
	pyAnnotation
	pyBinding
	pyFrom
	iniKey
	iniSeparator
	iniText
)

func (l *language) buildWords() {
	l.words = make(map[string]wordClass)
	for i, list := range [...]string{l.keywords, l.types, l.literals} {
		for _, word := range strings.Fields(list) {
			l.words[word] = wordClass(i + 1)
		}
	}
}

func foldWord(dst, src []byte) {
	for i, c := range src {
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		dst[i] = c
	}
}

func (l *language) classify(word []byte) wordClass {
	l.once.Do(l.buildWords)
	if l.flags&foldCase != 0 {
		// All keywords fit here. Never copy a long user identifier to fold it.
		var lower [32]byte
		if len(word) > len(lower) {
			return 0
		}
		foldWord(lower[:], word)
		return l.words[string(lower[:len(word)])]
	}
	return l.words[string(word)]
}

// Keep only small, comparable fields in the rendered row cache. Never retain
// a subslice of the source text or an unbounded stack for unfinished input.
type lexState struct {
	span     spanKind
	marks    byte // Rust raw string hashes/comment nesting or Go type bracket depth
	want     wordClass
	goDepth  byte // brace depth within the outermost Go struct
	goParams byte // nested parameter and result lists
	py       pythonString
}
type spanKind uint8

const (
	blockSpan spanKind = iota + 1
	backtickSpan
	doubleSpan
	singleSpan
	luaSpan
	rustSpan
	rustStringSpan
	verbatimSpan
	cppSpan
	nixSpan
)

// A false positive just runs the regular lexer. Include every token
// that could change the next line's state, even in a string or comment.
func (s lexState) mayChange(kind syntaxKind, row []byte) bool {
	if s.span != 0 || s.want == goStruct || s.py.quote != 0 {
		return true
	}
	l := &languages[kind]
	if open := l.comments.open; open != "" && bytes.Contains(row, []byte(open)) {
		return true
	}
	if l.flags&backtick != 0 && bytes.IndexByte(row, 96) >= 0 ||
		l.flags&tripleDouble != 0 && bytes.Contains(row, []byte(`"""`)) ||
		l.flags&tripleSingle != 0 && bytes.Contains(row, []byte("'''")) {
		return true
	}
	switch kind {
	case goCode:
		if s.goDepth != 0 {
			return bytes.ContainsAny(row, "{}")
		}
		return bytes.Contains(row, []byte("struct"))
	case rustCode:
		return bytes.IndexByte(row, '"') >= 0
	case csharpCode:
		return bytes.Contains(row, []byte(`@"`))
	case cppCode:
		return bytes.Contains(row, []byte(`R"(`))
	case luaCode:
		return bytes.Contains(row, []byte("[["))
	case nixCode:
		return bytes.Contains(row, []byte("''"))
	}
	return false
}

func (s *lexState) spanEnd(b []byte, l *language) int {
	var end string
	switch s.span {
	case blockSpan:
		if l == &languages[rustCode] {
			return s.rustCommentEnd(b)
		}
		end = l.comments.close
	case rustStringSpan:
		for i := 0; i < len(b); i++ {
			if b[i] == '\\' {
				i++
			} else if b[i] == '"' {
				s.span = 0
				return i + 1
			}
		}
		return len(b)
	case backtickSpan:
		end = "`"
	case doubleSpan:
		end = `"""`
	case singleSpan:
		end = "'''"
	case luaSpan:
		end = "]]"
	case cppSpan:
		end = `)"`
	case nixSpan:
		end = "''"
	case rustSpan, verbatimSpan:
		for i := 0; i < len(b); i++ {
			if b[i] != '"' {
				continue
			}
			if s.span == verbatimSpan {
				if i+1 < len(b) && b[i+1] == '"' {
					i++
					continue
				}
			} else {
				j := i + 1
				for j < len(b) && j-i <= int(s.marks) && b[j] == '#' {
					j++
				}
				if j-i-1 != int(s.marks) {
					continue
				}
				i = j - 1
			}
			s.span, s.marks = 0, 0
			return i + 1
		}
		return len(b)
	}
	i := bytes.Index(b, []byte(end))
	if i < 0 {
		return len(b)
	}
	s.span = 0
	return i + len(end)
}

func (s *lexState) begin(span spanKind, b []byte, n int, l *language) int {
	s.span = span
	return n + s.spanEnd(b[n:], l)
}

func (s *lexState) next(p *palette, b []byte, kind syntaxKind, first bool) (int, ink) {
	l := &languages[kind]
	if kind.ini() {
		return s.iniToken(p, b, kind, first)
	}
	if first && s.want != goStruct {
		s.want = 0
		if kind == goCode {
			s.marks, s.goParams = 0, 0
		}
		if s.goDepth != 0 {
			s.want = goField
		}
	}
	if kind == pythonCode && first {
		s.want = pyStart
		if s.py.quote != 0 && s.py.flags&pyTriple == 0 {
			s.py = pythonString{}
		}
	}
	if s.span != 0 {
		color := p.green
		if s.span == blockSpan {
			color = p.muted
		}
		return s.spanEnd(b, l), color
	}
	if kind == pythonCode && s.py.quote != 0 {
		if n, c := s.py.next(p, b); n != 0 {
			s.want = 0
			return n, c
		}
	}
	c := b[0]
	if space(c) {
		return skipSpace(b), p.dim
	}
	if kind == modCode {
		return l.modToken(p, b, first)
	}
	if kind == sumCode {
		return sumToken(p, b, first)
	}
	want := s.want
	s.want = 0
	if ident(c) {
		// Prefixes belong to the string, not to an identifier before it.
		switch kind {
		case pythonCode, mojoCode:
			n := 0
			for n < 2 && n < len(b) && strings.IndexByte("rRuUbBfFtT", b[n]) >= 0 {
				n++
			}
			if n < len(b) && (b[n] == '"' || b[n] == '\'') {
				if kind == pythonCode && s.py.quote == 0 && bytes.ContainsAny(b[:n], "fFtT") {
					return s.py.begin(b, n), p.green
				}
				return n + s.quoted(b[n:], l), p.green
			}
			if kind == pythonCode {
				return s.pythonWord(p, b, want)
			}
		case rustCode:
			off := 0
			if (c == 'b' || c == 'c') && len(b) > 1 {
				off = 1
				if b[1] == '"' || c == 'b' && b[1] == '\'' {
					return 1 + s.quoted(b[1:], l), p.green
				}
			}
			if b[off] == 'r' {
				n := off + 1
				for n < len(b) && b[n] == '#' && n-off <= 255 {
					n++
				}
				if n < len(b) && b[n] == '"' {
					s.marks = byte(n - off - 1)
					return s.begin(rustSpan, b, n+1, l), p.green
				}
			}
			return s.rustWord(p, b, want)
		case cppCode:
			if bytes.HasPrefix(b, []byte(`R"(`)) {
				return s.begin(cppSpan, b, 3, l), p.green
			}
			fallthrough
		case cCode:
			return s.cWord(p, b, kind, want)
		case csharpCode:
			if c == '$' && len(b) > 1 {
				if b[1] == '"' {
					return 1 + s.quoted(b[1:], l), p.green
				}
				if bytes.HasPrefix(b[1:], []byte(`@"`)) {
					return s.begin(verbatimSpan, b, 3, l), p.green
				}
			}
		}
		return s.word(p, b, kind, l, want)
	}
	if digit(c) || c == '.' && len(b) > 1 && digit(b[1]) {
		if kind == rustCode && digit(c) {
			// A range or method after an integer starts a new token.
			i := 1
			for i < len(b) && (digit(b[i]) || b[i] == '_') {
				i++
			}
			if i+1 < len(b) && b[i] == '.' && (b[i+1] == '.' || ident(b[i+1])) {
				return i, p.gold
			}
		}
		n := jsNumber(b)
		for n < len(b) && (ident(b[n]) || digit(b[n])) {
			n++
		}
		return n, p.gold
	}

	// Check the longer opener first for Lua --[[, Julia #= and MATLAB %{.
	if open := l.comments.open; open != "" && c == open[0] && bytes.HasPrefix(b, []byte(open)) {
		if kind == goCode || kind == rustCode || kind == cCode || kind == cppCode {
			s.want = want
		}
		return s.begin(blockSpan, b, len(open), l), p.muted
	}
	if line := l.comments.line; line != "" && c == line[0] && bytes.HasPrefix(b, []byte(line)) {
		if want == goStruct {
			s.want = goStruct
		}
		return len(b), p.muted
	}
	if kind == goCode {
		if c == '.' && (want == goType || want == goField) && bytes.HasPrefix(b, []byte("...")) {
			s.want = goType
			return 3, p.dim
		}
		s.goPunctuation(b, want)
	}
	if kind == pythonCode {
		switch c {
		case '.':
			s.want = pyMember
			if want >= pyLibrary {
				s.want = want
			}
		case ':':
			s.want = pyAnnotation
		}
	}
	if kind == cCode || kind == cppCode {
		switch c {
		case '.':
			s.want = cMember
		case '-':
			if len(b) > 1 && b[1] == '>' {
				s.want = cMember
				return 2, p.teal
			}
		case ':':
			if kind == cppCode && len(b) > 1 && b[1] == ':' {
				s.want = cScope
				return 2, p.teal
			}
			if kind == cppCode {
				s.want = cInitializer
			}
		}
	}
	if kind == rustCode {
		if n := s.rustPunctuation(b, want); n > 0 {
			return n, p.teal
		}
	}
	switch c {
	case '#':
		if l.flags&directive != 0 {
			i := 1 + skipSpace(b[1:])
			n := i + jsIdent(b[i:])
			if string(b[i:n]) == "include" || string(b[i:n]) == "import" {
				s.want = includePath
			} else if (kind == cCode || kind == cppCode) && string(b[i:n]) == "define" {
				s.want = cMacro
			}
			return n, p.purple
		}
		if kind == rustCode {
			i := 1
			if len(b) > 1 && b[1] == '!' {
				i++
			}
			if i < len(b) && b[i] == '[' {
				return i + 1 + jsIdent(b[i+1:]), p.gold
			}
		}
		if kind == phpCode || kind == asmCode && first {
			return len(b), p.muted
		}
	case '<':
		if want == includePath {
			if i := bytes.IndexByte(b, '>'); i >= 0 {
				return i + 1, p.green
			}
		}
		if kind == phpCode && bytes.HasPrefix(b, []byte("<?php")) {
			return 5, p.purple
		}
	case '@':
		if kind == csharpCode && len(b) > 1 && b[1] == '"' {
			return s.begin(verbatimSpan, b, 2, l), p.green
		}
		if kind == objcCode {
			if len(b) > 1 && b[1] == '"' {
				return 1 + s.quoted(b[1:], l), p.green
			}
			return 1 + jsIdent(b[1:]), p.purple
		}
		if kind == pythonCode && want != pyStart {
			return 1, p.teal
		}
		if l.flags&annotation != 0 {
			return 1 + jsIdent(b[1:]), p.gold
		}
		if kind == rubyCode || kind == perlCode || kind == sqlCode {
			return 1 + jsIdent(b[1:]), p.teal
		}
	case '[':
		if kind == luaCode && len(b) > 1 && b[1] == '[' {
			return s.begin(luaSpan, b, 2, l), p.green
		}
		if kind == tomlCode {
			if i := bytes.IndexByte(b, ']'); i >= 0 {
				return i + 1, p.blue
			}
		}
	case 96:
		if l.flags&backtick != 0 {
			return s.begin(backtickSpan, b, 1, l), p.green
		}
	case '\'':
		// Rust lifetimes and ML type parameters are not character literals.
		if kind == rustCode || kind == ocamlCode || kind == fsharpCode || kind == haskellCode || kind == adaCode {
			n := 1 + jsIdent(b[1:])
			if n > 1 && (n == len(b) || b[n] != '\'') {
				return n, p.teal
			}
		}
		if kind == lispCode || kind == clojureCode {
			return 1, p.teal
		}
		if kind == nixCode && len(b) > 1 && b[1] == '\'' {
			return s.begin(nixSpan, b, 2, l), p.green
		}
		fallthrough
	case '"':
		n := s.quoted(b, l)
		if l.flags&dataKeys != 0 && isDataKey(b[n:]) {
			return n, p.teal
		}
		return n, p.green
	case ':':
		if (kind == rubyCode || kind == elixirCode || kind == clojureCode) && len(b) > 1 && ident(b[1]) {
			return 1 + jsIdent(b[1:]), p.gold
		}
	}
	if strings.IndexByte("+-*/%!=&|:<>?~^", c) >= 0 {
		return 1, p.teal
	}
	return 1, p.dim
}

// Module paths are single tokens, even when they contain Go keywords, dots
// or digits. Directives are recognized only at the start of a line.
func (l *language) modToken(p *palette, b []byte, first bool) (int, ink) {
	if bytes.HasPrefix(b, []byte("//")) {
		return len(b), p.muted
	}
	if strings.IndexByte("()[],", b[0]) >= 0 {
		return 1, p.dim
	}
	n := 1
	for n < len(b) && !space(b[n]) && strings.IndexByte("()[],", b[n]) < 0 && !bytes.HasPrefix(b[n:], []byte("//")) {
		n++
	}
	word := b[:n]
	switch {
	case first && l.classify(word) == wordKeyword:
		return n, p.purple
	case string(word) == "=>":
		return n, p.teal
	case word[0] == '"' || word[0] == '`':
		return n, p.green
	case bytes.IndexByte(word, '/') < 0 && (digit(word[0]) || n > 1 && word[0] == 'v' && digit(word[1])):
		return n, p.gold
	}
	return n, p.fg
}

// Each go.sum line holds a module path, a version and a hash. The version
// ends in /go.mod when the hash covers only that file.
func sumToken(p *palette, b []byte, first bool) (int, ink) {
	n := 1
	for n < len(b) && !space(b[n]) {
		n++
	}
	switch {
	case first:
		return n, p.fg
	case b[0] == '/':
		return n, p.dim
	case bytes.HasPrefix(b, []byte("h1:")):
		return n, p.green
	case n > 1 && b[0] == 'v' && digit(b[1]):
		if i := bytes.IndexByte(b[:n], '/'); i >= 0 {
			n = i
		}
		return n, p.gold
	}
	return n, p.fg
}

func (s *lexState) quoted(b []byte, l *language) int {
	q := b[0]
	if q == '"' && l == &languages[rustCode] {
		return s.begin(rustStringSpan, b, 1, l)
	}
	if len(b) >= 3 && b[1] == q && b[2] == q {
		if q == '"' && l.flags&tripleDouble != 0 {
			return s.begin(doubleSpan, b, 3, l)
		}
		if q == '\'' && l.flags&tripleSingle != 0 {
			return s.begin(singleSpan, b, 3, l)
		}
	}
	for i := 1; i < len(b); i++ {
		if b[i] == '\\' && l.flags&doubledQuotes == 0 {
			i++
			continue
		}
		if b[i] == q {
			if l.flags&doubledQuotes != 0 && i+1 < len(b) && b[i+1] == q {
				i++
				continue
			}
			return i + 1
		}
	}
	return len(b)
}

func isDataKey(rest []byte) bool {
	i := skipSpace(rest)
	return i < len(rest) && (rest[i] == ':' || rest[i] == '=')
}

func (s *lexState) word(p *palette, b []byte, kind syntaxKind, l *language, want wordClass) (int, ink) {
	n := jsIdent(b)
	if kind == powershellCode || kind == cobolCode || kind == yamlCode || kind == tomlCode || kind == clojureCode {
		for n+1 < len(b) && b[n] == '-' && ident(b[n+1]) {
			n += 1 + jsIdent(b[n+1:])
		}
	}
	if want == wordFunction {
		if kind == goCode {
			s.want = goSignature
		}
		return n, p.function
	}
	if want == wordType {
		if kind == goCode {
			s.want = goType
		}
		return n, p.teal
	}
	if l.flags&dataKeys != 0 && isDataKey(b[n:]) {
		return n, p.teal
	}
	class := l.classify(b[:n])
	if kind == goCode {
		if class == wordKeyword || want == goField || want == goType || want == goResult {
			return n, s.goWord(p, b[:n], b[n:], class, want)
		}
		if n < len(b) && b[n] == '{' {
			return n, p.teal
		}
		if n < len(b) && b[n] == '.' && want != goSelector && goQualifiedType(b, n) {
			s.want = goTypeSelector
		}
		if want != goSelector && (string(b[:n]) == "new" || string(b[:n]) == "make") {
			s.want = goBuiltin
		}
		if n < len(b) && space(b[n]) && goTypedConstant(b[n:]) {
			s.want = goType
		}
	}
	switch class {
	case wordKeyword:
		switch string(b[:n]) {
		case "fn", "func", "def", "fun", "function", "defn", "defun", "proc", "sub", "defp":
			s.want = wordFunction
		case "type", "class", "struct", "enum", "interface", "trait", "protocol", "defmodule":
			s.want = wordType
		}
		return n, p.purple
	case wordType:
		return n, p.teal
	case wordLiteral:
		return n, p.gold
	}
	if b[0] == '$' && l.flags&dollar != 0 {
		if n == 1 && n < len(b) {
			if b[n] == '{' {
				if i := bytes.IndexByte(b, '}'); i >= 0 {
					return i + 1, p.teal
				}
			}
			if strings.IndexByte("?#*@!-", b[n]) >= 0 {
				n++
			}
		}
		return n, p.teal
	}
	if kind == powershellCode && bytes.IndexByte(b[:n], '-') >= 0 {
		return n, p.function
	}
	if kind == asmCode && n < len(b) && b[n] == ':' {
		return n, p.function
	}
	if j := n + skipSpace(b[n:]); j < len(b) && b[j] == '(' {
		return n, p.function
	}
	if b[0] >= 'A' && b[0] <= 'Z' {
		return n, p.teal
	}
	return n, p.fg
}
