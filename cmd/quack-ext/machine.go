package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"runtime/metrics"
	"slices"
	"strings"
	"sync"
	"time"

	"browser/js"
	"github.com/go-sourcemap/sourcemap"

	"github.com/QuackEditor/Quack/internal/extbridge"
)

//go:embed runtime.js
var runtimeSource string

//go:embed testing.js
var testingSource string

const (
	callbackLimit = time.Second // of JavaScript without a break
	memoryLimit   = 256 << 20   // for all extensions of a window
	maxCalls      = 64          // without an answer, per extension
	maxTimers     = 1000
)

// Memory of the whole process. Variables so that tests can replace them.
var (
	overLimit = func() bool {
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		metrics.Read(s)
		return s[0].Value.Uint64() > memoryLimit
	}
	outOfMemory = func() { fatal("The extensions used over 256 MiB of memory") }
)

type backend func(ctx context.Context, method string, data json.RawMessage) (any, error)

// One extension with its own JavaScript engine. Only the goroutine of loop
// may touch vm and the maps.
type machine struct {
	manifest *extbridge.Manifest
	project  string
	backend  backend
	log      func(level, text string)

	ctx     context.Context
	stop    context.CancelFunc
	jobs    chan func()
	vm      *js.Runtime
	api     *js.Object // what runtime.js returns
	testing *js.Object // what testing.js returns, in a test
	mu      sync.Mutex
	closed  bool
	calls   map[uint64]context.CancelFunc
	timers  map[uint64]*time.Timer
	runs    map[uint64]func(json.RawMessage, error)
	next    uint64
	broken  error
	maps    map[string]*sourcemap.Consumer
}

func newMachine(m *extbridge.Manifest, project string, b backend, log func(level, text string)) *machine {
	ctx, stop := context.WithCancel(context.Background())
	return &machine{
		manifest: m, project: project, backend: b, log: log, ctx: ctx, stop: stop,
		jobs: make(chan func(), 256), vm: js.New(),
		calls: make(map[uint64]context.CancelFunc), timers: make(map[uint64]*time.Timer), runs: make(map[uint64]func(json.RawMessage, error)),
	}
}

func (m *machine) fail(err error) {
	m.mu.Lock()
	if m.broken == nil {
		m.broken = err
	}
	m.mu.Unlock()
}

func (m *machine) brokenErr() error {
	m.mu.Lock()
	err := m.broken
	m.mu.Unlock()
	return err
}

func (m *machine) queueRun(id uint64, done func(json.RawMessage, error)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		if m.broken != nil {
			return m.broken
		}
		return extbridge.Errorf(extbridge.Cancelled, "The extension was stopped")
	}
	m.runs[id] = done
	return nil
}

func (m *machine) finish(id uint64, data json.RawMessage, err error) {
	m.mu.Lock()
	done := m.runs[id]
	delete(m.runs, id)
	m.mu.Unlock()
	if done != nil {
		done(data, err)
	}
}

func (m *machine) loop() {
	defer func() {
		for _, t := range m.timers {
			t.Stop()
		}
		m.mu.Lock()
		m.closed = true
		err := m.broken
		if err == nil {
			err = extbridge.Errorf(extbridge.Cancelled, "The extension was stopped")
		}
		runs := m.runs
		m.runs = nil
		m.mu.Unlock()
		for _, done := range runs {
			done(nil, err)
		}
	}()
	for {
		select {
		case <-m.ctx.Done():
			return
		case job := <-m.jobs:
			if m.ctx.Err() != nil {
				return
			}
			job()
		}
	}
}

func (m *machine) post(job func()) {
	select {
	case m.jobs <- job:
	case <-m.ctx.Done():
	}
}

// Events are only hints, so a busy extension misses some.
func (m *machine) offer(job func()) {
	select {
	case m.jobs <- job:
	default:
	}
}

// Run JavaScript with a limit on its time and memory. The engine can't be
// trusted after an interruption, so that ends the extension.
func (m *machine) guard(f func() error) error {
	var mu sync.Mutex
	finished := false
	started := time.Now()
	var check *time.Timer
	mu.Lock()
	check = time.AfterFunc(25*time.Millisecond, func() {
		mu.Lock()
		defer mu.Unlock()
		if finished {
			return
		}
		if overLimit() {
			outOfMemory()
			return
		}
		if time.Since(started) > callbackLimit {
			m.vm.Interrupt("limit")
			return
		}
		check.Reset(25 * time.Millisecond)
	})
	mu.Unlock()
	err := f()
	if err == nil {
		err = m.vm.RunJobsErr()
	}
	mu.Lock()
	finished = true
	mu.Unlock()
	check.Stop()
	var interrupted *js.InterruptedError

	if !errors.As(err, &interrupted) {
		var ex *js.Exception
		if errors.As(err, &ex) {
			ex.Stack = m.sourceLines(ex.Stack)
		}
		return err
	}
	if interrupted.Reason == "limit" {
		err = extbridge.Errorf(extbridge.Failed, "The extension ran for over a second without a break")
	}
	m.fail(err)
	m.log("error", err.Error())
	m.stop()
	return err
}

