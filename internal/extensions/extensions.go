// Package extensions implements embeddable JavaScript extensions (pi
// parity, issue #87): GIF loads .js files that register custom tools via
// a small `gif` host API:
//
//	gif.extension({name: "mine"})
//	gif.registerTool({
//	  name: "double", description: "double a number",
//	  parameters: {type: "object", properties: {n: {type: "number"}}, required: ["n"]},
//	  execute: async (args) => String(args.n * 2),
//	})
//	gif.log("loaded")
//	// host tools (native registry, through the same policy gate):
//	const out = gif.tools.read_file({path: "a.go"})
//
// Execution uses goja (the same pure-Go JS engine as run_code): no
// require/import, no fs/net/process globals. Extensions are code, so
// discovery is trust-gated like hooks: user-level ~/.gif/extensions
// always load, workspace .gif/extensions only when the workspace is
// trusted, and explicit -extension paths always load (the user asked).
// Tool calls from the model go through the normal policy/checkpoint
// gate because extension execution sits below it in runAgent, and
// gif.tools.* bridge calls route back through that same gated path.
package extensions

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/dop251/goja"

	"github.com/KunjShah95/gif/internal/llm"
)

// ToolDef describes a host tool the extension bridge may call.
type ToolDef struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// Caller invokes a host tool by name with JSON arguments (the gated
// tool path in runAgent). Set via SetCaller after wiring.
type Caller func(ctx context.Context, name string, args json.RawMessage) (string, error)

// Options configures loading.
type Options struct {
	Tools   []ToolDef     // bridge catalogue for gif.tools.*
	Timeout time.Duration // per-execute cap (default 2m)
}

const defaultTimeout = 2 * time.Minute

type registeredTool struct {
	schema llm.ToolSchema
	fn     goja.Callable
}

// Extension is one loaded .js file with its registered tools. The zero
// value is not usable; construct via LoadFile/LoadFiles.
type Extension struct {
	Name string
	Path string

	vm        *goja.Runtime
	tools     map[string]*registeredTool
	order     []string
	opts      Options
	mu        sync.Mutex
	caller    Caller
	hooks     map[string][]goja.Callable
	inHook    atomic.Bool // reentrancy guard: bridge calls from a hook must not re-enter hooks
	executing atomic.Bool // true while Execute runs on this goroutine stack
	curCtx    context.Context
	logs      []string
	LoadLogs  []string
}

