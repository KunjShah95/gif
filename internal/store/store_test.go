package store

import (
	"os"
	"testing"
	"time"
)

func TestValidRunID(t *testing.T) {
	ok := []string{"20261206-193000-abcd1234", "run_1", "a.b"}
	bad := []string{"", "..", "../../etc", "a/b", `a\b`, "a b", "x..y"}
	for _, id := range ok {
		if !ValidRunID(id) {
			t.Errorf("ValidRunID(%q) = false, want true", id)
		}
	}
	for _, id := range bad {
		if ValidRunID(id) {
			t.Errorf("ValidRunID(%q) = true, want false", id)
		}
	}
}

func TestEventTap(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.NewRun("task")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	st.Tap = func(kind string, _ map[string]any) { got = append(got, kind) }
	if err := st.Event(id, "checker", map[string]any{"pass": true}); err != nil {
		t.Fatal(err)
	}
	st.Tap = nil
	_ = st.Event(id, "policy", nil)
	if len(got) != 1 || got[0] != "checker" {
		t.Fatalf("tap saw %v", got)
	}
}

func TestListRunsAndReadEvents(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id1, _ := st.NewRun("first task")
	id2, _ := st.NewRun("second task")
	_ = st.Event(id2, "finished", map[string]any{"status": "done", "turns": float64(3)})
	_ = st.Event(id1, "llm", map[string]any{"turn": 1, "text": "hello"})

	runs, err := st.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 2 {
		t.Fatalf("runs = %d", len(runs))
	}
	byID := map[string]RunInfo{}
	for _, r := range runs {
		byID[r.ID] = r
	}
	if byID[id1].Task != "first task" || byID[id1].Status != "unfinished" {
		t.Fatalf("run1 = %+v", byID[id1])
	}
	if byID[id2].Status != "done" || byID[id2].Turns != 3 {
		t.Fatalf("run2 = %+v", byID[id2])
	}
	evs, err := st.ReadEvents(id1)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 1 || evs[0].Kind != "llm" || evs[0].Payload["text"] != "hello" {
		t.Fatalf("events = %+v", evs)
	}
}

func TestReadEventsMissingRun(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	evs, err := st.ReadEvents("nope")
	if err != nil || evs != nil {
		t.Fatalf("events=%v err=%v", evs, err)
	}
}

func TestPruneRunsDryRunKeepAndActive(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		id, err := st.NewRun("task")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	// Newest runs first from ListRuns; keep 2, protect the oldest as active.
	active := map[string]bool{ids[0]: true}
	cands, err := st.PruneRuns(PruneOptions{Keep: 2, Active: active})
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 {
		t.Fatalf("dry-run candidates = %v, want exactly the 4th-newest active-excluded run", cands)
	}
	if _, err := os.Stat(st.RunDir(cands[0])); err != nil {
		t.Fatalf("dry-run must not delete: %v", err)
	}
	applied, err := st.PruneRuns(PruneOptions{Keep: 2, Active: active, Apply: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(applied) != 1 {
		t.Fatalf("applied = %v", applied)
	}
	if _, err := os.Stat(st.RunDir(applied[0])); !os.IsNotExist(err) {
		t.Fatalf("pruned run still exists: %v", err)
	}
	if _, err := os.Stat(st.RunDir(ids[0])); err != nil {
		t.Fatalf("active run must survive pruning: %v", err)
	}
}

func TestPruneRunsOlderThan(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := st.NewRun("old task")
	now := time.Now()
	cands, err := st.PruneRuns(PruneOptions{Keep: -1, OlderThan: time.Hour, Now: now.Add(2 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 1 || cands[0] != id {
		t.Fatalf("older-than candidates = %v, want [%s]", cands, id)
	}
	cands, err = st.PruneRuns(PruneOptions{Keep: -1, OlderThan: time.Hour, Now: now})
	if err != nil {
		t.Fatal(err)
	}
	if len(cands) != 0 {
		t.Fatalf("fresh run must not be an older-than candidate: %v", cands)
	}
}

func TestStatusCacheAvoidsTranscriptScan(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, _ := st.NewRun("cached task")
	if err := st.Event(id, "finished", map[string]any{"status": "partial", "turns": 7}); err != nil {
		t.Fatal(err)
	}
	// Corrupt the transcript after finishing: ListRuns must still report the
	// cached status without needing the events file.
	if err := os.WriteFile(st.RunDir(id)+"/events.jsonl", []byte("not json\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runs, err := st.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].Status != "partial" || runs[0].Turns != 7 {
		t.Fatalf("cached ListRuns = %+v", runs)
	}
}

func TestRetentionKeepOnNewRun(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	st.RetentionKeep = 2
	ids := make([]string, 0, 4)
	for i := 0; i < 4; i++ {
		id, err := st.NewRun("task")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	remaining := 0
	for _, id := range ids {
		if _, err := os.Stat(st.RunDir(id)); err == nil {
			remaining++
		} else if !os.IsNotExist(err) {
			t.Fatalf("stat %s: %v", id, err)
		}
	}
	// Runs created within the same second share a StartedAt, so retention
	// cannot tell their creation order apart beyond ListRuns ordering; the
	// contract is that exactly Keep runs remain.
	if remaining != 2 {
		t.Fatalf("retention kept %d runs, want exactly 2", remaining)
	}
}

func TestListRunsSeesAPIFinished(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.NewRun("api task")
	if err != nil {
		t.Fatal(err)
	}
	// serve-api records api_finished, not finished (regression: API runs
	// used to list as unfinished/0 turns forever).
	if err := st.Event(id, "api_finished", map[string]any{"status": "done", "turns": 3}); err != nil {
		t.Fatal(err)
	}
	runs, err := st.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	if len(runs) != 1 || runs[0].ID != id {
		t.Fatalf("runs=%+v", runs)
	}
	if runs[0].Status != "done" || runs[0].Turns != 3 {
		t.Fatalf("api_finished not reflected: status=%q turns=%d", runs[0].Status, runs[0].Turns)
	}
}
