package main

import (
	"bytes"
	tb "github.com/QuackEditor/Quack/internal/termbridge"
)

// Parse before terminal wrapping so even a long path on a narrow terminal
// reaches Problems intact. Keep the stream and backpressure of the PTY.
type taskPTY struct {
	terminalPTY
	send  func(tb.Frame)
	line  []byte
	count int
}

func (p *taskPTY) Read(buf []byte) (int, error) {
	n, err := p.terminalPTY.Read(buf)
	data := buf[:n]
	for len(data) > 0 && p.count < 500 {
		chunk, rest, ended := bytes.Cut(data, []byte{'\n'})
		p.line = append(p.line, chunk[:min(len(chunk), 8192-len(p.line))]...)
		if ended || err != nil {
			p.flush()
		}
		data = rest
	}
	if err != nil && len(p.line) > 0 {
		p.flush()
	}
	return n, err
}
func (p *taskPTY) flush() {
	if loc, ok := tb.ParseTaskLocation(string(p.line)); ok {
		p.count++
		p.send(tb.Frame{TaskIssue: &loc})
	}
	p.line = p.line[:0]
}
