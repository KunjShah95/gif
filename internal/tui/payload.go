package tui

import (
	"encoding/json"
	"fmt"
	"github.com/KunjShah95/gif/internal/ptc"
	"sort"
	"strings"
)

// FormatEvent converts an agent-loop event (kind+payload) into a transcript
// entry: styled one-line Text plus structured payloads (Code/Diff for tool
// events, MaxTurns for system, Checkpoint flag, File/Steps for sidebar
// panels). Full fidelity lives in the run transcript store; this is display.
func FormatEvent(kind string, p map[string]any) EventMsg {
	ev := EventMsg{Kind: kind}
	ev.Turn = payloadInt(p["turn"])
	ev.TokensIn = payloadInt(p["tokens_in"])
	ev.TokensOut = payloadInt(p["tokens_out"])

	switch kind {
	case "system":
		ev.MaxTurns = payloadInt(p["max_turns"])
		text := fg(theme.Muted).Render("session started")
		if ev.MaxTurns > 0 {
			text = fg(theme.Muted).Render(fmt.Sprintf("session · %d turns budget", ev.MaxTurns))
		}
		if app := fmt.Sprint(p["system_append"]); app != "" && app != "<nil>" {
			text += "\n" + fg(theme.Faint).Render(truncate(app, 400))
		}
		ev.Text = text
	case "llm":
		ev.LLM = p
		txt := fmt.Sprint(p["text"])
		if txt == "<nil>" {
			txt = ""
		}
		ev.Text = fg(theme.Text).Render(txt)
		if tools := stringsJoin(p["tool_calls"]); tools != "" {
			ev.Text += "\n" + fg(theme.Muted).Render("⚙ "+tools)
		}
	case "llm_delta":
		ev.Delta = true
		ev.Text = fmt.Sprint(p["text"])
	case "tool":
		formatTool(&ev, p)
	case "checker":
		cmd := fmt.Sprint(p["command"])
		if p["pass"] == true {
			ev.Text = fg(theme.Success).Render("✓ checks passed") + fg(theme.Muted).Render(" — "+cmd)
		} else {
			ev.Text = fg(theme.Error).Render("✗ checks failing") + fg(theme.Muted).Render(" — "+cmd)
			if out := fmt.Sprint(p["output"]); out != "" && out != "<nil>" {
				ev.Text += "\n" + fg(theme.Text).Render(truncate(out, 600))
			}
		}
	case "checker_fail":
		detail := fmt.Sprint(p["detail"])
		ev.Text = fg(theme.Error).Render("✗ checks failing")
		if detail != "" && detail != "<nil>" {
			ev.Text += "\n" + fg(theme.Text).Render(truncate(detail, 600))
		}
	case "llm_error":
		errStr := fmt.Sprint(p["error"])
		ev.Text = fg(theme.Error).Render("✗ llm error: " + errStr)
		if h := errorHint(errStr); h != "" {
			ev.Text += "\n" + fg(theme.Warn).Render(h)
		}
	case "learn":
		if e, ok := p["error"].(string); ok && e != "" {
			ev.Text = fg(theme.Faint).Render("🧠 reflection skipped: " + truncate(e, 120))
			break
		}
		var lines []string
		for _, a := range anyStrings(p["applied"]) {
			lines = append(lines, fg(theme.Success).Render("🧠 learned: ")+fg(theme.Text).Render(a))
		}
		for _, r := range anyStrings(p["refused"]) {
			lines = append(lines, fg(theme.Warn).Render("🧠 refused: ")+fg(theme.Muted).Render(truncate(r, 120)))
		}
		ev.Text = strings.Join(lines, "\n")
	case "heal":
		action, _ := p["action"].(string)
		tool, _ := p["tool"].(string)
		switch action {
		case "checkpoint":
			ev.Checkpoint = true
			ev.Text = fg(theme.Info).Render(fmt.Sprintf("♥ checkpoint #%d saved (%s)", payloadInt(p["seq"]), tool))
		case "loop_detected":
			ev.Text = fg(theme.Warn).Render(fmt.Sprintf("♥ loop detected: %s repeated — change approach", tool))
		case "loop_blocked_set", "loop_blocked":
			ev.Text = fg(theme.Warn).Render(fmt.Sprintf("♥ loop blocked: %s identical calls blocked — do something different", tool))
		case "retry_once":
			ev.Text = fg(theme.Warn).Render(fmt.Sprintf("♥ retrying %s once after a transient failure", tool))
		default:
			ev.Text = fg(theme.Info).Render(fmt.Sprintf("♥ heal %s %s", action, tool))
		}
	case "policy":
		tool, _ := p["tool"].(string)
		decision, _ := p["decision"].(string)
		ev.Text = fg(theme.Muted).Render(fmt.Sprintf("⚖ policy %s → %s", tool, decision))
		if r := fmt.Sprint(p["reason"]); r != "" && r != "<nil>" {
			ev.Text += fg(theme.Faint).Render(" · " + truncate(r, 120))
		}
	case "task_progress":
		id, turn := fmt.Sprint(p["id"]), fmt.Sprint(p["turn"])
		tool, checker := fmt.Sprint(p["last_tool"]), fmt.Sprint(p["checker"])
		title := fmt.Sprint(p["title"])
		line := fmt.Sprintf("⧉ %s · turn %s", id, turn)
		if tool != "" && tool != "<nil>" {
			line += " · " + tool
		}
		if checker != "" && checker != "<nil>" {
			line += " · checks " + checker
		}
		var det []string
		kv := func(k, v string) {
			if v == "" || v == "<nil>" {
				return
			}
			det = append(det, "    "+fg(theme.Faint).Render(padRight(k, 7))+fg(theme.Text).Render(v))
		}
		kv("title", title)
		kv("task", id)
		kv("turn", turn)
		kv("tool", tool)
		kv("checks", checker)
		ev.Fold, ev.Collapsed = true, true
		if id != "" && id != "<nil>" {
			ev.FoldID = "task_progress-" + id
		}
		ev.Summary = fg(theme.Muted).Render(line)
		ev.Detail = strings.Join(det, "\n")
		ev.Text = ev.Summary
	case "ptc_trace":
		if summary, detail := formatPTCTrace(p); summary != "" {
			ev.Fold, ev.Collapsed = true, true
			ev.Summary, ev.Detail = summary, detail
			ev.Text = summary
		}
	case "shell_output":
		// Live shell line: ShellDelta accumulates into one transcript
		// entry (run.go onEvent), separate from the llm reply stream.
		ev.ShellDelta = true
		chunk := fmt.Sprint(p["chunk"])
		if chunk != "<nil>" {
			ev.Text = chunk
		}
	case "mode":
		ev.Text = fg(theme.Accent).Render("agent mode: ") + fg(theme.Text).Render(fmt.Sprint(p["mode"]))
	case "steer":
		ev.Text = fg(theme.Info).Render("↳ coordinator: " + truncate(fmt.Sprint(p["message"]), 200))
	case "plan":
		ev.Steps = stepsFrom(p["steps"])
		ev.Text = fg(theme.Accent).Render("plan: ") + fg(theme.Text).Render(truncate(strings.Join(ev.Steps, " → "), 300))
	case "step":
		ev.StepIdx = payloadInt(p["index"])
		ev.Text = fg(theme.Muted).Render(fmt.Sprintf("▸ step %d: %v", ev.StepIdx+1, p["step"]))
	default:
		ev.Text = fg(theme.Muted).Render(flattenPayload(kind, p))
	}
	return ev
}

