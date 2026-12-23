package main

import "bytes"

// Python class names usually start with a capital, even for private
// classes such as _SelectorTransport. The draft can override this guess.
func pythonClass(word []byte) bool {
	name := bytes.TrimLeft(word, "_")
	if len(name) == 0 || name[0] < 'A' || name[0] > 'Z' {
		return false
	}
	// Avoid mistaking private constants such as _MAX_SIZE for classes.
	return len(name) == len(word) || bytes.IndexByte(name, '_') < 0 && bytes.IndexAny(name, "abcdefghijklmnopqrstuvwxyz") >= 0
}

// All-caps helpers such as S_ISDIR are functions unless a declaration
// explicitly identifies the name as a class.
func pythonConstructor(word []byte) bool {
	return pythonClass(word) && bytes.IndexByte(word[1:], '_') < 0
}

// Module hints share the byte-sized wordClass with declaration hints.
// Keep exceptions to Python naming conventions scoped to their module,
// including aliases such as "import collections as col".
const pyLibrary wordClass = 128

var pythonModules = [...]struct {
	name             string
	types, functions []string
}{
	{"collections", []string{"deque", "defaultdict"}, nil},
	{"contextlib", []string{"suppress", "closing", "aclosing", "nullcontext", "redirect_stdout", "redirect_stderr"}, nil},
	{"datetime", []string{"datetime", "date", "time", "timedelta", "timezone", "tzinfo"}, nil},
	{"functools", []string{"partial", "partialmethod", "cached_property"}, nil},
	{"itertools", []string{"accumulate", "batched", "chain", "combinations", "combinations_with_replacement", "compress", "count", "cycle", "dropwhile", "filterfalse", "groupby", "islice", "pairwise", "permutations", "product", "repeat", "starmap", "takewhile", "zip_longest"}, nil},
	{"enum", []string{"auto"}, nil},
	{"socket", []string{"socket", "error", "timeout"}, nil},
	{"threading", []string{"local"}, nil},
	{"warnings", []string{"catch_warnings"}, nil},
	{"weakref", []string{"ref"}, nil},
	{"ctypes", nil, []string{"POINTER", "CFUNCTYPE", "WINFUNCTYPE", "PYFUNCTYPE", "WinError"}},
	{"tempfile", nil, []string{"NamedTemporaryFile", "TemporaryFile"}},
	{"hashlib", []string{"blake2s", "blake2b"}, nil},
	{"_json", []string{"make_encoder", "make_scanner"}, nil},
	{"scanner", []string{"make_scanner"}, nil},
	{"ElementTree", nil, []string{"SubElement", "Comment", "ProcessingInstruction", "XML", "XMLID"}},
	{"ImageDraw", nil, []string{"Draw"}},
	{"multiprocessing", nil, []string{"Pipe"}},
	{"win32", nil, nil},
}

func pythonModule(name []byte) wordClass {
	if bytes.HasPrefix(name, []byte("win32")) {
		name = name[:5]
	}
	for i := range pythonModules {
		if string(name) == pythonModules[i].name {
			return pyLibrary + wordClass(i)
		}
	}
	return pyMember
}

func pythonLibraryWord(module wordClass, word []byte) wordClass {
	if module < pyLibrary {
		return 0
	}
	m := &pythonModules[module-pyLibrary]
	if m.name == "win32" {
		return wordFunction
	}
	if m.name == "ctypes" && bytes.HasPrefix(word, []byte("c_")) {
		return wordType
	}
	for _, name := range m.types {
		if string(word) == name {
			return wordType
		}
	}
	for _, name := range m.functions {
		if string(word) == name {
			return wordFunction
		}
	}
	return 0
}

func (s *lexState) pythonWord(p *palette, b []byte, want wordClass) (int, ink) {
	n := jsIdent(b)
	word := b[:n]
	tail := b[n:]
	rest := tail[skipSpace(tail):]
	switch want {
	case wordFunction:
		return n, p.function
	case wordType:
		return n, p.teal
	case pyFrom:
		return n, p.fg
	}
	// The dot in "from . import name" is a relative import prefix.
	if string(word) == "import" {
		return n, p.purple
	}
	var next byte
	if len(rest) > 0 {
		next = rest[0]
	}
	if next == '.' {
		s.want = pythonModule(word)
	}
	if want >= pyLibrary {
		switch pythonLibraryWord(want, word) {
		case wordType:
			return n, p.teal
		case wordFunction:
			if next == '(' {
				return n, p.function
			}
			if pythonModules[want-pyLibrary].name != "win32" {
				return n, p.fg
			}
		}
	}
	if want != pyMember && want < pyLibrary {
		binding := next == '=' && want != pyAnnotation && !bytes.HasPrefix(rest, []byte("=="))
		// match, case and type are soft keywords. A method, binding or
		// keyword argument can use the same spelling.
		switch string(word) {
		case "match", "case":
			if want == pyStart && next != '=' && next != ':' && next != '.' {
				if i := bytes.LastIndexByte(rest, ':'); i >= 0 {
					end := rest[i+1:]
					end = end[skipSpace(end):]
					if len(end) == 0 || end[0] == '#' || next != '(' && next != '[' {
						return n, p.purple
					}
				}
			}
		case "type":
			if want == pyStart && ident(next) && bytes.IndexByte(rest, '=') >= 0 {
				s.want = wordType
				return n, p.purple
			}
			if !binding {
				return n, p.teal
			}
		default:
			switch languages[pythonCode].classify(word) {
			case wordKeyword:
				switch string(word) {
				case "def":
					s.want = wordFunction
				case "class":
					s.want = wordType
				case "from":
					if want == pyStart {
						s.want = pyFrom
					}
				}
				return n, p.purple
			case wordType:
				if !binding {
					return n, p.teal
				}
			case wordLiteral:
				return n, p.gold
			}
		}
	}
	if next == '(' && !pythonConstructor(word) {
		return n, p.function
	}
	if pythonClass(word) {
		return n, p.teal
	}
	return n, p.fg
}
