package main

import (
	"encoding/base64"
	"regexp"
	"strconv"
	"strings"

	"browser/js"
	"github.com/go-sourcemap/sourcemap"
)

// Only expose the named callbacks, never the underlying Go objects.
type bindings struct {
	vm  *js.Runtime
	obj *js.Object
}

func (b bindings) set(key string, v js.Value) {
	b.obj.DefineDataProperty(key, v, true, true, true)
}

func (b bindings) bind(key string, n int, fn func([]js.Value) (js.Value, error)) {
	b.set(key, b.vm.NewFunction(key, n, func(_ *js.Runtime, _ js.Value, a []js.Value) (js.Value, error) {
		if len(a) < n {
			return js.Undefined, b.vm.NewError(js.TypeError, "%s expects %d arguments", key, n)
		}
		return fn(a)
	}).Value())
}

func (b bindings) check(key string, fn func(string) bool) {
	b.bind(key, 1, func(a []js.Value) (js.Value, error) { return js.Bool(fn(a[0].StringValue())), nil })
}

func property(vm *js.Runtime, o *js.Object, key string) js.Value {
	v, _ := o.Get(vm, key)
	return v
}

func num[T int | uint64](n T) js.Value { return js.Number(float64(n)) }

// esbuild emits inline maps only. Never resolve a script-supplied path.
func inlineMap(src []byte) *sourcemap.Consumer {
	_, enc, ok := strings.Cut(string(src), "//# sourceMappingURL=data:application/json;base64,")
	if !ok {
		return nil
	}
	data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(enc))
	if err != nil {
		return nil
	}
	sm, _ := sourcemap.Parse("", data)
	return sm
}

var sourceFrame = regexp.MustCompile(`(extension|tests)\.js:([0-9]+):([0-9]+)`)

func (m *machine) sourceLines(stack string) string {
	return sourceFrame.ReplaceAllStringFunc(stack, func(frame string) string {
		f := strings.Split(frame, ":")
		sm := m.maps[f[0]]
		if sm == nil {
			return frame
		}
		line, _ := strconv.Atoi(f[1])
		col, _ := strconv.Atoi(f[2])
		src, _, l, c, ok := sm.Source(line, col-1)
		if !ok {
			return frame
		}
		return src + ":" + strconv.Itoa(l) + ":" + strconv.Itoa(c+1)
	})
}