func (m *machine) function(o *js.Object, name string) func(...js.Value) (js.Value, error) {
	return func(args ...js.Value) (js.Value, error) {
		f, err := o.Get(m.vm, name)
		if err != nil {
			return js.Undefined, err
		}
		return m.vm.Call(f, js.Undefined, args...)
	}
}

func (m *machine) reject(err error) js.Value {
	e := extbridge.AsError(err)
	o := bindings{m.vm, m.vm.NewObject()}
	o.set("quack", js.Bool(true))
	o.set("code", js.String(e.Code))
	o.set("message", js.String(e.Message))
	return o.obj.Value()
}

func (m *machine) native() *js.Object {
	vm := m.vm
	n := bindings{vm, vm.NewObject()}
	n.set("project", js.String(m.project))
	n.set("inlineHints", js.Bool(m.manifest.InlineHints))
	n.bind("next", 0, func([]js.Value) (js.Value, error) { m.next++; return num(m.next), nil })
	n.bind("log", 2, func(a []js.Value) (js.Value, error) {
		m.log(a[0].StringValue(), a[1].StringValue())
		return js.Undefined, nil
	})
	n.check("declared", func(id string) bool { _, ok := m.manifest.Commands[id]; return ok })
	n.check("declaredWebView", func(id string) bool { _, ok := m.manifest.WebViews[id]; return ok })
	n.check("declaredView", func(id string) bool { _, ok := m.manifest.Views[id]; return ok })
	n.check("declaredProcess", func(id string) bool { return len(m.manifest.Permissions.Processes[id]) > 0 })
	reason := func(err error) (js.Value, error) {
		if err != nil {
			return js.String(err.Error()), nil
		}
		return js.String(""), nil
	}
	n.bind("permitted", 1, func(a []js.Value) (js.Value, error) { return reason(m.allowed(a[0].StringValue())) })
	n.bind("quackCommand", 1, func(a []js.Value) (js.Value, error) {
		if err := m.manifest.Permissions.CheckCommand(a[0].StringValue()); err != nil {
			return m.reject(err), nil
		}
		return js.Null, nil
	})
	n.bind("program", 2, func(a []js.Value) (js.Value, error) {
		id := a[0].StringValue()
		if raw := a[1].StringValue(); strings.HasPrefix(raw, "[") {
			var args []string
			if json.Unmarshal([]byte(raw), &args) != nil {
				return m.reject(extbridge.Errorf(extbridge.InvalidArgument, "Invalid arguments")), nil
			}
			if _, err := m.manifest.Permissions.ExecArguments(extbridge.Exec{Program: id, Args: &args}); err != nil {
				return m.reject(err), nil
			}
			return js.Null, nil
		}
		var target *extbridge.Target
		if err := json.Unmarshal([]byte(a[1].StringValue()), &target); err != nil {
			if denied := m.manifest.Permissions.CheckExec(id); denied != nil {
				return m.reject(denied), nil
			}
			return m.reject(extbridge.Errorf(extbridge.InvalidArgument, "Invalid program target")), nil
		}
		if _, err := m.manifest.Permissions.Arguments(id, target); err != nil {
			return m.reject(err), nil
		}
		return js.Null, nil
	})
	n.bind("hostPermitted", 1, func(a []js.Value) (js.Value, error) {
		_, err := allowedURL(m.manifest, a[0].StringValue())
		return reason(err)
	})
	n.bind("accountRequest", 2, func(a []js.Value) (js.Value, error) {
		var q fetchRequest
		if err := json.Unmarshal([]byte(a[1].StringValue()), &q); err != nil {
			return reason(err)
		}
		_, err := accountRequest(m.manifest, q, a[0].StringValue())
		return reason(err)
	})
	n.bind("account", 1, func(a []js.Value) (js.Value, error) {
		v, ok := m.manifest.Permissions.Accounts[a[0].StringValue()]
		if !ok {
			return js.Null, nil
		}
		return vm.JSONParse(string(extbridge.Data(map[string]any{"server": v.Server, "write": v.Write, "apiKey": v.APIKey != nil})))
	})
	n.bind("cancel", 1, func(a []js.Value) (js.Value, error) {
		if cancel := m.calls[uint64(a[0].Float())]; cancel != nil {
			cancel()
		}
		return js.Undefined, nil
	})
	n.bind("call", 3, func(a []js.Value) (js.Value, error) {
		id, method, data := uint64(a[0].Float()), a[1].StringValue(), a[2].StringValue()
		p, resolve, reject := vm.NewPromise()
		if err := m.allowed(method); err != nil {
			reject(m.reject(err))
			return p.Value(), nil
		}
		if len(m.calls) >= maxCalls {
			reject(m.reject(extbridge.Errorf(extbridge.Busy, "Too many calls are waiting for an answer")))
			return p.Value(), nil
		}
		ctx, cancel := context.WithCancel(m.ctx)
		m.calls[id] = cancel
		go func() {
			v, err := m.backend(ctx, method, json.RawMessage(data))
			if ctx.Err() != nil {
				err = extbridge.Errorf(extbridge.Cancelled, "The operation was cancelled")
			}
			cancel()
			text := ""
			if err == nil {
				if raw, ok := v.(json.RawMessage); ok {
					text = string(raw)
				} else {
					text = string(extbridge.Data(v))
				}
			}
			m.post(func() {
				delete(m.calls, id)
				m.guard(func() error {
					if err != nil {
						reject(m.reject(err))
						return nil
					}
					resolve(js.String(text))
					return nil
				})
			})
		}()
		return p.Value(), nil
	})

	n.bind("setTimeout", 2, func(a []js.Value) (js.Value, error) {
		f, ms := a[0], a[1].Float()
		if len(m.timers) >= maxTimers {
			return js.Undefined, vm.NewError(js.TypeError, "Too many timers")
		}
		m.next++
		id := m.next
		m.timers[id] = time.AfterFunc(time.Duration(min(ms, 1<<31)*float64(time.Millisecond)), func() {
			m.post(func() {
				if m.timers[id] == nil {
					return
				}
				delete(m.timers, id)
				if err := m.guard(func() error { _, err := vm.Call(f, js.Undefined); return err }); err != nil && m.brokenErr() == nil {
					m.log("error", describe(err))
				}
			})
		})
		return num(id), nil
	})
	n.bind("clearTimeout", 1, func(a []js.Value) (js.Value, error) {
		id := uint64(a[0].Float())
		if t := m.timers[id]; t != nil {
			t.Stop()
			delete(m.timers, id)
		}

		return js.Undefined, nil
	})
	return n.obj
}