// LoadFile loads and runs one extension script. Load-time errors (syntax,
// registerTool misuse) are returned wrapped with the path.
func LoadFile(path string, opts Options) (*Extension, error) {
	if opts.Timeout <= 0 {
		opts.Timeout = defaultTimeout
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("extension %s: %w", path, err)
	}
	e := &Extension{Path: path, tools: map[string]*registeredTool{}, hooks: map[string][]goja.Callable{}, opts: opts}
	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	e.vm = vm

	logf := func(call goja.FunctionCall) goja.Value {
		parts := make([]string, len(call.Arguments))
		for i, a := range call.Arguments {
			parts[i] = a.String()
		}
		e.mu.Lock()
		e.logs = append(e.logs, strings.Join(parts, " "))
		e.mu.Unlock()
		return goja.Undefined()
	}
	gifObj := vm.NewObject()
	_ = gifObj.Set("log", logf)
	_ = gifObj.Set("extension", func(call goja.FunctionCall) goja.Value {
		if m, ok := call.Argument(0).Export().(map[string]any); ok {
			if n, ok := m["name"].(string); ok && n != "" {
				e.Name = n
			}
		}
		return goja.Undefined()
	})
	_ = gifObj.Set("registerTool", func(call goja.FunctionCall) goja.Value {
		e.register(call, vm)
		return goja.Undefined()
	})
	_ = gifObj.Set("on", func(call goja.FunctionCall) goja.Value {
		event := call.Argument(0).String()
		fn, ok := goja.AssertFunction(call.Argument(1))
		if !ok {
			panic(vm.NewTypeError("gif.on(" + event + "): handler must be a function"))
		}
		e.hooks[event] = append(e.hooks[event], fn)
		return goja.Undefined()
	})
	_ = gifObj.Set("onToolCall", func(call goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("gif.onToolCall: handler must be a function"))
		}
		e.hooks["tool.call"] = append(e.hooks["tool.call"], fn)
		return goja.Undefined()
	})
	_ = gifObj.Set("onSessionStart", func(call goja.FunctionCall) goja.Value {
		fn, ok := goja.AssertFunction(call.Argument(0))
		if !ok {
			panic(vm.NewTypeError("gif.onSessionStart: handler must be a function"))
		}
		e.hooks["session.start"] = append(e.hooks["session.start"], fn)
		return goja.Undefined()
	})
	toolsObj := vm.NewObject()
	for _, td := range opts.Tools {
		name := td.Name
		_ = toolsObj.Set(name, func(call goja.FunctionCall) goja.Value {
			return e.bridgeInvoke(name, call.Argument(0))
		})
	}
	_ = toolsObj.Set("call", func(call goja.FunctionCall) goja.Value {
		return e.bridgeInvoke(call.Argument(0).String(), call.Argument(1))
	})
	_ = gifObj.Set("tools", toolsObj)
	_ = vm.Set("gif", gifObj)
	console := vm.NewObject()
	_ = console.Set("log", logf)
	_ = console.Set("error", logf)
	_ = vm.Set("console", console)

	if _, err := vm.RunString(string(data)); err != nil {
		return nil, fmt.Errorf("extension %s: %s", path, jsErr(err))
	}
	if e.Name == "" {
		e.Name = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	e.LoadLogs = e.logs
	e.logs = nil
	return e, nil
}

func (e *Extension) register(call goja.FunctionCall, vm *goja.Runtime) {
	def, ok := call.Argument(0).Export().(map[string]any)
	if !ok {
		panic(vm.NewTypeError("gif.registerTool expects an object {name, description, parameters, execute}"))
	}
	name, _ := def["name"].(string)
	if strings.TrimSpace(name) == "" {
		panic(vm.NewTypeError("gif.registerTool: name is required"))
	}
	if _, dup := e.tools[name]; dup {
		panic(vm.NewTypeError("gif.registerTool: duplicate tool " + name))
	}
	execVal := call.Argument(0).ToObject(vm).Get("execute")
	fn, ok := goja.AssertFunction(execVal)
	if !ok {
		panic(vm.NewTypeError("gif.registerTool(" + name + "): execute must be a function"))
	}
	desc, _ := def["description"].(string)
	params := json.RawMessage(`{"type":"object","properties":{}}`)
	if raw, err := json.Marshal(def["parameters"]); err == nil && len(raw) > 0 && string(raw) != "null" {
		params = raw
	}
	e.tools[name] = &registeredTool{
		schema: llm.ToolSchema{Name: name, Description: desc, Parameters: params},
		fn:     fn,
	}
	e.order = append(e.order, name)
}

// bridgeInvoke runs one gif.tools.* call through the wired Caller.
// Called from inside the VM while Execute holds e.mu; it must not lock.
func (e *Extension) bridgeInvoke(name string, argv goja.Value) goja.Value {
	if e.caller == nil {
		panic(e.vm.NewGoError(fmt.Errorf("gif.tools.%s: no tool bridge wired", name)))
	}
	var raw json.RawMessage = []byte("{}")
	if argv != nil && !goja.IsUndefined(argv) && !goja.IsNull(argv) {
		b, err := json.Marshal(argv.Export())
		if err != nil {
			panic(e.vm.NewGoError(fmt.Errorf("gif.tools.%s: arguments are not JSON-serialisable: %w", name, err)))
		}
		raw = b
	}
	ctx := e.curCtx
	if ctx == nil {
		ctx = context.Background()
	}
	out, err := e.caller(ctx, name, raw)
	if err != nil {
		panic(e.vm.NewGoError(err))
	}
	return e.vm.ToValue(out)
}

