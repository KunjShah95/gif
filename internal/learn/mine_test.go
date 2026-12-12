package learn

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func mkMinedRun(t *testing.T, ws, id, goal string, pass, withCkpt bool) {
	t.Helper()
	dir := filepath.Join(ws, ".gif", "runs", id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	meta := `{"run_id":"` + id + `","task":"` + goal + `"}`
	if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	verdict := "false"
	out := `--- FAIL: TestAdd\n    add_test.go:9: got 5 want 3`
	if pass {
		verdict, out = "true", "ok"
	}
	ev := `{"kind":"checker","payload":{"command":"go test ./...","pass":` + verdict + `,"output":"` + out + `"}}`
	if err := os.WriteFile(filepath.Join(dir, "events.jsonl"), []byte(ev+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !withCkpt {
		return
	}
	ck := filepath.Join(dir, "checkpoints", "001")
	if err := os.MkdirAll(ck, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"go.mod": "module mined\n", "add.go": "package mined\n"} {
		if err := os.WriteFile(filepath.Join(ck, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestMineCardsNeedsRepeatEvidence(t *testing.T) {
	ws := t.TempDir()
	out := filepath.Join(ws, "cards")
	mkMinedRun(t, ws, "20260101-000001-a", "Fix Add in add.go", false, true)
	if cards, err := MineCards(ws, MineOptions{Out: out, MinRepeat: 2}); err != nil || len(cards) != 0 {
		t.Fatalf("one bad run must not become a card: %+v %v", cards, err)
	}

	mkMinedRun(t, ws, "20260101-000002-b", "Fix Add in add.go", false, true)
	cards, err := MineCards(ws, MineOptions{Out: out, MinRepeat: 2})
	if err != nil || len(cards) != 1 {
		t.Fatalf("two runs with the same pattern should mine one card: %+v %v", cards, err)
	}
	c := cards[0]
	if !strings.HasPrefix(c.ID, "mined-test-failures-") {
		t.Fatalf("id: %s", c.ID)
	}
	if len(c.SourceRuns) != 2 {
		t.Fatalf("source runs: %v", c.SourceRuns)
	}
	y, _ := os.ReadFile(filepath.Join(c.Path, "task.yaml"))
	for _, want := range []string{"goal: Fix Add in add.go", "checker: go test ./...", "split: dev", "mined_pattern: test failures"} {
		if !strings.Contains(string(y), want) {
			t.Fatalf("task.yaml missing %q:\n%s", want, y)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(c.Path, "repo", "add.go")); string(b) != "package mined\n" {
		t.Fatalf("repo not copied: %q", b)
	}

	// Mining again is idempotent: the same regression is not duplicated.
	if again, _ := MineCards(ws, MineOptions{Out: out, MinRepeat: 2}); len(again) != 0 {
		t.Fatalf("re-mining should not duplicate: %+v", again)
	}
}

func TestMineCardsPassingRunsBecomeRegressions(t *testing.T) {
	ws := t.TempDir()
	out := filepath.Join(ws, "cards")
	mkMinedRun(t, ws, "20260101-000001-a", "Fix Add in add.go", true, true)
	if cards, _ := MineCards(ws, MineOptions{Out: out, MinRepeat: 2, IncludePassing: true}); len(cards) != 0 {
		t.Fatalf("one pass is not evidence: %+v", cards)
	}
	mkMinedRun(t, ws, "20260101-000002-b", "Fix Add in add.go", true, true)
	cards, err := MineCards(ws, MineOptions{Out: out, MinRepeat: 2, IncludePassing: true})
	if err != nil || len(cards) != 1 || !cards[0].Regression {
		t.Fatalf("%+v %v", cards, err)
	}
	if !strings.HasPrefix(cards[0].ID, "mined-passing-regression-") {
		t.Fatalf("id: %s", cards[0].ID)
	}
	y, _ := os.ReadFile(filepath.Join(cards[0].Path, "task.yaml"))
	if !strings.Contains(string(y), "mined_kind: regression") {
		t.Fatalf("task.yaml:\n%s", y)
	}
}

func TestMineCardsSkipsPassingAndUnreproducibleRuns(t *testing.T) {
	ws := t.TempDir()
	mkMinedRun(t, ws, "20260101-000001-a", "goal", true, true)   // passed: nothing to fix
	mkMinedRun(t, ws, "20260101-000002-b", "goal", false, false) // failed but no checkpoint
	mkMinedRun(t, ws, "20260101-000003-c", "goal", false, true)  // reproducible
	cards, err := MineCards(ws, MineOptions{Out: filepath.Join(ws, "cards"), MinRepeat: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(cards) != 1 || cards[0].SourceRuns[0] != "20260101-000003-c" {
		t.Fatalf("want only the reproducible failure: %+v", cards)
	}
}