func (m *machine) allowed(method string) error {
	p := m.manifest.Permissions
	need := ""
	if strings.HasPrefix(method, "webviews.") && (m.manifest.API < 7 || len(m.manifest.WebViews) == 0) {
		return extbridge.Errorf(extbridge.PermissionDenied, "Declare WebViews with API 7")
	}
	switch method {
	case "http.image", "webviews.setTitle", "ui.showDiff":
		if m.manifest.API < 16 {
			return extbridge.Errorf(extbridge.PermissionDenied, method+" requires API 16")
		}
	case "ui.playSound":
		if m.manifest.API < 12 {
			return extbridge.Errorf(extbridge.PermissionDenied, method+" requires API 12")
		}
	case "ui.output", "view.buttons":
		if m.manifest.API < 11 {
			return extbridge.Errorf(extbridge.PermissionDenied, method+" requires API 11")
		}
	case "ui.setStatusCounts":
		if m.manifest.API < 10 || len(m.manifest.StatusBar) == 0 {
			return extbridge.Errorf(extbridge.PermissionDenied, "Declare statusBar items with API 10")
		}
	case "ui.setAnnotations":
		if m.manifest.API < 5 {
			return extbridge.Errorf(extbridge.PermissionDenied, method+" requires api 5")
		}
	case "ui.copyText", "ui.pickMany", "ui.actionPage", "documents.readSelections", "documents.replaceSelections", "documents.previewEdits", "documents.symbols", "project.diagnostics", "project.searchTextOptions", "project.searchDraftsOptions", "git.diff", "git.diffDrafts":
		if m.manifest.API < 4 {
			return extbridge.Errorf(extbridge.PermissionDenied, method+" requires api 4")
		}
	case "documents.listTabs", "documents.newDraft", "documents.insertSnippet", "project.findFiles", "project.searchText", "project.searchDrafts", "git.changes", "storage.project.get", "storage.project.set", "storage.project.remove":
		if m.manifest.API < 3 {
			return extbridge.Errorf(extbridge.PermissionDenied, method+" requires api 3")
		}
	}
	switch method {
	case "quack.prepareRun":
		if len(p.Targets) == 0 {
			need = "targets"
		}
	case "quack.format":
		if len(p.Formatters) == 0 {
			need = "formatters"
		}
	case "ui.copyText":
		if p.Clipboard != "write" {
			need = `"clipboard": "write"`
		}
	case "inlineHints.readLines", "ui.setAnnotations", "documents.readSelections", "documents.symbols", "documents.listTabs", "documents", "documents.active", "documents.read", "documents.select":
		if p.Documents == "" {
			need = `"documents": "read"`
		}
	case "documents.replaceSelections", "documents.previewEdits", "documents.newDraft", "documents.insertSnippet", "documents.edit":
		if p.Documents != "edit" {
			need = `"documents": "edit"`
		}
	case "project.diagnostics", "project.searchTextOptions", "project.searchDraftsOptions", "git.diff", "git.diffDrafts", "project.readFile", "project.findFiles", "project.searchText", "project.searchDrafts", "git.changes":
		if p.Project == "" {
			need = `"project": "read"`
		} else if (strings.HasPrefix(method, "project.searchDrafts") || method == "project.diagnostics" || method == "git.diffDrafts") && p.Documents == "" {
			need = `"documents": "read"`
		} else if strings.HasPrefix(method, "git.") && p.Git == "" {
			need = `"git": "read"`
		}
	case "git.status":
		if p.Git == "" {
			need = `"git": "read"`
		}
	case "git.checkout", "git.reviewPush":
		if p.Git != "checkout" {
			need = `"git": "checkout"`
		}
	}
	if strings.HasPrefix(method, extbridge.HostPrefix) {
		return extbridge.Errorf(extbridge.PermissionDenied, "An extension can't call this")
	}
	if need == "" {
		return nil
	}
	return extbridge.Errorf(extbridge.PermissionDenied, "Add "+need+" to permissions in quack.json")
}