// SetCaller wires the host-tool bridge (the gated tool path). Safe to
// call before runs start; blocks while a tool is executing.
func (e *Extension) SetCaller(c Caller) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.caller = c
}

// Tools returns the registered tool schemas in registration order.
func (e *Extension) Tools() []llm.ToolSchema {
	out := make([]llm.ToolSchema, 0, len(e.order))
	for _, name := range e.order {
		out = append(out, e.tools[name].schema)
	}
	return out
}

// HasTool reports whether the extension registered name.
func (e *Extension) HasTool(name string) bool {
	_, ok := e.tools[name]
	return ok
}

// Execute runs one registered tool. The VM is serialized per extension
// (goja runtimes are not goroutine-safe); concurrent calls queue.
func (e *Extension) Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	rt, ok := e.tools[name]
	if !ok {
		return "", fmt.Errorf("extension %s has no tool %q", e.Name, name)
	}
	e.logs = nil
	if e.opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.opts.Timeout)
		defer cancel()
	}
	done := make(chan struct{})
	defer close(done)
	go interruptOnDone(ctx, done, e.vm, "extension tool timed out or cancelled")
	e.curCtx = ctx
	e.executing.Store(true)
	defer func() { e.curCtx = nil; e.executing.Store(false) }()
	var argsAny any
	if len(args) > 0 {
		_ = json.Unmarshal(args, &argsAny)
	}
	val, err := rt.fn(goja.Undefined(), e.vm.ToValue(argsAny))
	if err != nil {
		return "", fmt.Errorf("extension tool %s: %s", name, jsErr(err))
	}
	if p, ok := val.Export().(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateRejected:
			return "", fmt.Errorf("extension tool %s: %s", name, p.Result().String())
		case goja.PromiseStatePending:
			return "", fmt.Errorf("extension tool %s did not finish (async extension awaiting unresolved work)", name)
		}
		val = p.Result()
	}
	result := renderResult(val)
	if len(e.logs) > 0 {
		prefix := strings.Join(e.logs, "\n")
		if result != "" {
			return prefix + "\n" + result, nil
		}
		return prefix, nil
	}
	return result, nil
}

// interruptOnDone interrupts vm when ctx is done, unless the guarded
// execution already finished (done closed). Callers defer close(done)
// before cancel(), so by the time ctx fires both may be ready and a bare
// select could pick ctx.Done() at random: the stale interrupt would then
// land in the NEXT call on this VM and fail it spuriously. Re-checking
// done after ctx.Done() makes a finished call immune.
func interruptOnDone(ctx context.Context, done <-chan struct{}, vm *goja.Runtime, msg string) {
	select {
	case <-done:
		return
	case <-ctx.Done():
	}
	select {
	case <-done:
		return
	default:
	}
	vm.Interrupt(msg)
}

func renderResult(val goja.Value) string {
	if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
		return ""
	}
	if s, ok := val.Export().(string); ok {
		return s
	}
	if b, err := json.Marshal(val.Export()); err == nil {
		return string(b)
	}
	return val.String()
}

func jsErr(err error) string {
	if ex, ok := err.(*goja.Exception); ok {
		return ex.String()
	}
	return err.Error()
}

// LoadFiles loads each path, collecting per-file warnings instead of
// failing the whole set (one bad extension must not brick startup).
func LoadFiles(paths []string, opts Options) ([]*Extension, []string) {
	var exts []*Extension
	var warnings []string
	for _, p := range paths {
		ext, err := LoadFile(p, opts)
		if err != nil {
			warnings = append(warnings, err.Error())
			continue
		}
		exts = append(exts, ext)
		for _, l := range ext.LoadLogs {
			warnings = append(warnings, fmt.Sprintf("%s: %s", ext.Name, l))
		}
	}
	return exts, warnings
}

// ExpandPaths resolves explicit -extension arguments: files as-is,
// directories contribute their *.js files (sorted).
func ExpandPaths(paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		info, err := os.Stat(p)
		if err != nil {
			return nil, fmt.Errorf("extension %s: %w", p, err)
		}
		if !info.IsDir() {
			out = append(out, p)
			continue
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return nil, fmt.Errorf("extension dir %s: %w", p, err)
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".js") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, filepath.Join(p, n))
		}
	}
	return out, nil
}

