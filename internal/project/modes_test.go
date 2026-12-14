package project

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLookupMode(t *testing.T) {
	for in, want := range map[string]string{
		"": "build", "build": "build", "BUILD": "build",
		"plan": "plan", "Plan": "plan",
		"readonly": "readonly", "read-only": "readonly", "read_only": "readonly", "read": "readonly",
	} {
		m, ok := LookupMode(in)
		if !ok || m.Name != want {
			t.Fatalf("LookupMode(%q) = %+v ok=%v, want %s", in, m, ok, want)
		}
	}
	if _, ok := LookupMode("yolo"); ok {
		t.Fatal("unknown mode must not resolve")
	}
	if ModeNames() != "build|plan|readonly" {
		t.Fatalf("ModeNames = %q", ModeNames())
	}
}

func TestModeDecide(t *testing.T) {
	plan, _ := LookupMode("plan")
	ro, _ := LookupMode("readonly")
	build, _ := LookupMode("build")

	// Plan denies edits, passes everything else through untouched.
	if dec, _ := plan.Decide("write_file", nil, "allow"); dec != "deny" {
		t.Fatalf("plan write_file dec=%q, want deny", dec)
	}
	if dec, _ := plan.Decide("edit_file", nil, "allow"); dec != "deny" {
		t.Fatalf("plan edit_file dec=%q, want deny", dec)
	}
	if dec, _ := plan.Decide("read_file", nil, "allow"); dec != "allow" {
		t.Fatalf("plan read_file dec=%q, want allow", dec)
	}
	// Readonly denies shell/tests and unknown tools, allows reads.
	for _, tool := range []string{"run_command", "run_tests", "write_file", "task", "memory"} {
		if dec, _ := ro.Decide(tool, nil, "allow"); dec != "deny" {
			t.Fatalf("readonly %s dec=%q, want deny", tool, dec)
		}
	}
	for _, tool := range []string{"read_file", "search", "git_diff", "history_search"} {
		if dec, _ := ro.Decide(tool, nil, "allow"); dec != "allow" {
			t.Fatalf("readonly %s dec=%q, want allow", tool, dec)
		}
	}
	// Mode denial wins even over a base "allow" from persisted rules, and
	// build passes the base decision through unchanged.
	if dec, _ := ro.Decide("run_command", json.RawMessage(`{}`), "allow"); dec != "deny" || !strings.Contains(dec, "") {
		t.Fatalf("readonly override dec=%q", dec)
	}
	if dec, _ := build.Decide("write_file", nil, "ask"); dec != "ask" {
		t.Fatalf("build dec=%q, want ask (pass-through)", dec)
	}
}

func TestModeAllowsToolAndRules(t *testing.T) {
	plan, _ := LookupMode("plan")
	if plan.AllowsTool("write_file") || !plan.AllowsTool("run_command") {
		t.Fatalf("plan AllowsTool wrong: write=%v run=%v", plan.AllowsTool("write_file"), plan.AllowsTool("run_command"))
	}
	ro, _ := LookupMode("readonly")
	if ro.AllowsTool("run_command") || !ro.AllowsTool("search") {
		t.Fatal("readonly AllowsTool wrong")
	}
	r := ro.Rules()
	if why := r.Check("run_command", json.RawMessage(`{"command":"ls"}`)); why == "" {
		t.Fatal("readonly Rules must refuse run_command")
	}
	if why := r.Check("read_file", json.RawMessage(`{"path":"a.go"}`)); why != "" {
		t.Fatalf("readonly Rules must allow read_file, got %q", why)
	}
}

func TestLoadAgentsModeFrontmatter(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, ".gif", "agents")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(name, modeLine string) {
		body := "---\nname: " + name + "\ndescription: test agent\n" + modeLine + "---\nYou are " + name + ".\n"
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("reviewer", "mode: readonly\n")
	write("plain", "")
	write("broken", "mode: yolo\n")
	agents, warns := LoadAgents(root, "")
	byName := map[string]Agent{}
	for _, a := range agents {
		byName[a.Name] = a
	}
	if byName["reviewer"].Mode != "readonly" {
		t.Fatalf("reviewer mode=%q want readonly (agents=%+v warns=%v)", byName["reviewer"].Mode, agents, warns)
	}
	if _, ok := byName["plain"]; !ok || byName["plain"].Mode != "" {
		t.Fatalf("plain agent must load with empty (inherit) mode: %+v ok=%v", byName["plain"], ok)
	}
	if _, ok := byName["broken"]; ok {
		t.Fatal("agent with invalid mode must be skipped with a warning")
	}
	found := false
	for _, w := range warns {
		if strings.Contains(w, "invalid mode") {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected invalid-mode warning, got %v", warns)
	}
}