// The JavaScript stack uses the lines of the TypeScript source.
func describe(err error) string {
	var e *js.Exception
	if errors.As(err, &e) {
		return e.Stack
	}
	return err.Error()
}

func (m *machine) body(name, source string, native *js.Object) (*js.Object, error) {
	f, err := m.vm.RunScript(name, "(function(native){"+source+"\n})")
	if err != nil {
		return nil, err
	}
	v, err := m.vm.Call(f, js.Undefined, native.Value())
	return v.Object(), err
}

func (m *machine) load(bundle, tests []byte) error {
	m.maps = map[string]*sourcemap.Consumer{"extension.js": inlineMap(bundle), "tests.js": inlineMap(tests)}
	return m.guard(func() error {
		vm := m.vm
		vm.SetMaxCallDepth(10000)
		vm.SetMemoryLimit(memoryLimit)
		vm.SetUnhandledRejectionHandler(func(_ *js.Object, v js.Value) { m.log("error", "Unhandled rejection: "+m.text(v)) })
		native := m.native()
		var err error
		if tests != nil {
			bindings{vm, native}.bind("searchPattern", 4, func(a []js.Value) (js.Value, error) {
				count := testSearchPattern(a[0].StringValue(), a[1].BoolValue(), a[2].BoolValue(), a[3].BoolValue())
				if count == nil {
					return js.Null, nil
				}
				return vm.NewFunction("count", 2, func(_ *js.Runtime, _ js.Value, args []js.Value) (js.Value, error) {
					if len(args) < 2 {
						return num(0), nil
					}
					return num(count(args[0].StringValue(), int(args[1].Float()))), nil
				}).Value(), nil
			})
			if m.testing, err = m.body("quack:testing", testingSource, native); err != nil {
				return err
			}
			native = property(vm, m.testing, "native").Object()
		}
		if m.api, err = m.body("quack:runtime", runtimeSource, native); err != nil {
			return err
		}
		globals := property(vm, m.api, "globals").Object()
		keys, err := globals.Keys(vm)
		if err != nil {
			return err
		}
		for _, k := range keys {
			if err := vm.Global().Set(vm, k, property(vm, globals, k)); err != nil {
				return err
			}
		}
		if tests != nil {
			if _, err = m.function(m.testing, "connect")(m.api.Value()); err != nil {
				return err
			}
		}
		exports, err := m.module("extension.js", bundle, tests != nil)
		if err != nil {
			return err
		}
		activate, err := exports.Get(vm, "activate")
		if err != nil {
			return err
		}
		if !activate.IsCallable() {
			return fmt.Errorf("%s must export a function named activate", m.manifest.Main)
		}
		v, err := vm.Call(activate, js.Undefined)
		if err != nil {
			return err
		}
		if v.IsObject() {
			if state, _ := vm.PromiseState(v.Object()); state != "" {
				return errors.New("activate must not be async. Register commands in it and do the work when they run")
			}
		}
		if tests != nil {
			_, err = m.module("tests.js", tests, true)
		}
		return err
	})
}

