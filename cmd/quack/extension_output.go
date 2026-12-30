package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// Retain text and style changes, never glyphs or layout for an entire log.
// Work on the pipe reader ends at a bounded batch of logical lines.
const (
	outputBytes     = 1 << 20
	outputLines     = 10000
	outputRuns      = 16384
	outputLineBytes = 4096
)

type outputRequest struct {
	Run                uint64
	Name, Action, Text string
	Location           *outputLocation
}
type outputLocation struct {
	Path     string
	Position extbridge.Position
}
type outputStyle struct {
	fg, bg                       int // zero is default, 1..256 indexed, RGB above
	bold, italic, dim, underline bool
}
type outputRun struct {
	start int
	style outputStyle
}
type outputLine struct {
	text     string
	runs     []outputRun
	location *outputLocation
	cells    int
	newline  bool
}
type outputChannel struct {
	owner, name, label string
	icon               symbol
	lines              []outputLine
	bytes, runs        int
	row                position
	lastLimit          int
	report             bool // start replacements at their heading
	columns, stride    int
	base               int   // visual rows evicted from the front
	ends               []int // cumulative visual row counts including base
}

// Save only the channel identity. Output may contain sensitive program text.
type savedOutputPanel struct {
	Extension string `json:",omitempty"`
	Channel   string `json:",omitempty"`
}

type outputPanel struct {
	pending      *savedOutputPanel
	emptyRow     position // scroll position before the first channel arrives
	channels     []*outputChannel
	current      *outputChannel
	visible      bool
	anchor, head outputPoint
}
type outputPoint struct{ line, at int }

func (p *outputPanel) save() *savedOutputPanel {
	if !p.visible {
		return nil
	}
	if p.pending != nil {
		return p.pending
	}
	if p.current == nil {
		return &savedOutputPanel{}
	}
	return &savedOutputPanel{Extension: p.current.owner, Channel: p.current.name}
}

func (p *outputPanel) selectChannel(ch *outputChannel) {
	p.current, p.pending = ch, nil
}

func (s *outputStyle) sgr(raw string) {
	var p [32]int
	n := 1
	for _, c := range raw {
		switch {
		case c == ';':
			n++
			if n > len(p) {
				return
			}
		case c >= '0' && c <= '9':
			p[n-1] = p[n-1]*10 + int(c-'0')
			if p[n-1] > 255 {
				return
			}
		default:
			return
		}
	}
	for i := 0; i < n; i++ {
		v := p[i]
		switch v {
		case 0:
			*s = outputStyle{}
		case 1:
			s.bold = true
		case 2:
			s.dim = true
		case 3:
			s.italic = true
		case 4:
			s.underline = true
		case 22:
			s.bold, s.dim = false, false
		case 23:
			s.italic = false
		case 24:
			s.underline = false
		case 39:
			s.fg = 0
		case 49:
			s.bg = 0
		case 38, 48:
			var color int
			switch {
			case i+2 < n && p[i+1] == 5:
				color = p[i+2] + 1
				i += 2
			case i+4 < n && p[i+1] == 2:
				color = 1<<24 | p[i+2]<<16 | p[i+3]<<8 | p[i+4]
				i += 4
			default:
				return
			}
			if v == 38 {
				s.fg = color
			} else {
				s.bg = color
			}
		default:
			switch {
			case v >= 30 && v <= 37:
				s.fg = v - 29
			case v >= 40 && v <= 47:
				s.bg = v - 39
			case v >= 90 && v <= 97:
				s.fg = v - 81
			case v >= 100 && v <= 107:
				s.bg = v - 91
			}
		}
	}
}

// Accept only graphic rendition. Never interpret cursor, clipboard, hyperlink
// or other terminal controls, including inside output from a child process.
func (s *outputStyle) escape(text string) string {
	if text == "" {
		return ""
	}
	switch text[0] {
	case '[':
		for i := 1; i < len(text); i++ {
			if text[i] >= 0x40 && text[i] <= 0x7e {
				if text[i] == 'm' {
					s.sgr(text[1:i])
				}
				return text[i+1:]
			}
		}
	case ']', 'P', '^', '_', 'X':
		for i := 1; i < len(text); i++ {
			if text[i] == 7 {
				return text[i+1:]
			}
			if text[i] == '\\' && text[i-1] == 27 {
				return text[i+1:]
			}
		}
	default:
		if text[0] >= 128 {
			return text
		}
		return text[1:]
	}
	return ""
}

