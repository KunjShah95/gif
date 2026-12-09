// Package ptc implements programmatic tool calling (MiniMax Code report
// §3.3): instead of one model round trip per tool call, the model writes a
// short JavaScript body for run_code that calls tools.* itself, batches
// parallel reads and filters big outputs *inside* the program, and returns
// only the distilled result. That removes the repeated re-reading of cached
// context that dominates agent cost (the report measures −23% tokens and −28%
// requests on coding tasks).
//
// Safety model: the program runs in a pure-Go JS interpreter with no
// filesystem, network, process or module access. Every tools.* call is
// executed by the host callback, which is the SAME gated path as a direct
// tool call (policy, approval, checkpointing, audit). Failures come back as
// values ({ok:false,error}) instead of exceptions, so one failed call does
// not discard its siblings' results.
package ptc

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/KunjShah95/gif/internal/llm"

	"github.com/dop251/goja"
)

// Host executes one tool call through the normal gated path.
type Host func(ctx context.Context, name string, args json.RawMessage) (string, error)

// Runner runs programs against a fixed tool set.
type Runner struct {
	Tools     []llm.ToolSchema // callable from programs
	Call      Host
	Timeout   time.Duration // wall clock for the whole program (default 120s)
	MaxCalls  int           // tool calls per program (default 200)
	MaxOutput int           // result/log characters returned (default 20000)
}