func (m *machine) module(name string, source []byte, tests bool) (*js.Object, error) {
	vm := m.vm
	f, err := vm.RunScript(name, "(function(module,exports,require){"+string(source)+"\n})")
	if err != nil {
		return nil, err
	}
	mod, exports := vm.NewObject(), vm.NewObject()
	if err = mod.Set(vm, "exports", exports.Value()); err != nil {
		return nil, err
	}
	require := vm.NewFunction("require", 1, func(_ *js.Runtime, _ js.Value, a []js.Value) (js.Value, error) {
		name := ""
		if len(a) > 0 {
			name = a[0].StringValue()
		}
		if name == "quack" {
			return property(vm, m.api, "modules").Object().Get(vm, "quack")
		}
		if name == "quack/test" && tests {
			return m.testing.Get(vm, "module")
		}
		return js.Undefined, vm.NewError(js.TypeError, "There is no module %s", name)
	})
	if _, err = vm.Call(f, js.Undefined, mod.Value(), exports.Value(), require.Value()); err != nil {
		return nil, err
	}
	v, err := mod.Get(vm, "exports")
	if err != nil {
		return nil, err
	}
	if !v.IsObject() {
		return nil, fmt.Errorf("%s must export an object", name)
	}
	return v.Object(), nil
}

func (m *machine) text(v js.Value) string {
	if v.IsObject() {
		if s := property(m.vm, v.Object(), "stack"); s.IsString() {
			return m.sourceLines(s.StringValue())
		}
	}
	s, _ := m.vm.ToString(v)
	return s
}

func (m *machine) settle(v js.Value, done func(json.RawMessage, error)) {
	vm := m.vm
	then := property(vm, v.Object(), "then")
	if !then.IsCallable() {
		done(nil, nil)
		return
	}
	callback := func(reject bool) js.Value {
		return vm.NewFunction("", 1, func(_ *js.Runtime, _ js.Value, args []js.Value) (js.Value, error) {
			value := js.Undefined
			if len(args) > 0 {
				value = args[0]
			}
			if !reject {
				var raw json.RawMessage
				if s := value.StringValue(); s != "" {
					raw = json.RawMessage(s)
				}
				done(raw, nil)
			} else {
				code, text := extbridge.Failed, m.text(value)
				if o := value.Object(); o != nil && property(vm, o, "name").StringValue() == "QuackError" {
					code = property(vm, o, "code").StringValue()
					text = property(vm, o, "message").StringValue()
				}
				done(nil, extbridge.Errorf(code, text))
			}
			return js.Undefined, nil
		}).Value()
	}
	if _, err := vm.Call(then, v, callback(false), callback(true)); err != nil {
		done(nil, err)
	}
}

// Run a command or a handler of a view. done is called once, also when the
// extension breaks.
func (m *machine) run(id uint64, method string, q extbridge.Run, done func(json.RawMessage, error)) {
	m.mu.Lock()
	if !m.closed {
		m.runs[id] = done
	}
	m.mu.Unlock()
	finish := func(data json.RawMessage, err error) {
		m.finish(id, data, err)
	}
	err := m.guard(func() error {
		v, err := m.function(m.api, "run")(num(id), js.String(method), js.String(string(extbridge.Data(q))))
		if err == nil {
			m.settle(v, finish)
		}
		return err
	})
	if err != nil {
		finish(nil, err)
	}
}

func (m *machine) abort(id uint64) {
	m.guard(func() error { _, err := m.function(m.api, "abort")(num(id)); return err })
}

func (m *machine) event(name string, data json.RawMessage) {
	m.guard(func() error {
		v, err := m.vm.JSONParse(string(data))
		if err != nil {
			return err
		}
		_, err = m.function(m.api, "event")(js.String(name), v)
		return err
	})
}

// Commands or views that quack.json declares but activate doesn't register.
func (m *machine) missing(kind string) (list []string) {
	var ids []string
	if kind == "command" {
		for id := range m.manifest.Commands {
			ids = append(ids, id)
		}
	} else if kind == "webview" {
		for id := range m.manifest.WebViews {
			ids = append(ids, id)
		}
	} else {
		for id := range m.manifest.Views {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		v, err := m.function(m.api, "missing")(js.String(kind), m.vm.NewArray(js.String(id)).Value())
		if err == nil && property(m.vm, v.Object(), "length").Float() > 0 {
			list = append(list, id)
		}
	}
	return list
}
