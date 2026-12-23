package main

import "bytes"

// Only remember names that the line lexer cannot infer. The regular lexer
// still consumes strings and comments, including quoted examples in docstrings.
func (names *draftNames) pythonLine(state *lexState, row []byte) {
	row = row[skipSpace(row):]
	if len(row) == 0 {
		return
	}
	first := row[:jsIdent(row)]
	tail := row[len(first):]
	tail = tail[skipSpace(tail):]
	if !state.mayChange(pythonCode, row) {
		switch string(first) {
		case "def":
			// Ordinary function declarations already get their call color.
			if !pythonClass(tail[:jsIdent(tail)]) && !bytes.Contains(tail, []byte("type")) {
				return
			}
		case "async", "class", "from", "import", "type":
		default:
			if len(first) > 0 {
				names.pythonAssignment(first, tail)
			}
			return
		}
	}
	var module, imported wordClass
	from := string(first) == "from"
	importing, alias := false, false
	start := true
	for len(row) > 0 {
		want := state.want
		n, color := state.next(&themes[0], row, pythonCode, start)
		word := row[:n]
		row = row[n:]
		if start {
			want = 0
			start = false
		}
		if !ident(word[0]) || color == themes[0].muted || color == themes[0].green {
			continue
		}
		switch {
		case string(word) == "import":
			importing = true
		case from && !importing:
			module = pythonModule(word)
		case importing && string(word) == "as":
			alias = true
		case alias:
			if imported != 0 && imported != pyMember {
				names.add(word, imported)
			}
			alias = false
		case importing && !from:
			imported = pythonModule(word)
		case importing:
			imported = pythonLibraryWord(module, word)
			if imported != 0 {
				names.add(word, imported)
			} else if pythonClass(word) {
				imported = wordType
			}
		case want == wordType && !pythonConstructor(word):
			names.add(word, wordType)
		case want == wordFunction && pythonClass(word):
			names.add(word, wordFunction)
		case string(word) == "type" && want != pyAnnotation && (string(first) == "def" || string(first) == "async"):
			rest := row[skipSpace(row):]
			if len(rest) > 0 && bytes.IndexByte([]byte(":=,)"), rest[0]) >= 0 {
				names.add(word, pyBinding)
			}
		}
	}
}

func (names *draftNames) pythonAssignment(word, tail []byte) {
	if len(tail) < 2 {
		return
	}
	switch tail[0] {
	case ':':
		a := tail[1+skipSpace(tail[1:]):]
		if string(a[:jsIdent(a)]) == "TypeAlias" {
			names.add(word, wordType)
		}
	case '=':
		if class := pythonAlias(tail[1:]); class != 0 {
			names.add(word, class)
		}
	}
}

// A bare assignment can define an implicit alias. Ignore calls, literal
// values and all-caps constants such as DEFAULT_TIMEOUT.
func pythonAlias(b []byte) wordClass {
	b = b[skipSpace(b):]
	n := jsIdent(b)
	if n == 0 {
		return 0
	}
	if string(b[:n]) == "lambda" {
		return pyBinding
	}
	word, tail := b[:n], b[n:]
	var module wordClass
	if len(tail) > 1 && tail[0] == '.' {
		module = pythonModule(word)
		tail = tail[1:]
		k := jsIdent(tail)
		word, tail = tail[:k], tail[k:]
	}
	tail = tail[skipSpace(tail):]
	if module >= pyLibrary && pythonModules[module-pyLibrary].name == "win32" && len(tail) > 0 && tail[0] == '(' {
		return module
	}
	if len(tail) > 0 && tail[0] != '#' && tail[0] != '[' {
		return 0
	}
	if module != 0 && pythonLibraryWord(module, word) == wordType {
		return wordType
	}
	class := languages[pythonCode].classify(word)
	if class == wordType || class == 0 && pythonClass(word) && bytes.IndexAny(word, "abcdefghijklmnopqrstuvwxyz") >= 0 {
		return wordType
	}
	return 0
}

func (s *lexState) pythonColor(p *palette, names draftNames, word, tail []byte, color ink) ink {
	class := names[string(word)]
	if class >= pyLibrary && len(tail) > 0 && tail[0] == '.' {
		s.want = class
	}
	switch class {
	case wordType:
		if color == p.fg || color == p.function {
			return p.teal
		}
	case pyBinding, wordFunction:
		if color == p.teal {
			i := skipSpace(tail)
			if i < len(tail) {
				if class == pyBinding && !pythonClass(word) && (tail[i] == '[' || tail[i] == '(') {
					return color
				}
				if tail[i] == '(' {
					return p.function
				}
			}
			return p.fg
		}
	}
	return color
}