var ident = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Result of one tool call as seen by the program.
type callResult struct {
	OK     bool   `json:"ok"`
	Result string `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Run executes the program body. `return v` yields the program result;
// print()/console.log() output is returned too.
func (r Runner) Run(ctx context.Context, code string) (string, error) {
	if strings.TrimSpace(code) == "" {
		return "", fmt.Errorf("run_code needs a non-empty program")
	}
	if r.Timeout <= 0 {
		r.Timeout = 120 * time.Second
	}
	if r.MaxCalls <= 0 {
		r.MaxCalls = 200
	}
	if r.MaxOutput <= 0 {
		r.MaxOutput = 20000
	}
	ctx, cancel := context.WithTimeout(ctx, r.Timeout)
	defer cancel()

	vm := goja.New()
	vm.SetFieldNameMapper(goja.TagFieldNameMapper("json", true))
	var logs []string
	logf := func(call goja.FunctionCall) goja.Value {
		parts := make([]string, len(call.Arguments))
		for i, a := range call.Arguments {
			parts[i] = render(a)
		}
		logs = append(logs, strings.Join(parts, " "))
		return goja.Undefined()
	}
	_ = vm.Set("print", logf)
	console := vm.NewObject()
	_ = console.Set("log", logf)
	_ = console.Set("error", logf)
	_ = vm.Set("console", console)

	var mu sync.Mutex
	calls := 0
	allowed := map[string]bool{}
	for _, t := range r.Tools {
		allowed[t.Name] = true
	}
	invoke := func(name string, argv goja.Value) callResult {
		mu.Lock()
		calls++
		n := calls
		mu.Unlock()
		if n > r.MaxCalls {
			return callResult{Error: fmt.Sprintf("tool call limit (%d) reached for this program", r.MaxCalls)}
		}
		if !allowed[name] {
			return callResult{Error: "unknown or unavailable tool " + name}
		}
		var raw json.RawMessage = []byte("{}")
		if argv != nil && !goja.IsUndefined(argv) && !goja.IsNull(argv) {
			b, err := json.Marshal(argv.Export())
			if err != nil {
				return callResult{Error: "arguments are not JSON-serialisable: " + err.Error()}
			}
			raw = b
		}
		out, err := r.Call(ctx, name, raw)
		if err != nil {
			return callResult{Error: err.Error(), Result: out}
		}
		return callResult{OK: true, Result: out}
	}
	toolsObj := vm.NewObject()
	for _, t := range r.Tools {
		name := t.Name
		_ = toolsObj.Set(name, func(call goja.FunctionCall) goja.Value {
			return vm.ToValue(invoke(name, call.Argument(0)))
		})
	}
	// tools.call("name", args) for names that are not valid identifiers.
	_ = toolsObj.Set("call", func(call goja.FunctionCall) goja.Value {
		return vm.ToValue(invoke(call.Argument(0).String(), call.Argument(1)))
	})
	// tools.parallel([["read_file",{path:"a"}], ["read_file",{path:"b"}]])
	// runs independent calls concurrently (the host serialises what it must).
	_ = toolsObj.Set("parallel", func(call goja.FunctionCall) goja.Value {
		var specs [][]any
		b, _ := json.Marshal(call.Argument(0).Export())
		if err := json.Unmarshal(b, &specs); err != nil {
			panic(vm.NewTypeError("tools.parallel expects [[name, args], ...]"))
		}
		type job struct {
			name string
			args goja.Value
		}
		out := make([]callResult, len(specs))
		var wg sync.WaitGroup
		for i, sp := range specs {
			if len(sp) == 0 {
				out[i] = callResult{Error: "empty call spec"}
				continue
			}
			name, _ := sp[0].(string)
			var raw json.RawMessage = []byte("{}")
			if len(sp) > 1 {
				raw, _ = json.Marshal(sp[1])
			}
			wg.Add(1)
			go func(i int, name string, raw json.RawMessage) {
				defer wg.Done()
				mu.Lock()
				calls++
				n := calls
				mu.Unlock()
				switch {
				case n > r.MaxCalls:
					out[i] = callResult{Error: fmt.Sprintf("tool call limit (%d) reached for this program", r.MaxCalls)}
				case !allowed[name]:
					out[i] = callResult{Error: "unknown or unavailable tool " + name}
				default:
					res, err := r.Call(ctx, name, raw)
					if err != nil {
						out[i] = callResult{Error: err.Error(), Result: res}
					} else {
						out[i] = callResult{OK: true, Result: res}
					}
				}
			}(i, name, raw)
		}
		wg.Wait()
		return vm.ToValue(out)
	})
	_ = vm.Set("tools", toolsObj)

	// Hard stop for runaway loops: interrupt the VM when the deadline hits.
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt("program timed out or was cancelled")
		case <-done:
		}
	}()

	val, err := vm.RunString("(async function(){\n" + code + "\n})()")
	if err != nil {
		return trim(strings.Join(logs, "\n"), r.MaxOutput), fmt.Errorf("program error: %s", jsErr(err))
	}
	// Settle the async wrapper (all tool calls are synchronous host calls, so
	// the promise is already resolved or rejected here).
	if p, ok := val.Export().(*goja.Promise); ok {
		switch p.State() {
		case goja.PromiseStateRejected:
			return trim(strings.Join(logs, "\n"), r.MaxOutput), fmt.Errorf("program error: %s", p.Result().String())
		case goja.PromiseStatePending:
			return trim(strings.Join(logs, "\n"), r.MaxOutput), fmt.Errorf("program did not finish (awaiting something that never resolves)")
		}
		val = p.Result()
	}
	var out strings.Builder
	if len(logs) > 0 {
		out.WriteString(strings.Join(logs, "\n"))
	}
	if val != nil && !goja.IsUndefined(val) && !goja.IsNull(val) {
		if out.Len() > 0 {
			out.WriteString("\n")
		}
		out.WriteString("result: " + render(val))
	}
	if out.Len() == 0 {
		out.WriteString("(program finished with no output: use return or print)")
	}
	return trim(out.String(), r.MaxOutput), nil
}

func jsErr(err error) string {
	if ex, ok := err.(*goja.Exception); ok {
		return ex.String()
	}
	return err.Error()
}

func render(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) {
		return "undefined"
	}
	exp := v.Export()
	switch t := exp.(type) {
	case string:
		return t
	case map[string]any, []any, []callResult:
		b, err := json.Marshal(t)
		if err == nil {
			return string(b)
		}
	}
	b, err := json.Marshal(exp)
	if err != nil {
		return v.String()
	}
	return string(b)
}

// trim keeps the head and tail of long output (the middle is the part least
// likely to matter, and the model can re-run with a narrower filter).
func trim(s string, max int) string {
	if len(s) <= max {
		return s
	}
	h := max * 2 / 3
	return s[:h] + fmt.Sprintf("\n…[%d chars omitted — filter inside the program to keep only what you need]…\n", len(s)-max) + s[len(s)-(max-h):]
}

// Signatures renders compact TypeScript-style signatures for run_code's
// description, so the model learns the API without the full JSON Schemas.
func Signatures(ts []llm.ToolSchema) string {
	sorted := append([]llm.ToolSchema{}, ts...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	var b strings.Builder
	for _, t := range sorted {
		call := "tools." + t.Name
		if !ident.MatchString(t.Name) {
			call = fmt.Sprintf("tools.call(%q, …)", t.Name)
		}
		desc := strings.Join(strings.Fields(t.Description), " ")
		if len(desc) > 90 {
			desc = desc[:90] + "…"
		}
		fmt.Fprintf(&b, "%s(%s) // %s\n", call, argType(t.Parameters), desc)
	}
	return strings.TrimRight(b.String(), "\n")
}

func argType(raw json.RawMessage) string {
	var s struct {
		Properties map[string]struct {
			Type string `json:"type"`
			Enum []any  `json:"enum"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if json.Unmarshal(raw, &s) != nil || len(s.Properties) == 0 {
		return "{}"
	}
	req := map[string]bool{}
	for _, r := range s.Required {
		req[r] = true
	}
	var keys []string
	for k := range s.Properties {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		ty := s.Properties[k].Type
		if ty == "" {
			ty = "any"
		}
		opt := "?"
		if req[k] {
			opt = ""
		}
		parts = append(parts, k+opt+": "+ty)
	}
	return "{" + strings.Join(parts, ", ") + "}"
}

// Schema is the run_code tool advertised to the model.
func Schema(callable []llm.ToolSchema) llm.ToolSchema {
	return llm.ToolSchema{
		Name: "run_code",
		Description: "Run a short JavaScript program that calls tools. Use it to batch several tool calls and filter large outputs BEFORE they enter your context: read many files with tools.parallel, grep/slice results in JS, and return only the distilled answer. " +
			"Each tools.X(args) returns {ok, result|error} and never throws. `return` a value or use print(). No filesystem/network/process access except through tools. Limits: 200 calls, 120s.\n" +
			"tools.parallel([[\"read_file\",{path:\"a\"}],[\"read_file\",{path:\"b\"}]]) → array of results. Available tools:\n" + Signatures(callable),
		Parameters: json.RawMessage(`{"type":"object","properties":{"code":{"type":"string","description":"JavaScript function body; may use await and return"}},"required":["code"]}`),
	}
}
