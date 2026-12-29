package main

import (
	"bytes"
	"sync/atomic"
	"time"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

// Each batch answers one call. Wait for the consumer to request the next
// batch before reading more, so a noisy child cannot flood the host or UI.
type programStream struct {
	data chan []byte
	next chan struct{}
	call atomic.Uint64
	halt <-chan struct{}
}

func (s *programStream) Write(b []byte) (int, error) {
	n := len(b)
	for len(b) > 0 {
		size := min(len(b), 32<<10)
		select {
		case s.data <- bytes.Clone(b[:size]):
		case <-s.halt:
			return n, nil
		}
		b = b[size:]
	}
	return n, nil
}

func (c *extensionClient) readProgram(a *app, m extbridge.Message, run, stream uint64, stop bool) {
	r := c.runOf(a, m, run)
	if r == nil {
		return
	}
	list := a.extensions.programs.pick(func(p *extensionProgram) bool {
		return p.run == r && p.call == stream && p.stream != nil
	})
	for _, p := range list {
		s := p.stream
		if m.ID == 0 || s.call.Load() != 0 {
			break
		}
		if stop {
			go p.stop(programGrace)
			c.reply(m.ID, nil, nil)
		} else {
			s.call.Store(m.ID)
			s.next <- struct{}{}
		}
		return
	}
	c.reply(m.ID, nil, extbridge.Errorf(extbridge.Cancelled, "The output stream ended"))
}

// call is zero between a batch and its acknowledgement. Only the UI
// accepts acknowledgements and the pump consumes one before sending again.
func (s *programStream) pump(c *extensionClient, id uint64) (truncated bool) {
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	var buf []byte
	flush := func(n int) bool {
		if n == 0 {
			return true
		}
		text := (&programOutput{text: buf[:n]}).String()
		buf = append(buf[:0], buf[n:]...)
		call := s.call.Swap(0)
		c.reply(call, map[string]any{"stream": id, "text": text}, nil)
		select {
		case <-s.next:
			return true
		case <-s.halt:
			return false
		}
	}
	skipping := false
	for {
		select {
		case <-s.halt:
			return
		case <-tick.C:
			if !flush(bytes.LastIndexByte(buf, '\n') + 1) {
				return
			}
		case b, ok := <-s.data:
			if !ok {
				flush(len(buf))
				return
			}
			if skipping {
				i := bytes.IndexByte(b, '\n')
				if i < 0 {
					continue
				}
				b = b[i+1:]
				skipping = false
			}
			buf = append(buf, b...)
			if len(buf) >= 64<<10 {
				if !flush(bytes.LastIndexByte(buf, '\n') + 1) {
					return
				}
				if len(buf) > extbridge.MaxPage {
					buf = nil
					skipping, truncated = true, true
				}
			}
		}
	}
}
