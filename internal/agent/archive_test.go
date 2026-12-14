package agent

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/llm"
)

func convo(n int) []llm.Message {
	msgs := []llm.Message{{Role: "user", Content: "fix the parser"}, {Role: "assistant", Content: "ok"}}
	msgs = append(msgs, llm.Message{Role: "user", Content: "IMPORTANT: never touch vendor/ and keep Go 1.21 compatibility"})
	for i := 0; i < n; i++ {
		msgs = append(msgs, llm.Message{Role: "assistant", Content: fmt.Sprintf("reading file %d", i)})
		msgs = append(msgs, llm.Message{Role: "tool", Content: fmt.Sprintf("line one of file%d\n%s", i, strings.Repeat("filler text ", 200))})
	}
	msgs = append(msgs, llm.Message{Role: "tool", Content: "unique marker: the secret path is internal/zebra/quux.go\n" + strings.Repeat("x ", 50)})
	return msgs
}

func TestCompactionArchivesLedgersAndSearches(t *testing.T) {
	arch := &Archive{}
	opts := Options{MaxContextTokens: 3000, Archive: arch}
	msgs := convo(12)
	// keep the marker in the removable middle
	msgs = append(msgs, convo(6)[3:]...)
	out := maybeCompact(context.Background(), msgs, opts, 1)
	if len(out) >= len(msgs) {
		t.Fatal("expected compaction")
	}
	summary := out[2].Content
	if !strings.Contains(summary, "never touch vendor/") {
		t.Fatalf("user constraints must survive compaction:\n%s", summary)
	}
	if !strings.Contains(summary, "history_search") {
		t.Fatal("summary must tell the model detail is retrievable")
	}
	if got := arch.Search("zebra quux path", 3); !strings.Contains(got, "internal/zebra/quux.go") {
		t.Fatalf("archive search must recover compacted detail:\n%s", got)
	}
	if got := arch.Search("nonexistent gibberish term", 3); !strings.Contains(got, "no earlier message") {
		t.Fatal(got)
	}
	if (*Archive)(nil).Len() != 0 || !strings.Contains((&Archive{}).Search("x", 1), "nothing has been compacted") {
		t.Fatal("empty archive behaviour")
	}
}

func TestLedgerSurvivesSecondCompaction(t *testing.T) {
	arch := &Archive{}
	opts := Options{MaxContextTokens: 3000, Archive: arch}
	out := maybeCompact(context.Background(), convo(14), opts, 1)
	for i := 0; i < 14; i++ {
		out = append(out, llm.Message{Role: "assistant", Content: "more"}, llm.Message{Role: "tool", Content: strings.Repeat("later output ", 300)})
	}
	out2 := maybeCompact(context.Background(), out, opts, 2)
	if !strings.Contains(out2[2].Content, "never touch vendor/") {
		t.Fatalf("constraints must persist across repeated compaction:\n%s", out2[2].Content)
	}
}

func TestSoftRatioCompactsEarlier(t *testing.T) {
	msgs := convo(8)
	est := estimateTokens(msgs)
	opts := Options{MaxContextTokens: est + 100}
	if len(maybeCompact(context.Background(), msgs, opts, 1)) != len(msgs) {
		t.Fatal("under the hard limit: no compaction")
	}
	opts.CompactSoftRatio = 0.6
	if len(maybeCompact(context.Background(), msgs, opts, 1)) >= len(msgs) {
		t.Fatal("soft ratio 0.6 must compact at 60% of the budget")
	}
}

func TestLedgerIsBounded(t *testing.T) {
	var rm []llm.Message
	for i := 0; i < 40; i++ {
		rm = append(rm, llm.Message{Role: "user", Content: strings.Repeat(fmt.Sprintf("rule%d ", i), 60)})
	}
	if l := ledger(rm); len(l)/4 > ledgerBudgetTokens+20 || !strings.Contains(l, "rule39") {
		t.Fatalf("ledger must be ≤%d tokens and prefer recent rules (%d)", ledgerBudgetTokens, len(l)/4)
	}
}
