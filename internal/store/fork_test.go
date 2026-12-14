package store

import (
	"os"
	"strings"
	"testing"
)

func TestForkRunTruncatesAtSeqAndCloneCopiesAll(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	id, err := st.NewRun("branch me")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 4; i++ {
		if err := st.Event(id, "llm", map[string]any{"turn": i, "text": "step"}); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.Event(id, "finished", map[string]any{"status": "done", "turns": 4})
	// A checkpoint dir with a file, as Snapshot would leave behind.
	cp := st.CheckpointDir(id, 1)
	if err := os.MkdirAll(cp, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cp+"/snap.txt", []byte("state"), 0o644); err != nil {
		t.Fatal(err)
	}

	forkID, err := st.ForkRun(id, 2)
	if err != nil {
		t.Fatal(err)
	}
	if forkID == id {
		t.Fatal("fork must get a new id")
	}
	evs, err := st.ReadEvents(forkID)
	if err != nil {
		t.Fatal(err)
	}
	if len(evs) != 2 {
		t.Fatalf("fork at seq 2 must keep 2 events, got %d", len(evs))
	}
	meta, _ := os.ReadFile(st.RunDir(forkID) + "/meta.json")
	if !strings.Contains(string(meta), "\"forked_from\":\""+id+"\"") {
		t.Fatalf("fork meta must record forked_from: %s", meta)
	}
	if _, err := os.Stat(st.RunDir(forkID) + "/status.json"); !os.IsNotExist(err) {
		t.Fatal("truncated fork must not carry the finished status cache")
	}
	if _, err := os.Stat(cp + "/snap.txt"); err != nil {
		t.Fatalf("original checkpoint disturbed: %v", err)
	}
	if _, err := os.Stat(st.CheckpointDir(forkID, 1) + "/snap.txt"); err != nil {
		t.Fatalf("fork must copy checkpoints: %v", err)
	}

	cloneID, err := st.ForkRun(id, 0)
	if err != nil {
		t.Fatal(err)
	}
	evs, _ = st.ReadEvents(cloneID)
	if len(evs) != 5 {
		t.Fatalf("clone must keep all 5 events, got %d", len(evs))
	}
	if _, err := os.Stat(st.RunDir(cloneID) + "/status.json"); err != nil {
		t.Fatalf("full clone must keep the status cache: %v", err)
	}

	origEvs, _ := st.ReadEvents(id)
	if len(origEvs) != 5 {
		t.Fatalf("original must be untouched, got %d events", len(origEvs))
	}
	if _, err := st.ForkRun("../escape", 0); err == nil {
		t.Fatal("traversal run id must be rejected")
	}
	if _, err := st.ForkRun("20260101-000000-deadbeef", 0); err == nil {
		t.Fatal("missing run must error")
	}
}

func TestListRunsReportsForkedFrom(t *testing.T) {
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	orig, _ := st.NewRun("parent task")
	forkID, err := st.ForkRun(orig, 0)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := st.ListRuns()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range runs {
		if r.ID == forkID {
			found = true
			if r.ForkedFrom != orig {
				t.Fatalf("fork ForkedFrom = %q, want %q", r.ForkedFrom, orig)
			}
		}
		if r.ID == orig && r.ForkedFrom != "" {
			t.Fatalf("original must have no forked_from, got %q", r.ForkedFrom)
		}
	}
	if !found {
		t.Fatal("fork missing from ListRuns")
	}
}
