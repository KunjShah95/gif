package learn

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeRunEvents(t *testing.T, ws, id, events string) {
	t.Helper()
	dir := filepath.Join(ws, ".gif", "runs", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(events), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestMineNeedsFromRunsLessonsAndMemory(t *testing.T) {
	ws := t.TempDir()
	t.Setenv("GIF_HOME", filepath.Join(ws, "home")) // never touch the real ~/.gif
	if err := MemoryAdd(ws, "user", "prefers table-driven tests"); err != nil {
		t.Fatal(err)
	}
	writeRunEvents(t, ws, "r1", strings.Join([]string{
		`{"kind":"checker_fail","payload":{"detail":"command timed out after 10m"}}`,
		`{"kind":"tool","payload":{"tool":"read_file","result":"tool error (read_file): open nope.go: no such file or directory"}}`,
		`{"kind":"policy","payload":{"decision":"deny","reason":"outside workspace"}}`,
	}, "\n")+"\n")
	writeRunEvents(t, ws, "r2", strings.Join([]string{
		`{"kind":"checker","payload":{"pass":false,"output":"--- FAIL: TestX"}}`,
		`{"kind":"checker","payload":{"pass":true}}`,
		`{"kind":"heal","payload":{"action":"loop_blocked","tool":"read_file"}}`,
	}, "\n")+"\n")
	lessons := `[{"pattern":"timeout","lesson":"x","uses":4,"successes":0,"failures":2},{"pattern":"test failures","lesson":"y","uses":2,"successes":3,"failures":0}]`
	if err := os.MkdirAll(filepath.Join(ws, ".gif"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, ".gif", "lessons.json"), []byte(lessons), 0o644); err != nil {
		t.Fatal(err)
	}

	n := MineNeeds(ws)
	if n.Runs != 2 || n.Events != 6 {
		t.Fatalf("%+v", n)
	}
	for pat, want := range map[string]int{
		"timeout": 1, "wrong-path tool errors": 1, "policy-denied actions": 1,
		"test failures": 1, "repeated identical tool call loop": 1,
	} {
		if n.Patterns[pat] != want {
			t.Fatalf("pattern %q = %d, want %d (%v)", pat, n.Patterns[pat], want, n.Patterns)
		}
	}
	if n.Tools["read_file"] != 1 {
		t.Fatalf("tools: %v", n.Tools)
	}
	if n.Lessons != 2 || len(n.NetNeg) != 1 || n.NetNeg[0] != "timeout" {
		t.Fatalf("%+v", n)
	}
	brief := n.Brief()
	for _, want := range []string{"2 runs", "timeout ×1", "read_file ×1", "most reinforced", "net-negative", "prefers table-driven tests"} {
		if !strings.Contains(brief, want) {
			t.Fatalf("missing %q in\n%s", want, brief)
		}
	}
}

func TestNeedsBriefEmptyOnFreshWorkspace(t *testing.T) {
	if b := MineNeeds(t.TempDir()).Brief(); b != "" {
		t.Fatalf("want an empty brief, got %q", b)
	}
}