func formatTool(ev *EventMsg, p map[string]any) {
	tool, _ := p["tool"].(string)
	argsStr := fmt.Sprint(p["args"])
	result := fmt.Sprint(p["result"])
	if result == "<nil>" {
		result = ""
	}
	argMap := map[string]any{}
	_ = json.Unmarshal([]byte(argsStr), &argMap)
	if argMap == nil {
		argMap = map[string]any{}
	}
	target := toolTarget(tool, argMap, argsStr)
	path := argStr(argMap, "path", "file")
	if path == "" && strings.HasPrefix(tool, "edit") {
		path = target
	}

	head := fg(theme.Accent).Render("⚙ " + tool)
	if target != "" {
		head += " " + fg(theme.Text).Render(truncate(target, 60))
	}

	lower := strings.ToLower(result)
	notice := strings.HasPrefix(lower, "tool error") || strings.Contains(lower, "loop detected") ||
		strings.Contains(lower, "temporarily blocked") || strings.Contains(lower, "policy denied") ||
		strings.Contains(lower, "loop escalated") || strings.Contains(lower, "blocked for")

	ev.Path = path
	switch {
	case !notice && IsUnifiedDiff(result):
		ev.Diff = result
	case !notice && tool == "read_file" && result != "":
		ev.Code = result
		ev.Filetype = FiletypeFromPath(path)
	case !notice && tool == "write_file":
		if content, ok := argMap["content"].(string); ok {
			ev.Code = content
			ev.Filetype = FiletypeFromPath(path)
		}
	}
	switch tool {
	case "write_file", "edit", "edit_file", "patch":
		ev.File = path
		if ev.File == "" {
			ev.File = target
		}
	}

	text := head
	switch {
	case notice:
		text += "\n" + fg(theme.Error).Render(truncate(result, 300))
	case ev.Code == "" && ev.Diff == "" && strings.TrimSpace(result) != "":
		text += "\n" + fg(theme.Muted).Render(truncate(result, 300))
	}
	ev.Text = text
}

func toolTarget(tool string, m map[string]any, raw string) string {
	keys := []string{"path", "file", "command", "cmd", "query"}
	switch tool {
	case "run_tests", "run_command":
		keys = []string{"command", "cmd"}
	case "search", "code_context":
		keys = []string{"query", "path"}
	}
	if t := argStr(m, keys...); t != "" {
		return t
	}
	if len(m) == 0 {
		return raw // plain-string args (e.g. edit_file "add.go")
	}
	return ""
}