func parseOutput(text string, loc *outputLocation) []outputLine {
	var lines []outputLine
	var style, last outputStyle
	var line outputLine
	var buf strings.Builder
	count := 0
	finish := func(newline bool) {
		line.text, line.location, line.newline = buf.String(), loc, newline
		line.cells = displayCells([]byte(line.text), 4)
		if len(lines) == 2*outputLines {
			copy(lines, lines[outputLines:])
			clear(lines[outputLines:])
			lines = lines[:outputLines]
		}
		lines = append(lines, line)
		buf.Reset()
		line = outputLine{}
		last = outputStyle{}
	}
	for len(text) > 0 {
		c, n := utf8.DecodeRuneInString(text)
		text = text[n:]
		if c == 27 {
			text = style.escape(text)
			continue
		}
		if c == '\n' {
			finish(true)
			continue
		}
		if c < ' ' && c != '\t' || c >= 127 && c <= 159 {
			continue
		}
		if buf.Len()+n > outputLineBytes {
			finish(false)
		}
		if style != last && count < outputRuns {
			line.runs = append(line.runs, outputRun{buf.Len(), style})
			last = style
			count++
		}
		buf.WriteRune(c)
	}
	if buf.Len() > 0 {
		finish(false)
	}
	return lines[max(0, len(lines)-outputLines-1):]
}

func (c *extensionClient) outputRequest(m extbridge.Message) func(*app) {
	var q outputRequest
	reject := func(msg string) func(*app) {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.InvalidArgument, msg))
		return nil
	}
	if json.Unmarshal(m.Data, &q) != nil || q.Name == "" || q.Name != extensionText(q.Name, 40) {
		return reject("Invalid output channel")
	}
	if len(q.Text) > extbridge.MaxPage {
		c.reply(m.ID, nil, extbridge.Errorf(extbridge.TooLarge, "Write up to 256 KiB at a time"))
		return nil
	}
	if loc := q.Location; loc != nil {
		p := loc.Position
		if loc.Path == "" || len(loc.Path) > 4096 || strings.ContainsAny(loc.Path, "\x00\r\n") || p.Line < 0 || p.Character < 0 || p.Line > 1<<30 || p.Character > 1<<30 {
			return reject("Invalid output location")
		}
	}
	// Large batches share the page slot, so a busy producer cannot
	// fill every inbox slot with thousands of decoded rows.
	large := len(q.Text) > 4096
	var lines []outputLine
	switch q.Action {
	case "append", "replace":
		if large {
			select {
			case c.page <- struct{}{}:
			case <-c.ctx.Done():
				return nil
			}
		}
		lines = parseOutput(q.Text, q.Location)
	case "show", "clear":
	default:
		return reject("Unknown output action")
	}
	return func(a *app) {
		if large && (q.Action == "append" || q.Action == "replace") {
			<-c.page
		}
		r := c.runOf(a, m, q.Run)
		if r == nil {
			return
		}
		if r.ext.API < 11 {
			reject("Output requires API 11")
			return
		}
		if q.Action == "show" && !c.inPlace(a, r, m.ID) {
			return
		}
		if loc := q.Location; loc != nil {
			loc.Path = problemFile(a.root, loc.Path)
			if !extensionPath(loc.Path) {
				loc.Path = ""
			}
		}
		panel := &a.session.logs
		ch := panel.channel(r.ext, q.Name)
		if ch == nil {
			c.reply(m.ID, nil, extbridge.Errorf(extbridge.TooLarge, "Too many output channels"))
			return
		}
		switch q.Action {
		case "show":
			if a.drag == "outputSelect" {
				a.drag = ""
			}
			panel.selectChannel(ch)
			a.showOutputPanel(true)
		default:
			if q.Action != "append" {
				ch.clear()
			}
			ch.add(lines)
			if q.Action == "replace" {
				ch.report = true
			}
			a.outputChanged(ch)
		}
		c.reply(m.ID, nil, nil)
	}
}

func (a *app) outputChanged(ch *outputChannel) {
	if a.logs.current == ch && a.logs.visible {
		if a.drag == "outputSelect" {
			a.drag = ""
		}
		a.paint = true
	}
}

func (p *outputPanel) channel(ext *installedExtension, name string) *outputChannel {
	n := 0
	for _, ch := range p.channels {
		if ch.owner == ext.ID {
			if ch.name == name {
				return ch
			}
			n++
		}
	}
	if n >= 8 || len(p.channels) >= 16 {
		return nil
	}
	label := ext.Name
	icon := iconOutput
	if name != label {
		label += " · " + name
	} else if id := ext.viewIconName(); id != "" {
		if _, ok := viewIcons[id]; ok {
			icon = viewButtonIcon(id)
		}
	}
	ch := &outputChannel{owner: ext.ID, name: name, label: label, icon: icon}
	p.channels = append(p.channels, ch)
	// Use the first available channel until the saved one appears. An
	// explicit selection or show request cancels the pending restore.
	if p.pending != nil && p.pending.Extension == ext.ID && p.pending.Channel == name {
		p.selectChannel(ch)
	} else if p.current == nil {
		p.current = ch
	}
	return ch
}

