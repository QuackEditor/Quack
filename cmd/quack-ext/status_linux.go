package main

import (
	"encoding/json"
	"maps"
	"net"
	"os"
	"path/filepath"

	"github.com/QuackEditor/Quack/internal/extbridge"
	"github.com/dop251/goja"
)

// Only the adapter writes the private marker file. Observers receive counts,
// never the keys, revisions or program I/O. They have no effect on lifetime.
type workerStatus struct {
	saved    extbridge.StatusMarkers
	counts   extbridge.StatusCounts
	watchers map[*net.UnixConn]chan string
}

func (s *workerStatus) install(cfg extbridge.Background, vm *goja.Runtime, port *goja.Object) {
	s.saved = extbridge.ReadStatus(cfg.StatusFile, cfg.StatusBar)
	s.counts = s.saved.Counts()
	s.watchers = make(map[*net.UnixConn]chan string)
	port.Set("savedStatus", func(id string) map[string]string { return maps.Clone(s.saved[id]) })
	port.Set("setStatus", func(v goja.Value) bool {
		raw, err := json.Marshal(v)
		var update map[string]json.RawMessage
		if err != nil || len(raw) > extbridge.MaxText || json.Unmarshal(raw, &update) != nil || update == nil {
			panic(vm.NewTypeError("Expected a map of status items"))
		}
		counts := maps.Clone(s.counts)
		saved := maps.Clone(s.saved)
		dirty := false
		for id, value := range update {
			item, ok := cfg.StatusBar[id]
			if !ok {
				panic(vm.NewTypeError("Undeclared background status item %s", id))
			}
			if item.Persistent {
				var keys map[string]string
				if json.Unmarshal(value, &keys) != nil || keys == nil {
					panic(vm.NewTypeError("Expected a map of keys to revisions"))
				}
				for key, rev := range keys {
					if key == "" || len(key) > 128 || rev == "" || len(rev) > 128 {
						panic(vm.NewTypeError("Expected keys and revisions of 1 to 128 bytes"))
					}
				}
				counts[id] = len(keys)
				if !maps.Equal(keys, saved[id]) {
					dirty = true
					saved[id] = keys
				}
			} else {
				var n int
				if string(value) == "null" || json.Unmarshal(value, &n) != nil || n < 0 || n > 999999 {
					panic(vm.NewTypeError("Expected a count from 0 to 999999"))
				}
				counts[id] = n
			}
		}
		ok := true
		if dirty {
			b := extbridge.Data(saved)
			path := cfg.StatusFile
			ok = path != "" && len(b) <= extbridge.MaxText && os.MkdirAll(filepath.Dir(path), 0700) == nil && replaceFile(path, b) == nil
			if ok {
				s.saved = saved
			}
		}
		if !maps.Equal(counts, s.counts) {
			s.counts = counts
			line := string(extbridge.Data(counts))
			for _, ch := range s.watchers {
				// Keep at most the latest snapshot while the editor is stalled.
				select {
				case <-ch:
				default:
				}
				ch <- line
			}
		}
		return ok
	})
}

func (s *workerStatus) watch(c *net.UnixConn) {
	ch := make(chan string, 1)
	s.watchers[c] = ch
	ch <- string(extbridge.Data(s.counts))
	go writeBackground(c, ch)
}

func (s *workerStatus) unwatch(c *net.UnixConn) {
	close(s.watchers[c])
	delete(s.watchers, c)
	c.Close()
}

func (s *workerStatus) close() {
	for c := range s.watchers {
		s.unwatch(c)
	}
}
