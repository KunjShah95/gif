package learn

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/KunjShah95/gif/internal/llm"
)

func schema(name, desc, params string) llm.ToolSchema {
	return llm.ToolSchema{Name: name, Description: desc, Parameters: json.RawMessage(params)}
}

// Schemas are the learning tools offered to the model.
func Schemas() []llm.ToolSchema {
	return []llm.ToolSchema{
		schema("skill_list", "List saved skills (reusable procedures learned earlier) with their track record.", `{"type":"object","properties":{}}`),
		schema("skill_view", "Read a saved skill's full steps. Do this before starting a task that matches a listed skill.", `{"type":"object","properties":{"name":{"type":"string"}},"required":["name"]}`),
		schema("skill_manage", "Create or improve a reusable skill. action=create (name, description, body) after solving a non-trivial task with a repeatable procedure; action=patch (name, find, replace) to fix a skill that was wrong or outdated; action=edit (name, body[, description]); action=delete; action=rollback. Never store secrets.", `{"type":"object","properties":{"action":{"type":"string","enum":["create","patch","edit","delete","rollback"]},"name":{"type":"string"},"description":{"type":"string"},"body":{"type":"string"},"find":{"type":"string"},"replace":{"type":"string"}},"required":["action","name"]}`),
		schema("memory", "Curate persistent memory. action=add|replace|remove; scope=project (this repo) or user (you, across repos). Store durable facts only: conventions, commands, preferences. Not task logs, not secrets.", `{"type":"object","properties":{"action":{"type":"string","enum":["add","replace","remove","list"]},"scope":{"type":"string","enum":["project","user"]},"text":{"type":"string"},"match":{"type":"string","description":"substring of the entry to replace/remove"}},"required":["action"]}`),
		schema("session_search", "Search past runs in this workspace for how a similar problem was handled.", `{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"integer"}},"required":["query"]}`),
	}
}

// IsTool reports whether name is a learning tool.
func IsTool(name string) bool {
	switch name {
	case "skill_list", "skill_view", "skill_manage", "memory", "session_search":
		return true
	}
	return false
}

func str(m map[string]any, k string) string {
	s, _ := m[k].(string)
	return s
}

// Call executes a learning tool against the workspace.
func Call(ctx context.Context, ws string, call llm.ToolCall) (string, error) {
	return CallScoped(ctx, ws, "", call)
}

// CallScoped is Call with a forced memory scope ("" = the model's scope is
// honored). A named subagent with isolated memory passes "agent:<name>" so
// its memory writes can never reach the shared project/user files (#47).
func CallScoped(_ context.Context, ws, memScope string, call llm.ToolCall) (string, error) {
	var a map[string]any
	_ = json.Unmarshal(call.Args, &a)
	if a == nil {
		a = map[string]any{}
	}
	switch call.Name {
	case "skill_list":
		sk := ListSkills(ws)
		if len(sk) == 0 {
			return "no skills saved yet", nil
		}
		var b strings.Builder
		for _, s := range sk {
			fmt.Fprintf(&b, "- %s: %s (v%d, used %d, ✓%d ✗%d)\n", s.Name, s.Description, s.Version, s.Uses, s.Successes, s.Failures)
		}
		return b.String(), nil
	case "skill_view":
		s, err := LoadSkill(ws, str(a, "name"))
		if err != nil {
			return "", err
		}
		return fmt.Sprintf("# %s (v%d)\n%s\n\n%s", s.Name, s.Version, s.Description, s.Body), nil
	case "skill_manage":
		name := str(a, "name")
		var err error
		switch str(a, "action") {
		case "create":
			err = CreateSkill(ws, Skill{Name: name, Description: str(a, "description"), Body: str(a, "body")})
		case "patch":
			err = PatchSkill(ws, name, str(a, "find"), str(a, "replace"))
		case "edit":
			err = EditSkill(ws, name, str(a, "description"), str(a, "body"))
		case "delete":
			err = DeleteSkill(ws, name)
		case "rollback":
			err = RollbackSkill(ws, name)
		default:
			err = fmt.Errorf("unknown action %q", str(a, "action"))
		}
		if err != nil {
			return "", err
		}
		return "ok: skill " + name + " " + str(a, "action") + "d", nil
	case "memory":
		scope := str(a, "scope")
		if memScope != "" {
			scope = memScope // isolated subagent: forced, model cannot redirect
		} else if scope != "user" {
			scope = "project"
		}
		var err error
		switch str(a, "action") {
		case "add":
			err = MemoryAdd(ws, scope, str(a, "text"))
		case "replace":
			err = MemoryReplace(ws, scope, str(a, "match"), str(a, "text"))
		case "remove":
			err = MemoryRemove(ws, scope, str(a, "match"))
		case "list":
			e := ReadMemory(ws, scope)
			if len(e) == 0 {
				return "memory empty", nil
			}
			return "- " + strings.Join(e, "\n- "), nil
		default:
			err = fmt.Errorf("unknown action %q", str(a, "action"))
		}
		if err != nil {
			return "", err
		}
		return "ok: memory " + str(a, "action") + " (" + scope + ")", nil
	case "session_search":
		hits := SearchSessions(ws, str(a, "query"), int(num(a["limit"])))
		if len(hits) == 0 {
			return "no matching past runs", nil
		}
		var b strings.Builder
		for _, h := range hits {
			fmt.Fprintf(&b, "- %s [%s] %s\n  %s\n", h.RunID, h.Status, h.Task, h.Note)
		}
		return b.String(), nil
	}
	return "", fmt.Errorf("unknown learning tool %q", call.Name)
}

func num(v any) float64 {
	f, _ := v.(float64)
	return f
}
