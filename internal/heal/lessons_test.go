package heal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestConsolidateExtractsLessons(t *testing.T) {
	ws := t.TempDir()
	runDir := filepath.Join(ws, ".gif", "runs", "run1")
	_ = os.MkdirAll(runDir, 0o755)
	events := strings.Join([]string{
		`{"kind":"checker","payload":{"command":"go test ./...","pass":false,"output":"./x.go:3: undefined: Foo"}}`,
		`{"kind":"heal","payload":{"action":"loop_blocked_set","tool":"read_file","turn":3}}`,
		`{"kind":"tool","payload":{"tool":"read_file","result":"tool error (read_file): open nope.go: no such file or directory"}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(runDir, "events.jsonl"), []byte(events), 0o644); err != nil {
		t.Fatal(err)
	}
	rep, err := Consolidate(ws)
	if err != nil {
		t.Fatal(err)
	}
	if rep.RunsScanned != 1 || rep.TotalLessons < 3 {
		t.Fatalf("report=%+v lines=%v", rep, rep.Lines)
	}
	lessons, _ := LoadLessons(ws)
	found := map[string]bool{}
	for _, l := range lessons {
		found[l.Pattern] = true
	}
	for _, want := range []string{"missing-symbol compile errors", "repeated identical tool call loop", "wrong-path tool errors"} {
		if !found[want] {
			t.Fatalf("missing lesson %q in %v", want, found)
		}
	}
	ctx := ContextText(ws, "fix undefined symbol compile errors")
	if !strings.Contains(ctx, "missing-symbol") {
		t.Fatalf("relevant context missing compile lesson:\n%s", ctx)
	}
	// Re-sleeping the same traces must not inflate Uses: evidence is
	// counted once per distinct run, so repeated passes change nothing.
	before := map[string]int{}
	for _, l := range lessons {
		before[l.Pattern] = l.Uses
	}
	rep2, _ := Consolidate(ws)
	if rep2.TotalLessons != rep.TotalLessons || rep2.Reinforced != 0 {
		t.Fatalf("re-sleeping the same runs must not reinforce: %+v", rep2)
	}
	again, _ := LoadLessons(ws)
	for _, l := range again {
		if l.Uses != before[l.Pattern] {
			t.Fatalf("pattern %q uses changed on re-sleep: %d -> %d", l.Pattern, before[l.Pattern], l.Uses)
		}
	}
	// A genuinely new run with the same failure is real evidence.
	run2 := filepath.Join(ws, ".gif", "runs", "run2")
	_ = os.MkdirAll(run2, 0o755)
	if err := os.WriteFile(filepath.Join(run2, "events.jsonl"),
		[]byte(`{"kind":"checker","payload":{"pass":false,"output":"./x.go:3: undefined: Foo"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rep3, _ := Consolidate(ws)
	if rep3.Reinforced == 0 {
		t.Fatalf("a new run should reinforce: %+v", rep3)
	}
	after, _ := LoadLessons(ws)
	for _, l := range after {
		if l.Pattern == "missing-symbol compile errors" && l.Uses != 2 {
			t.Fatalf("uses should count distinct runs, got %d", l.Uses)
		}
	}
}