func argStr(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k].(string); ok && v != "" {
			return v
		}
	}
	return ""
}

func stringsJoin(v any) string {
	switch xs := v.(type) {
	case []string:
		return strings.Join(xs, ", ")
	case []any:
		var parts []string
		for _, x := range xs {
			parts = append(parts, fmt.Sprint(x))
		}
		return strings.Join(parts, ", ")
	case string:
		return xs
	}
	return ""
}

func stepsFrom(v any) []string {
	switch xs := v.(type) {
	case []string:
		return append([]string{}, xs...)
	case []any:
		var out []string
		for _, x := range xs {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func flattenPayload(kind string, p map[string]any) string {
	keys := make([]string, 0, len(p))
	for k := range p {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		v := strings.ReplaceAll(fmt.Sprint(p[k]), "\n", " ")
		parts = append(parts, fmt.Sprintf("%s=%s", k, v))
	}
	return fmt.Sprintf("%s: %s", kind, strings.Join(parts, " "))
}

func payloadInt(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

// IsSideEvent reports whether an event belongs in the console/side channel
// rather than the main transcript (quiet successes and checkpoint saves).
func IsSideEvent(kind string, p map[string]any) bool {
	switch kind {
	case "checker":
		return p["pass"] == true
	case "policy":
		d, _ := p["decision"].(string)
		return d == "ask" || d == "deny"
	case "heal":
		return p["action"] == "checkpoint"
	}
	return false
}

// errorHint maps common failure signatures to one actionable hint line.
func errorHint(s string) string {
	l := strings.ToLower(s)
	switch {
	case strings.Contains(l, "11434"):
		return "hint: Ollama isn't responding — start it with `ollama serve`"
	case strings.Contains(l, "connection refused") || strings.Contains(l, "actively refused") ||
		strings.Contains(l, "connectex") || strings.Contains(l, "dial tcp"):
		return "hint: server not reachable — check the provider is running (e.g. `ollama serve` for local models) or your network"
	case strings.Contains(l, "401") || strings.Contains(l, "unauthorized") || strings.Contains(l, "invalid api key") || strings.Contains(l, "invalid_api_key"):
		return "hint: API key rejected — check the provider key env var (`gif doctor`)"
	case strings.Contains(l, "404") || (strings.Contains(l, "model") && strings.Contains(l, "not found")):
		return "hint: model not found — list valid ids with `gif models -provider <name>`"
	case strings.Contains(l, "timeout") || strings.Contains(l, "deadline exceeded"):
		return "hint: request timed out — try a smaller/faster model or check the server"
	}
	return ""
}

func containsStr(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func anyStrings(v any) []string {
	switch t := v.(type) {
	case []string:
		return t
	case []any:
		var out []string
		for _, x := range t {
			out = append(out, fmt.Sprint(x))
		}
		return out
	}
	return nil
}

// formatPTCTrace renders the inner calls of one run_code program: a one-line
// summary (the collapsed form) and every call as a detail line (the expanded
// form). Nothing is truncated away when expanded.
func formatPTCTrace(p map[string]any) (summary, detail string) {
	calls, _ := p["calls"].([]ptc.Call)
	if len(calls) == 0 {
		return "", ""
	}
	counts := map[string]int{}
	var order []string
	failed, stubbed := 0, 0
	for _, c := range calls {
		if counts[c.Name] == 0 {
			order = append(order, c.Name)
		}
		counts[c.Name]++
		switch {
		case c.Stubbed:
			stubbed++
		case !c.OK:
			failed++
		}
	}
	var sum []string
	for _, n := range order {
		sum = append(sum, fmt.Sprintf("%d %s", counts[n], n))
	}
	head := fmt.Sprintf("⧉ run_code · %d call(s): %s", len(calls), strings.Join(sum, ", "))
	if failed > 0 {
		head += fmt.Sprintf(" · %d failed", failed)
	}
	if stubbed > 0 {
		head += fmt.Sprintf(" · %d stubbed", stubbed)
	}
	if p["dry_run"] == true {
		head += " · dry run"
	}
	lines := make([]string, 0, len(calls))
	for _, c := range calls {
		mark, col := "✓", theme.Success
		switch {
		case c.Stubbed:
			mark, col = "○", theme.Warn
		case !c.OK:
			mark, col = "✗", theme.Error
		}
		tail := ""
		if c.Millis > 0 {
			tail += fg(theme.Faint).Render(fmt.Sprintf(" · %dms", c.Millis))
		}
		if !c.OK && c.Err != "" {
			tail += fg(theme.Faint).Render(" · " + truncate(c.Err, 60))
		}
		lines = append(lines, "  "+fg(col).Render(mark)+" "+fg(theme.Muted).Render(c.Name+" "+truncate(c.Args, 70))+tail)
	}
	return fg(theme.Accent).Render(head), strings.Join(lines, "\n")
}
