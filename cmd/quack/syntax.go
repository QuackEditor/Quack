package main

import "bytes"

type syntaxKind uint8

const (
	plainCode syntaxKind = iota
	htmlCode
	cssCode
	markdown
	jsCode
	tsCode
	jsxCode
	tsxCode
)

// Only lexical state crosses line boundaries, never text or theme colors.
type syntax struct {
	kind                          syntaxKind
	fence, linkEnd                byte
	lex                           lexState
	goTypes                       *goTypeNames
	names                         *draftNames
	fenceLen                      int
	inTag, attrValue, htmlComment bool
	quote                         byte
	style, script                 bool
	cssComment, cssValue          bool
	js                            jsState
}

// Only short lines are drawn and cached with their full text.
const syntaxLineLimit = 1024
const syntaxLookback = 8192

// Most languages only need a few lexer bytes per line. Reserve the full
// markup and JavaScript state for documents that actually use it.
const syntaxRows = 128

type syntaxCache struct {
	root   *tree
	kind   syntaxKind
	lines  [syntaxRows]int
	lex    [syntaxRows]lexState
	web    *[syntaxRows]syntax
	markup *[syntaxRows]*markupLine
	names  *draftNames
}

func (c *syntaxCache) remember(line int, s syntax) {
	i := line % syntaxRows
	c.lines[i] = line
	if c.web != nil {
		c.web[i] = s
	} else {
		c.lex[i] = s.lex
	}
}

func (kind syntaxKind) multiline() bool {
	if kind <= tsxCode {
		return kind != plainCode
	}
	l := &languages[kind]
	return l.comments.open != "" || l.flags&(backtick|tripleSingle|tripleDouble) != 0
}

func (d *document) syntaxAt(kind syntaxKind, line int, p *palette) syntax {
	if !kind.multiline() {
		d.syntax = nil
		return syntax{kind: kind}
	}
	if d.syntax == nil {
		d.syntax = &syntaxCache{}
	}
	c := d.syntax
	if c.kind != kind || c.root != d.root {
		clear(c.lines[:])
		c.markup = nil
		c.root, c.kind = d.root, kind
		if kind == rustCode || kind == cCode || kind == cppCode || kind == pythonCode {
			c.names = declarations(d.root, kind, c.names)
		} else {
			c.names = nil
		}
		if kind >= goCode {
			c.web = nil
		} else if c.web == nil {
			c.web = new([syntaxRows]syntax)
		}
	}
	s := syntax{kind: kind, names: c.names}
	if line <= 0 || line >= d.root.lines() {
		return s
	}
	if i := line % syntaxRows; c.lines[i] == line {
		if c.web != nil {
			return c.web[i]
		}
		s.lex = c.lex[i]
		return s
	}

	// Jumping to a distant page must not scan from the start of the file.
	end := d.root.start(line)
	start := max(0, end-syntaxLookback)
	b := d.root.read(start, end)
	// Replay a longer, still bounded prefix if a template or docstring
	// could have started before the lookback window.
	if start > 0 && (kind >= jsCode && kind <= tsxCode && jsMultilineTemplate(b) ||
		kind == pythonCode && pythonLongString(b)) {
		start = max(0, end-96*1024)
		b = d.root.read(start, end)
	}
	if start > 0 {
		_, b, _ = bytes.Cut(b, []byte{'\n'})
	}
	// Keep the preceding rows too, for scrolling back up.
	rowIndex := line - bytes.Count(b, []byte{'\n'})
	for len(b) > 0 {
		c.remember(rowIndex, s)
		rowIndex++
		var row []byte
		row, b, _ = bytes.Cut(b, []byte{'\n'})
		row = bytes.TrimSuffix(row, []byte{'\r'})
		if len(row) > syntaxLineLimit && s.kind != htmlCode {
			continue
		}
		// During lookback we need only the state at the next newline.
		// Markdown and web lexers have their own cross-line transitions.
		if kind >= goCode && !s.lex.mayChange(kind, row) {
			continue
		}
		s.advance(row, true)
	}
	c.remember(line, s)
	return s
}

func (s *syntax) advance(b []byte, first bool) {
	for len(b) > 0 {
		n, _ := s.next(&syntaxRoles, b, first)
		b, first = b[n:], false
	}
}

