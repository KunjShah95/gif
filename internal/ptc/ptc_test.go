package ptc

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/KunjShah95/gif/internal/llm"
)

func tool(name string) llm.ToolSchema {
	return llm.ToolSchema{Name: name, Description: "tool " + name, Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"n":{"type":"integer"}},"required":["path"]}`)}
}

func runner(host Host) Runner {
	return Runner{Tools: []llm.ToolSchema{tool("read_file"), tool("search"), tool("web-fetch")}, Call: host}
}

func echo(ctx context.Context, name string, args json.RawMessage) (string, error) {
	var a map[string]any
	_ = json.Unmarshal(args, &a)
	if a["path"] == "missing" {
		return "", fmt.Errorf("no such file")
	}
	return fmt.Sprintf("%s:%v", name, a["path"]), nil
}

func TestSequentialBatchFilterAndReturn(t *testing.T) {
	out, err := runner(echo).Run(context.Background(), `
		const a = tools.read_file({path: "a.go"});
		const b = tools.read_file({path: "b.go"});
		return [a.result, b.result].filter(x => x.includes("b")).join(",");`)
	if err != nil || out != "result: read_file:b.go" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestErrorsAreValuesNotExceptions(t *testing.T) {
	out, err := runner(echo).Run(context.Background(), `
		const rs = [tools.read_file({path:"ok"}), tools.read_file({path:"missing"}), tools.read_file({path:"also-ok"})];
		return rs.map(r => r.ok ? "ok" : "ERR:" + r.error).join("|");`)
	if err != nil || out != "result: ok|ERR:no such file|ok" {
		t.Fatalf("one failed call must not discard siblings: %q %v", out, err)
	}
}

func TestParallelAndAsyncAwait(t *testing.T) {
	var inflight, peak int32
	host := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		n := atomic.AddInt32(&inflight, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
				break
			}
		}
		time.Sleep(30 * time.Millisecond)
		atomic.AddInt32(&inflight, -1)
		return "x", nil
	}
	out, err := runner(host).Run(context.Background(), `
		const rs = await tools.parallel([["read_file",{path:"1"}],["read_file",{path:"2"}],["search",{path:"3"}],["nope",{}]]);
		return rs.map(r => r.ok).join(",");`)
	if err != nil || out != "result: true,true,true,false" {
		t.Fatalf("%q %v", out, err)
	}
	if atomic.LoadInt32(&peak) < 2 {
		t.Fatal("tools.parallel must run calls concurrently")
	}
}

func TestToolCallWithNonIdentifierName(t *testing.T) {
	out, err := runner(echo).Run(context.Background(), `return tools.call("web-fetch", {path:"u"}).result`)
	if err != nil || out != "result: web-fetch:u" {
		t.Fatalf("%q %v", out, err)
	}
}

func TestSandboxHasNoAmbientAuthority(t *testing.T) {
	for _, js := range []string{
		`return typeof process`, `return typeof require`, `return typeof fetch`,
		`return typeof XMLHttpRequest`, `return typeof globalThis.fs`, `return typeof Deno`,
	} {
		out, err := runner(echo).Run(context.Background(), js)
		if err != nil || out != "result: undefined" {
			t.Fatalf("%s → %q %v (sandbox must not expose it)", js, out, err)
		}
	}
	// unknown tools are refused by name, not executed
	out, _ := runner(echo).Run(context.Background(), `return tools.call("run_command", {command:"rm -rf /"}).error`)
	if !strings.Contains(out, "unknown or unavailable tool") {
		t.Fatalf("%q", out)
	}
}

func TestTimeoutStopsRunawayLoops(t *testing.T) {
	r := runner(echo)
	r.Timeout = 150 * time.Millisecond
	start := time.Now()
	_, err := r.Run(context.Background(), `while(true){}`)
	if err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("infinite loop must be interrupted promptly: err=%v after %v", err, time.Since(start))
	}
}

func TestCallLimitAndOutputTrim(t *testing.T) {
	r := runner(echo)
	r.MaxCalls = 3
	out, _ := r.Run(context.Background(), `let n=0; for (let i=0;i<10;i++){ if(tools.read_file({path:"p"}).ok) n++ } return n`)
	if out != "result: 3" {
		t.Fatalf("call cap must hold: %q", out)
	}
	r = runner(echo)
	r.MaxOutput = 200
	out, _ = r.Run(context.Background(), `return "z".repeat(5000)`)
	if len(out) > 400 || !strings.Contains(out, "omitted") {
		t.Fatalf("long output must be head+tail trimmed (%d chars)", len(out))
	}
}

func TestErrorsAndPrint(t *testing.T) {
	_, err := runner(echo).Run(context.Background(), `throw new Error("boom")`)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("%v", err)
	}
	if _, err := runner(echo).Run(context.Background(), `syntax error here ((`); err == nil {
		t.Fatal("syntax errors must be reported")
	}
	out, _ := runner(echo).Run(context.Background(), `print("hello", 1+1); console.log({a:1}); return 7`)
	if out != "hello 2\n{\"a\":1}\nresult: 7" {
		t.Fatalf("%q", out)
	}
	if _, err := runner(echo).Run(context.Background(), "  "); err == nil {
		t.Fatal("empty program")
	}
}

func TestSignaturesAreCompact(t *testing.T) {
	s := Signatures([]llm.ToolSchema{tool("read_file"), tool("web-fetch")})
	if !strings.Contains(s, "tools.read_file({n?: number, path: string})") || !strings.Contains(s, `tools.call("web-fetch", …)`) {
		t.Fatalf("%s", s)
	}
	full := len(tool("read_file").Parameters) + len(tool("read_file").Description)
	if len(strings.Split(s, "\n")[0]) > full+40 {
		t.Fatal("signature should not be bigger than the JSON schema")
	}
	if sc := Schema([]llm.ToolSchema{tool("read_file")}); sc.Name != "run_code" || !strings.Contains(sc.Description, "tools.parallel") {
		t.Fatal("schema")
	}
}

func TestSignaturesAreTypedFromJSONSchema(t *testing.T) {
	sch := llm.ToolSchema{Name: "deploy", Description: "deploy a service", Parameters: json.RawMessage(`{
		"type":"object","required":["env","opts"],
		"properties":{
			"env":{"type":"string","enum":["dev","prod"]},
			"tags":{"type":"array","items":{"type":"string"}},
			"opts":{"type":"object","required":["replicas"],"properties":{"replicas":{"type":"integer"},"region":{"type":["string","null"]}}},
			"target":{"oneOf":[{"type":"string"},{"type":"number"}]},
			"deep":{"type":"object","properties":{"a":{"type":"object","properties":{"b":{"type":"object","properties":{"c":{"type":"object","properties":{"d":{"type":"string"}}}}}}}}}
		}}`)}
	sig := Signatures([]llm.ToolSchema{sch})
	for _, want := range []string{
		`env: "dev"|"prod"`,
		`tags?: string[]`,
		`opts: {region?: string|null, replicas: number}`,
		`target?: string|number`,
		`deep?: {a?: {b?: object}}`,
	} {
		if !strings.Contains(sig, want) {
			t.Fatalf("signature missing %q:\n%s", want, sig)
		}
	}
}

func TestTraceRecordsInnerCalls(t *testing.T) {
	out, calls, err := runner(echo).RunTraced(context.Background(), `
		tools.read_file({path:"a"});
		tools.parallel([["read_file",{path:"b"}],["read_file",{path:"missing"}]]);
		return "ok"`)
	if err != nil || !strings.Contains(out, "ok") {
		t.Fatalf("%q %v", out, err)
	}
	if len(calls) != 3 {
		t.Fatalf("want 3 traced calls: %+v", calls)
	}
	failed := 0
	for _, c := range calls {
		if !c.OK {
			failed++
		}
	}
	if failed != 1 {
		t.Fatalf("exactly the missing-file call failed: %+v", calls)
	}
}

func TestDryRunListsMutationsWithoutExecutingThem(t *testing.T) {
	var executed []string
	host := func(ctx context.Context, name string, args json.RawMessage) (string, error) {
		executed = append(executed, name)
		return "data", nil
	}
	r := Runner{
		Tools:    []llm.ToolSchema{tool("read_file"), tool("write_file")},
		Call:     host,
		DryRun:   true,
		ReadOnly: func(n string) bool { return n == "read_file" },
	}
	out, calls, err := r.RunTraced(context.Background(), `
		const r = tools.read_file({path:"in"});
		tools.write_file({path:"out", content: r.result});
		return "done"`)
	if err != nil {
		t.Fatal(err)
	}
	if len(executed) != 1 || executed[0] != "read_file" {
		t.Fatalf("only the read may execute in a dry run: %v", executed)
	}
	text := RenderDryRun(out, calls)
	if !strings.Contains(text, "[WOULD RUN] write_file") || !strings.Contains(text, "[read] read_file") {
		t.Fatalf("dry-run listing wrong:\n%s", text)
	}
}
