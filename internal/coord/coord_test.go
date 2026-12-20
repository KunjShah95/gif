package coord

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestFIFOConcurrencyCapAndReports(t *testing.T) {
	var running, peak int32
	release := make(chan struct{})
	m, _ := New(context.Background(), "", 2, func(ctx context.Context, tk Task) (string, error) {
		n := atomic.AddInt32(&running, 1)
		for {
			p := atomic.LoadInt32(&peak)
			if n <= p || atomic.CompareAndSwapInt32(&peak, p, n) {
				break
			}
		}
		select {
		case <-release:
		case <-ctx.Done():
		}
		atomic.AddInt32(&running, -1)
		return "report " + tk.ID, nil
	})
	for i := 0; i < 5; i++ {
		if _, err := m.Create("", fmt.Sprintf("do thing %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(60 * time.Millisecond)
	if atomic.LoadInt32(&peak) != 2 {
		t.Fatalf("concurrency cap: peak=%d", atomic.LoadInt32(&peak))
	}
	close(release)
	m.Drain()
	time.Sleep(20 * time.Millisecond)
	m.Drain()
	for _, tk := range m.List() {
		if tk.Status != Done || tk.Report != "report "+tk.ID {
			t.Fatalf("%+v", tk)
		}
	}
	if got := m.Pending(); len(got) != 5 {
		t.Fatalf("pending=%d", len(got))
	}
	if got := m.Pending(); len(got) != 0 {
		t.Fatal("reports must be delivered exactly once")
	}
}

func TestQueueLimitCancelAndRetry(t *testing.T) {
	block := make(chan struct{})
	m, _ := New(context.Background(), "", 1, func(ctx context.Context, tk Task) (string, error) {
		select {
		case <-block:
			return "ok", nil
		case <-ctx.Done():
			return "", ctx.Err()
		}
	})
	m.Create("first", "run")
	for i := 0; i < MaxQueued; i++ {
		if _, err := m.Create("q", "queued"); err != nil {
			t.Fatalf("i=%d %v", i, err)
		}
	}
	if _, err := m.Create("x", "overflow"); err == nil || !strings.Contains(err.Error(), "queue is full") {
		t.Fatalf("queue must cap at %d: %v", MaxQueued, err)
	}
	if _, err := m.Create("x", " "); err == nil {
		t.Fatal("empty brief must be refused")
	}
	if err := m.Cancel("t1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if tk, _ := m.Get("t1"); tk.Status != Cancelled {
		t.Fatalf("%+v", tk)
	}
	if tk, _ := m.Get("t2"); tk.Status != Running {
		t.Fatalf("next queued task must start after a cancel: %+v", tk)
	}
	if m.Retry("t2") == nil {
		t.Fatal("running task cannot be retried")
	}
	if err := m.Retry("t1"); err != nil {
		t.Fatal(err)
	}
	close(block)
	m.Drain()
}

func TestRestartRecoveryAndWatermark(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coord.json")
	block := make(chan struct{})
	m, _ := New(context.Background(), path, 1, func(ctx context.Context, tk Task) (string, error) {
		if tk.ID == "t1" {
			return "finished before crash", nil
		}
		<-block
		return "", nil
	})
	m.Create("a", "one")
	m.Create("b", "two")
	time.Sleep(60 * time.Millisecond)
	if got := m.Pending(); len(got) != 1 || got[0].ID != "t1" {
		t.Fatalf("%+v", got)
	}
	// "crash": new manager over the same file
	m2, err := New(context.Background(), path, 1, func(ctx context.Context, tk Task) (string, error) { return "redo", nil })
	if err != nil {
		t.Fatal(err)
	}
	t2, _ := m2.Get("t2")
	if t2.Status != Interrupted {
		t.Fatalf("running task must be marked interrupted, got %s", t2.Status)
	}
	got := m2.Pending()
	if len(got) != 1 || got[0].ID != "t2" {
		t.Fatalf("t1 was already delivered and must not be redelivered: %+v", got)
	}
	if err := m2.Retry("t2"); err != nil {
		t.Fatal(err)
	}
	w, _ := m2.Wait(context.Background(), "t2")
	if w.Status != Done || w.Report != "redo" {
		t.Fatalf("%+v", w)
	}
	if tk, _ := m2.Create("c", "three"); tk.ID != "t3" {
		t.Fatalf("ids must continue after restart: %s", tk.ID)
	}
	close(block)
	m.Drain()
	m2.Drain()
}

func TestReportBoundsAndLedger(t *testing.T) {
	long := strings.Repeat("x", 10000) + "CONCLUSION"
	r := FormatReport(Task{ID: "t1", Title: "T", Status: Done, Report: long})
	if len(r) > 3200 || !strings.Contains(r, "CONCLUSION") || !strings.Contains(r, "omitted") {
		t.Fatalf("head+tail bound: %d", len(r))
	}
	if !strings.Contains(FormatReport(Task{ID: "t2", Status: Failed, Error: "boom"}), "error: boom") {
		t.Fatal("error shown")
	}
	m, _ := New(context.Background(), "", 1, func(ctx context.Context, tk Task) (string, error) { return "", fmt.Errorf("bad") })
	for i := 0; i < 40; i++ {
		m.mu.Lock()
		m.tasks = append(m.tasks, &Task{ID: fmt.Sprintf("t%d", i), Title: strings.Repeat("w", 60), Status: Done, Created: time.Now()})
		m.mu.Unlock()
	}
	if l := m.Ledger(); len(l) > 2200 || !strings.Contains(l, "omitted") {
		t.Fatalf("ledger must stay small: %d", len(l))
	}
	if !strings.Contains(MergeReports([]Task{{ID: "a"}, {ID: "b"}}), `id="b"`) {
		t.Fatal("merge")
	}
}

func TestPartialStatusBudgetResetAndSummary(t *testing.T) {
	var calls int32
	m, err := New(context.Background(), "", 1, func(ctx context.Context, tk Task) (string, error) {
		if atomic.AddInt32(&calls, 1) == 1 {
			return "", NewPartial("turn budget exhausted (5/5)")
		}
		return "finished after retry", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateBudget("job", "do it", "", false, Budget{MaxTurns: 5, MaxUSD: 1}); err != nil {
		t.Fatal(err)
	}
	w, err := m.Wait(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if w.Status != Partial || w.Error != "turn budget exhausted (5/5)" {
		t.Fatalf("budget stop must end partial with the reason, got %+v", w)
	}
	if rep := FormatReport(w); !strings.Contains(rep, "partial: turn budget exhausted") {
		t.Fatalf("reason must be in the report:\n%s", rep)
	}
	m.AddUsage("t1", 5, 1.25)
	if l := m.Ledger(); !strings.Contains(l, "budget 5/5 turns, $1.2500/$1.0000") {
		t.Fatalf("ledger must show the budget:\n%s", l)
	}
	if sum := m.BudgetSummary(); !strings.Contains(sum, "5 turn(s), $1.2500 spent") || !strings.Contains(sum, "USD caps sum to $1.0000") {
		t.Fatalf("budget summary wrong: %s", sum)
	}
	if err := m.RetryWithBudget("t1", Budget{MaxTurns: -1}); err == nil {
		t.Fatal("negative budget must be refused")
	}
	if err := m.RetryWithBudget("t1", Budget{MaxTurns: 10}); err != nil {
		t.Fatal(err)
	}
	w, err = m.Wait(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if w.Status != Done || w.Report != "finished after retry" || w.Attempts != 2 {
		t.Fatalf("retried partial must finish: %+v", w)
	}
	// A new limit resets only its own counter; the USD spend stays cumulative.
	if w.MaxTurns != 10 || w.SpentTurns != 0 || w.MaxUSD != 1 || w.SpentUSD != 1.25 {
		t.Fatalf("new turn limit must reset spent turns only: %+v", w)
	}
	if err := m.Retry("t1"); err == nil {
		t.Fatal("a done task cannot be retried")
	}
	if _, err := m.CreateBudget("x", "y", "", false, Budget{MaxUSD: -0.5}); err == nil {
		t.Fatal("negative USD budget must be refused")
	}
}

func TestLinkRunAndWorktreePersistAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "coord.json")
	block := make(chan struct{})
	m, _ := New(context.Background(), path, 1, func(ctx context.Context, tk Task) (string, error) {
		<-block
		return "late", nil
	})
	m.Create("a", "one")
	if tk, _ := m.Get("t1"); tk.Status != Running {
		t.Fatalf("task should be running: %+v", tk)
	}
	m.LinkRun("t1", "20260101-120000-abcd")
	m.SetWorktree("t1", "/tmp/gif-worktree-123/wt")

	m2, err := New(context.Background(), path, 1, func(ctx context.Context, tk Task) (string, error) { return "redo", nil })
	if err != nil {
		t.Fatal(err)
	}
	tk, _ := m2.Get("t1")
	if tk.RunID != "20260101-120000-abcd" || tk.Worktree != "/tmp/gif-worktree-123/wt" || tk.Status != Interrupted || tk.Attempts != 1 {
		t.Fatalf("run/worktree linkage must survive the restart: %+v", tk)
	}
	close(block)
	m.Drain()
	m2.Drain()
}

func TestDepsGroupAndMessaging(t *testing.T) {
	var ran []string
	m, err := NewWithLimits(context.Background(), "", Limits{MaxParallel: 2, MaxQueued: 20, MaxInbox: 10, MaxBroadcast: 50}, func(ctx context.Context, tk Task) (string, error) {
		ran = append(ran, tk.ID)
		// simulate reading inbox
		_ = tk
		return "ok " + tk.ID, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	a, err := m.CreateSpec(TaskSpec{Title: "a", Brief: "do a", Group: "g1"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := m.CreateSpec(TaskSpec{Title: "b", Brief: "do b", Group: "g1", DependsOn: []string{a.ID}})
	if err != nil {
		t.Fatal(err)
	}
	// b depends on a, so it should not run before a completes.
	m.Drain()
	time.Sleep(50 * time.Millisecond)
	m.Drain()
	ga, _ := m.Get(a.ID)
	gb, _ := m.Get(b.ID)
	if ga.Status != Done || gb.Status != Done {
		t.Fatalf("statuses: a=%s b=%s", ga.Status, gb.Status)
	}
	if len(ran) != 2 || ran[0] != a.ID || ran[1] != b.ID {
		t.Fatalf("run order: %v", ran)
	}

	// messaging
	if _, err := m.SendMessage(Message{From: "coordinator", To: "all", Topic: "info", Body: "hello all"}); err == nil {
		t.Fatal("broadcast to no active tasks should fail")
	}
	// create running task to receive message
	block := make(chan struct{})
	m2, _ := NewWithLimits(context.Background(), "", Limits{MaxParallel: 1, MaxQueued: 10, MaxInbox: 10, MaxBroadcast: 10}, func(ctx context.Context, tk Task) (string, error) {
		<-block
		return "done", nil
	})
	t1, _ := m2.CreateSpec(TaskSpec{Title: "r1", Brief: "run", Group: "g"})
	t2, _ := m2.CreateSpec(TaskSpec{Title: "r2", Brief: "run2", Group: "g"})
	time.Sleep(30 * time.Millisecond)
	msg, err := m2.SendMessage(Message{From: t1.ID, To: "group:g", Topic: "claim", Kind: "broadcast", Body: "I own file X"})
	if err != nil {
		t.Fatal(err)
	}
	if msg.ID == "" {
		t.Fatal("msg id")
	}
	msgs := m2.TakeMessages(t2.ID)
	if len(msgs) == 0 || !strings.Contains(msgs[0], "I own file X") {
		t.Fatalf("inbox: %v", msgs)
	}
	// direct
	if _, err := m2.SendMessage(Message{From: "coordinator", To: t1.ID, Topic: "steer", Body: "focus"}); err != nil {
		t.Fatal(err)
	}
	got := m2.TakeMessages(t1.ID)
	found := false
	for _, m := range got {
		if strings.Contains(m, "focus") {
			found = true
		}
	}
	if !found {
		t.Fatalf("direct: %v", got)
	}
	close(block)
	m2.Drain()
	_ = t2
	_ = m2
}

func TestFanoutAndDepthLimits(t *testing.T) {
	block := make(chan struct{})
	m, err := NewWithLimits(context.Background(), "", Limits{MaxParallel: 1, MaxQueued: 50, MaxFanout: 2, MaxDepth: 2, MaxInbox: 10, MaxBroadcast: 10}, func(ctx context.Context, tk Task) (string, error) {
		<-block
		return "ok", nil
	})
	if err != nil {
		t.Fatal(err)
	}
	root, err := m.CreateSpec(TaskSpec{Title: "root", Brief: "root"})
	if err != nil {
		t.Fatal(err)
	}
	// root is running; children are queued (active) so fanout counts them.
	if _, err := m.CreateSpec(TaskSpec{Title: "c1", Brief: "c1", ParentID: root.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateSpec(TaskSpec{Title: "c2", Brief: "c2", ParentID: root.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateSpec(TaskSpec{Title: "c3", Brief: "c3", ParentID: root.ID}); err == nil || !strings.Contains(err.Error(), "max_fanout") {
		t.Fatalf("expected fanout cap, got %v", err)
	}
	// depth: parent depth + 1 must be <= MaxDepth.
	lead, err := m.CreateSpec(TaskSpec{Title: "lead", Brief: "lead"})
	if err != nil {
		t.Fatal(err)
	}
	gc, err := m.CreateSpec(TaskSpec{Title: "gc", Brief: "gc", ParentID: lead.ID})
	if err != nil {
		t.Fatal(err)
	}
	ggc, err := m.CreateSpec(TaskSpec{Title: "ggc", Brief: "ggc", ParentID: gc.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.CreateSpec(TaskSpec{Title: "gggc", Brief: "gggc", ParentID: ggc.ID}); err == nil || !strings.Contains(err.Error(), "max_depth") {
		t.Fatalf("expected depth cap, got %v", err)
	}
	close(block)
	m.Drain()
}