func (ch *outputChannel) clear() {
	*ch = outputChannel{owner: ch.owner, name: ch.name, label: ch.label, icon: ch.icon}
}

func (ch *outputChannel) add(lines []outputLine) {
	if len(lines) == 0 {
		return
	}
	if len(lines) > outputLines {
		ch.clear()
		lines = lines[len(lines)-outputLines:]
	}
	// Append fragments of a single line without touching earlier rows.
	if n := len(ch.lines); n > 0 {
		tail, first := &ch.lines[n-1], &lines[0]
		if !tail.newline && len(tail.text)+len(first.text) <= outputLineBytes && len(tail.runs)+len(first.runs) < 1024 {
			start := len(tail.text)
			if len(tail.runs) > 0 && (len(first.runs) == 0 || first.runs[0].start > 0) {
				tail.runs = append(tail.runs, outputRun{start: start})
				ch.runs++
			}
			for _, r := range first.runs {
				r.start += start
				tail.runs = append(tail.runs, r)
			}
			tail.text += first.text
			if start > 0 && len(first.text) > 0 && first.text[0] >= utf8.RuneSelf {
				// A combining mark can extend the last cell of the previous write.
				tail.cells = displayCells([]byte(tail.text), 4)
			} else {
				tail.cells += first.cells
			}
			tail.newline = first.newline
			ch.bytes += len(first.text)
			ch.runs += len(first.runs)
			lines = lines[1:]
			if len(ch.ends) == n {
				ch.ends = ch.ends[:n-1]
			}
		}
	}
	for _, l := range lines {
		ch.bytes += len(l.text)
		ch.runs += len(l.runs)
	}
	ch.lines = append(ch.lines, lines...)
	dropped := 0
	for len(ch.lines) > outputLines || ch.bytes > outputBytes || ch.runs > outputRuns {
		l := &ch.lines[0]
		ch.bytes -= len(l.text)
		ch.runs -= len(l.runs)
		if len(ch.ends) > 0 {
			dropped += ch.ends[0] - ch.base
			ch.base = ch.ends[0]
			ch.ends = ch.ends[1:]
		} else {
			dropped += l.height(ch.columns)
		}
		*l = outputLine{}
		ch.lines = ch.lines[1:]
	}
	if dropped > 0 {
		// Move both the viewport and its previous bottom by the eviction.
		ch.row = max(0, ch.row-position(dropped))
		ch.lastLimit = max(0, ch.lastLimit-dropped*ch.stride)
	}
}

func (l outputLine) height(columns int) int { return max(1, (l.cells+columns-1)/max(1, columns)) }

func (ch *outputChannel) layout(columns int) int {
	if columns != ch.columns {
		ch.columns, ch.base = columns, 0
		ch.ends = ch.ends[:0]
	}
	rows := ch.base
	if len(ch.ends) > 0 {
		rows = ch.ends[len(ch.ends)-1]
	}
	for _, l := range ch.lines[len(ch.ends):] {
		rows += l.height(columns)
		ch.ends = append(ch.ends, rows)
	}
	return rows - ch.base
}

func (p *palette) outputColor(index int) ink {
	if index > 256 {
		return ink(index & 0xffffff)
	}
	if index <= 0 {
		return p.fg
	}
	i := index - 1
	if i < 16 {
		return [...]ink{0x151515, p.red, p.gitNew, p.gold, p.blue, p.purple, p.teal, p.fg, p.dim, 0xff6565, 0x70dc82, 0xffda73, 0x799aff, 0xf182de, 0x60dbd7, 0xffffff}[i]
	}
	if i >= 232 {
		return ink((8 + 10*(i-232)) * 0x010101)
	}
	component := func(n int) int {
		if n%6 == 0 {
			return 0
		}
		return 55 + (n%6)*40
	}
	i -= 16
	return ink(component(i/36)<<16 | component(i/6)<<8 | component(i))
}

func (a *app) outputJump(loc *outputLocation) {
	if loc != nil && loc.Path != "" {
		a.openExtensionLocation(filepath.Clean(loc.Path), &loc.Position)
	}
}
