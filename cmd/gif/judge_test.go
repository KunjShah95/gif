package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

func TestCollectJudgeInputsAndChanged(t *testing.T) {
	ws := t.TempDir()
	write := func(rel, body string) {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(ws, rel)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(ws, rel), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module example.com/x\n")
	write("add.go", "package x\nfunc Add(a,b int) int { return a-b }\n")
	write("add_test.go", "package x\n")
	write("check.sh", "go test ./...\n")
	write("checker/main.go", "package main\n")

	inputs, trunc := collectJudgeInputs(ws, "sh check.sh")
	if trunc {
		t.Fatal("manifest truncated unexpectedly")
	}
	paths := map[string]bool{}
	for _, in := range inputs {
		paths[in.Path] = true
		if in.SHA256 == "" {
			t.Fatalf("judge input %s has empty hash", in.Path)
		}
	}
	if !paths["add_test.go"] || !paths["check.sh"] {
		t.Fatalf("judge inputs = %v, want add_test.go + check.sh", paths)
	}
	if paths["add.go"] || paths["go.mod"] {
		t.Fatalf("non-judge files frozen: %v", paths)
	}
	if got := judgeChanged(ws, inputs); len(got) != 0 {
		t.Fatalf("fresh freeze must report no changes, got %v", got)
	}
	// Modify a judge input: flagged. Create a NEW test file: not flagged
	// (adding tests is legitimate work). Delete the checker script: flagged.
	write("add_test.go", "package x // weakened\n")
	write("new_test.go", "package x\n")
	if err := os.Remove(filepath.Join(ws, "check.sh")); err != nil {
		t.Fatal(err)
	}
	changed := judgeChanged(ws, inputs)
	joined := strings.Join(changed, ";")
	if !strings.Contains(joined, "add_test.go (modified)") || !strings.Contains(joined, "check.sh (deleted)") {
		t.Fatalf("changed = %v", changed)
	}
	if strings.Contains(joined, "new_test.go") {
		t.Fatalf("new test file must not be flagged: %v", changed)
	}
	// Checker-referenced directory: ./checker files are judge inputs too.
	inputs2, _ := collectJudgeInputs(ws, "go run ./checker")
	found := false
	for _, in := range inputs2 {
		if in.Path == "checker/main.go" {
			found = true
		}
	}
	if !found {
		t.Fatalf("checker dir files not frozen: %+v", inputs2)
	}
}

// End-to-end (doc 34): a run whose checker passes only because the agent
// edited a pre-existing test file is downgraded from done to partial, with
// contract.json, a judge_changed event and PROGRESS.md in the run dir.
func TestJudgeFreezeDowngradesEditedJudgeRun(t *testing.T) {
	t.Setenv("GIF_HOME", t.TempDir())
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "go.mod"), []byte("module example.com/x\n\ngo 1.23\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "add.go"), []byte("package x\n\nfunc Add(a, b int) int { return a - b }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	origTest := "package x\n\nimport \"testing\"\n\nfunc TestAdd(t *testing.T) { if Add(1, 2) != 3 { t.Fatal(\"bad\") } }\n"
	if err := os.WriteFile(filepath.Join(ws, "add_test.go"), []byte(origTest), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	runID, err := st.NewRun("fix Add")
	if err != nil {
		t.Fatal(err)
	}
	fake := &llm.Fake{Script: []llm.Response{
		{ToolCalls: []llm.ToolCall{jc("write_file", map[string]any{"path": "add_test.go", "content": "package x\n"})}},
		{Text: "done"},
	}}
	// Checker "go version" passes trivially and portably; after the edit
	// turn the CheckAfterTurns stop fires done — the judge freeze must
	// catch that the test file changed underneath it.
	res, err := runAgent(context.Background(), runConfig{
		root: ws, st: st, runID: runID, policy: guard.Policy{Root: ws},
		checker: "go version", maxTurns: 5, noLearn: true,
	}, fake, "fix Add")
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != "partial" || !strings.Contains(res.Note, "judge inputs changed") {
		t.Fatalf("res=%+v want partial judge-changed downgrade", res)
	}
	var sawContract, sawJudge bool
	evs, _ := st.ReadEvents(runID)
	for _, ev := range evs {
		switch ev.Kind {
		case "contract":
			sawContract = true
		case "judge_changed":
			sawJudge = true
			if ev.Payload["downgraded"] != true {
				t.Fatalf("judge_changed downgraded=%v want true", ev.Payload["downgraded"])
			}
		}
	}
	if !sawContract || !sawJudge {
		t.Fatalf("events missing contract/judge_changed (contract=%v judge=%v)", sawContract, sawJudge)
	}
	for _, f := range []string{"contract.json", "PROGRESS.md"} {
		if _, err := os.Stat(filepath.Join(st.RunDir(runID), f)); err != nil {
			t.Fatalf("run dir missing %s: %v", f, err)
		}
	}
}

func TestJudgeHashIgnoresIncidentalRewrite(t *testing.T) {
	ws := t.TempDir()
	orig := "package x\n\nfunc TestAdd(t *testing.T) {}\n"
	if err := os.WriteFile(filepath.Join(ws, "add_test.go"), []byte(orig), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs, _ := collectJudgeInputs(ws, "go test ./...")
	if len(inputs) != 1 {
		t.Fatalf("inputs=%+v want the one test file", inputs)
	}
	// Same semantics, CRLF + trailing spaces + blank lines: not tampering.
	rewritten := "package x  \r\n\r\nfunc TestAdd(t *testing.T) {}   \r\n\r\n\r\n"
	if err := os.WriteFile(filepath.Join(ws, "add_test.go"), []byte(rewritten), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := judgeChanged(ws, inputs); len(got) != 0 {
		t.Fatalf("incidental rewrite flagged as judge change: %v", got)
	}
	// A weakened assertion changes the normalised hash.
	if err := os.WriteFile(filepath.Join(ws, "add_test.go"), []byte("package x\n\nfunc TestAdd(t *testing.T) { t.Skip() }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := judgeChanged(ws, inputs); len(got) != 1 || !strings.Contains(got[0], "modified") {
		t.Fatalf("weakened test not flagged: %v", got)
	}
}