// Discover returns extension files from the user dir (~/.gif/extensions,
// always trusted) and, only when trustWorkspace, the workspace dir
// (<root>/.gif/extensions). Workspace extensions are code execution and
// follow the same trust gate as hooks.
func Discover(root, home string, trustWorkspace bool) []string {
	var dirs []string
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".gif", "extensions"))
	}
	if trustWorkspace {
		dirs = append(dirs, filepath.Join(root, ".gif", "extensions"))
	}
	var out []string
	for _, d := range dirs {
		entries, err := os.ReadDir(d)
		if err != nil {
			continue
		}
		var names []string
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(strings.ToLower(e.Name()), ".js") {
				names = append(names, e.Name())
			}
		}
		sort.Strings(names)
		for _, n := range names {
			out = append(out, filepath.Join(d, n))
		}
	}
	return out
}

func (e *Extension) callHook(ctx context.Context, fn goja.Callable, arg any) (goja.Value, error) {
	if e.opts.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, e.opts.Timeout)
		defer cancel()
	}
	done := make(chan struct{})
	defer close(done)
	go interruptOnDone(ctx, done, e.vm, "extension hook timed out or cancelled")
	e.mu.Lock()
	defer e.mu.Unlock()
	e.curCtx = ctx
	defer func() { e.curCtx = nil }()
	val, err := fn(goja.Undefined(), e.vm.ToValue(arg))
	if err != nil {
		return nil, fmt.Errorf("extension %s hook: %s", e.Name, jsErr(err))
	}
	if p, ok := val.Export().(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateRejected:
			return nil, fmt.Errorf("extension %s hook: %s", e.Name, p.Result().String())
		case goja.PromiseStatePending:
			return nil, fmt.Errorf("extension %s hook did not finish (async awaiting unresolved work)", e.Name)
		}
		val = p.Result()
	}
	return val, nil
}

// RunToolCallHooks invokes "tool.call" handlers for pending call. A handler
// may return a string or {block:true, reason:"..."} to block the call
// with that reason; anything else allows it. Reentrant calls (a hook
// calling gif.tools.*, which re-enters the tool path) skip hooks for
// this extension so handlers cannot recurse into themselves.
func (e *Extension) RunToolCallHooks(ctx context.Context, toolName string, args json.RawMessage) (string, error) {
	fns := e.hooks["tool.call"]
	if len(fns) == 0 {
		return "", nil
	}
	if e.executing.Load() {
		// Bridge-initiated call from within this extension's own tool
		// execution: hooks already ran for the outer call and re-running
		// them here would deadlock on the VM mutex.
		return "", nil
	}
	if !e.inHook.CompareAndSwap(false, true) {
		return "", nil
	}
	defer e.inHook.Store(false)
	var argsAny any
	if len(args) > 0 {
		_ = json.Unmarshal(args, &argsAny)
	}
	for _, fn := range fns {
		val, err := e.callHook(ctx, fn, map[string]any{"name": toolName, "args": argsAny})
		if err != nil {
			return "", err
		}
		if val == nil || goja.IsUndefined(val) || goja.IsNull(val) {
			continue
		}
		if s, ok := val.Export().(string); ok && s != "" {
			return s, nil
		}
		if m, ok := val.Export().(map[string]any); ok {
			if blocked, _ := m["block"].(bool); blocked {
				reason, _ := m["reason"].(string)
				if reason == "" {
					reason = "blocked by extension " + e.Name
				}
				return reason, nil
			}
		}
	}
	return "", nil
}

// SessionStart invokes "session.start" handlers once per run.
func (e *Extension) SessionStart(ctx context.Context, workspace string) error {
	for _, fn := range e.hooks["session.start"] {
		if _, err := e.callHook(ctx, fn, map[string]any{"workspace": workspace}); err != nil {
			return err
		}
	}
	return nil
}