// Lexers and semantic highlighting use color roles to recognize identifiers.
// Keep those roles distinct even when a theme paints them the same color.
var syntaxRoles = palette{fg: 1, dim: 2, muted: 3, blue: 4, teal: 5, purple: 6, green: 7, gold: 8, red: 9, function: 10}

func (p *palette) syntaxColors() [11]ink {
	return [...]ink{0, p.fg, p.dim, p.muted, p.blue, p.teal, p.purple, p.green, p.gold, p.red, p.function}
}

func (s *syntax) next(p *palette, b []byte, first bool) (int, ink) {
	if first && (s.kind == markdown && !s.htmlComment || s.fence != 0) && s.markdownFence(b) {
		return len(b), p.purple
	}
	switch s.kind {
	case htmlCode:
		return s.html(p, b)
	case cssCode:
		return s.css(p, b)
	case markdown:
		return s.md(p, b, first)
	case jsCode, tsCode, jsxCode, tsxCode:
		return s.js.next(p, b, s.kind)
	case plainCode:
		if s.fence != 0 {
			return p.token(b)
		}
		return len(b), p.fg
	}
	want := s.lex.want
	n, color := s.lex.next(p, b, s.kind, first)
	if s.names != nil && ident(b[0]) {
		if first {
			want = 0
		}
		switch s.kind {
		case pythonCode:
			if want != pyMember && want < pyLibrary && want != pyFrom {
				color = s.lex.pythonColor(p, *s.names, b[:n], b[n:], color)
			}
		case rustCode:
			if want != rustMember {
				color = s.names.rustColor(p, b[:n], b[n:], color, want)
			}
		default:
			if want != cMember {
				color = s.names.cColor(p, b[:n], b[n:], color, s.kind)
			}
		}
	}
	if s.goTypes != nil && (color == p.function || want == goMethodExpr && ident(b[0])) && (*s.goTypes)[string(b[:n])] {
		if want == goMethodExpr || (first || want == 0) && goConversion(p, b[n:]) {
			color = p.teal
		}
	}
	return n, color
}

func space(c byte) bool { return c == ' ' || c == '\t' || c == '\r' }
func skipSpace(b []byte) int {
	i := 0
	for i < len(b) && space(b[i]) {
		i++
	}
	return i
}

func nameEnd(b []byte) int {
	i := 0
	for i < len(b) && (ident(b[i]) || digit(b[i]) || b[i] == '-') {
		i++
	}
	return i
}

// Markup names can include XML namespaces and JSX member expressions.
func markupNameEnd(b []byte) int {
	i := nameEnd(b)
	for i > 0 && i < len(b) && (b[i] == ':' || b[i] == '.') {
		i += 1 + nameEnd(b[i+1:])
	}
	return i
}

func commentEnd(b []byte, close string, active *bool) int {
	i := bytes.Index(b, []byte(close))
	*active = i < 0
	if i < 0 {
		return len(b)
	}
	return i + len(close)
}

// HTML and JSX attribute strings can span lines.
func attributeString(b []byte, quote *byte) int {
	i := 0
	if *quote == 0 {
		*quote, i = b[0], 1
	}
	if end := bytes.IndexByte(b[i:], *quote); end >= 0 {
		*quote = 0
		return i + end + 1
	}
	return len(b)
}

