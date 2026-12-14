package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteContractAndProgress(t *testing.T) {
	ws := t.TempDir()
	st, err := Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("fix the bug")
	if err != nil {
		t.Fatal(err)
	}
	c := Contract{
		Goal:        "fix the bug",
		DoneWhen:    []string{"checker exits 0: go test ./..."},
		Checker:     "go test ./...",
		CheckerMode: "external",
		Constraints: []string{"deny rule: write_file(migrations/*)"},
		MaxTurns:    25,
		JudgeInputs: []JudgeInput{{Path: "x_test.go", SHA256: "abc123"}},
	}
	if err := st.WriteContract(runID, c); err != nil {
		t.Fatal(err)
	}
	got, ok := st.ReadContract(runID)
	if !ok || got.Goal != "fix the bug" || len(got.JudgeInputs) != 1 || got.JudgeInputs[0].Path != "x_test.go" {
		t.Fatalf("contract roundtrip: %+v ok=%v", got, ok)
	}
	_ = st.Event(runID, "system", map[string]any{"task": "fix the bug"})
	_ = st.Event(runID, "llm", map[string]any{"turn": 1})
	_ = st.Event(runID, "tool", map[string]any{"tool": "write_file"})
	_ = st.Event(runID, "checker_fail", map[string]any{"detail": "FAIL: TestX\ngot 0 want 1"})
	_ = st.Event(runID, "checker_fail", map[string]any{"detail": "FAIL: TestX\ngot 0 want 1 (again)"})
	_ = st.Event(runID, "judge_changed", map[string]any{"files": []string{"x_test.go (modified)"}, "downgraded": true})
	if err := st.WriteProgress(runID, "partial", "stalled: same SAW twice"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(st.RunDir(runID), "PROGRESS.md"))
	if err != nil {
		t.Fatal(err)
	}
	body := string(data)
	for _, want := range []string{
		"goal: fix the bug",
		"checker exits 0: go test ./...",
		"status: partial",
		"stalled: same SAW twice",
		"tools_used: write_file",
		"- FAIL: TestX",
		"judge_inputs_frozen: 1",
		"judge_inputs_changed: x_test.go (modified)",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("PROGRESS.md missing %q:\n%s", want, body)
		}
	}
	if strings.Count(body, "FAIL: TestX") != 1 {
		t.Fatalf("dead end must be listed once (distinct):\n%s", body)
	}
}

func TestReadContractAbsent(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	runID, _ := st.NewRun("x")
	if _, ok := st.ReadContract(runID); ok {
		t.Fatal("no contract written, ReadContract must report ok=false")
	}
}