func (s *syntax) html(p *palette, b []byte) (int, ink) {
	if s.htmlComment {
		return commentEnd(b, "-->", &s.htmlComment), p.muted
	}
	if s.inTag {
		if s.quote != 0 || b[0] == '"' || b[0] == '\'' {
			s.attrValue = false
			return attributeString(b, &s.quote), p.green
		}
		switch {
		case space(b[0]):
			return skipSpace(b), p.fg
		case bytes.HasPrefix(b, []byte("/>")) || bytes.HasPrefix(b, []byte("?>")):
			s.inTag, s.attrValue, s.style, s.script = false, false, false, false
			return 2, p.purple
		case b[0] == '>':
			s.inTag, s.attrValue = false, false
			return 1, p.purple
		case b[0] == '=':
			s.attrValue = true
			return 1, p.dim
		case s.attrValue:
			s.attrValue = false
			i := 1
			for i < len(b) && !space(b[i]) && b[i] != '>' && !bytes.HasPrefix(b[i:], []byte("/>")) {
				i++
			}
			return i, p.green
		}
		return max(1, markupNameEnd(b)), p.teal
	}
	if s.style || s.script {
		if s.style && len(b) >= 7 && bytes.EqualFold(b[:7], []byte("</style")) ||
			s.script && len(b) >= 8 && bytes.EqualFold(b[:8], []byte("</script")) {
			s.style, s.script, s.cssValue, s.cssComment = false, false, false, false
			s.js = jsState{}
		} else if s.style {
			return s.css(p, b)
		} else {
			n, color := s.js.next(p, b, jsCode)
			// A line comment or string can run up to an inline end tag.
			for i := 1; i < n && i+8 <= len(b); i++ {
				if b[i] == '<' && bytes.EqualFold(b[i:i+8], []byte("</script")) {
					return i, color
				}
			}
			return n, color
		}
	}
	if bytes.HasPrefix(b, []byte("<!--")) {
		return 4 + commentEnd(b[4:], "-->", &s.htmlComment), p.muted
	}
	if b[0] == '<' && len(b) > 1 {
		i := 1
		if b[i] == '/' || b[i] == '!' || b[i] == '?' {
			i++
		}
		if n := markupNameEnd(b[i:]); n > 0 {
			s.inTag = true
			s.style = i == 1 && bytes.EqualFold(b[i:i+n], []byte("style"))
			s.script = i == 1 && bytes.EqualFold(b[i:i+n], []byte("script"))
			return i + n, p.purple
		}
	}
	return markupText(p, b, false)
}

func markupText(p *palette, b []byte, jsx bool) (int, ink) {
	if b[0] == '&' {
		i := 1
		if i < len(b) && b[i] == '#' {
			i++
		}
		if i += nameEnd(b[i:]); i < len(b) && b[i] == ';' {
			return i + 1, p.gold
		}
	}
	i := 1
	for i < len(b) && b[i] != '<' && b[i] != '&' && (!jsx || b[i] != '{') {
		i++
	}
	return i, p.fg
}

func (s *syntax) css(p *palette, b []byte) (int, ink) {
	c := b[0]
	switch {
	case s.cssComment:
		return commentEnd(b, "*/", &s.cssComment), p.muted
	case bytes.HasPrefix(b, []byte("/*")):
		return 2 + commentEnd(b[2:], "*/", &s.cssComment), p.muted
	case space(c):
		return skipSpace(b), p.fg
	case c == '"' || c == '\'':
		return p.token(b)
	case c == '{' || c == '}' || c == ';':
		s.cssValue = false
		return 1, p.dim
	case c == '@' || c == '!':
		return 1 + nameEnd(b[1:]), p.purple
	case c == '#':
		if s.cssValue {
			return 1 + nameEnd(b[1:]), p.gold
		}
		return 1 + nameEnd(b[1:]), p.blue
	case digit(c) || (c == '-' || c == '.' || c == '+') && len(b) > 1 && (digit(b[1]) || b[1] == '.'):
		i := 1
		for i < len(b) && (digit(b[i]) || b[i] == '.' || ident(b[i]) || b[i] == '%') {
			i++
		}
		return i, p.gold
	case c == '.' || c == ':' && !s.cssValue:
		return 1 + nameEnd(b[1:]), p.green
	case ident(c) || c == '-':
		i := nameEnd(b)
		if i < len(b) && b[i] == '(' {
			return i, p.function
		}
		j := i + skipSpace(b[i:])
		if !s.cssValue && j < len(b) && b[j] == ':' {
			// A brace following a:hover distinguishes a pseudo-class
			// from a declaration such as color:red.
			if k := bytes.IndexAny(b[j:], ";{}"); k < 0 || b[j+k] != '{' {
				s.cssValue = true
				return i, p.teal
			}
		}
		if bytes.HasPrefix(b, []byte("--")) {
			return i, p.teal
		}
		if s.cssValue {
			return i, p.fg
		}
		return i, p.purple
	}
	return 1, p.dim
}
