package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/KunjShah95/gif/internal/llm"
)

func TestStreamSinkLineBuffering(t *testing.T) {
	var chunks []string
	sink := &streamSink{onChunk: func(c string) { chunks = append(chunks, c) }}
	if _, err := sink.Write([]byte("no-new")); err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 0 {
		t.Fatalf("partial line must not flush early: %q", chunks)
	}
	if _, err := sink.Write([]byte("line\nyet-another\npartial-tail")); err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 || chunks[0] != "no-newline\n" || chunks[1] != "yet-another\n" {
		t.Fatalf("chunks = %q", chunks)
	}
	sink.Flush()
	if len(chunks) != 3 || chunks[2] != "partial-tail" {
		t.Fatalf("after Flush chunks = %q", chunks)
	}
	if !strings.Contains(sink.all.String(), "no-newline\nyet-another\npartial-tail") {
		t.Fatalf("accumulated = %q", sink.all.String())
	}
}

func TestRunShellStreamMatchesRunShell(t *testing.T) {
	dir := t.TempDir()
	cmd := "echo line-one && echo line-two"
	want, werr := RunShell(context.Background(), dir, cmd, 30*time.Second)
	if werr != nil {
		t.Fatalf("RunShell: %v out=%q", werr, want)
	}
	var chunks []string
	got, gerr := RunShellStream(context.Background(), dir, cmd, 30*time.Second, func(c string) {
		chunks = append(chunks, c)
	})
	if gerr != nil {
		t.Fatalf("RunShellStream: %v out=%q", gerr, got)
	}
	if got != want {
		t.Fatalf("stream result differs:\n got %q\nwant %q", got, want)
	}
	if joined := strings.Join(chunks, ""); !strings.Contains(joined, "line-one") || !strings.Contains(joined, "line-two") {
		t.Fatalf("chunks joined %q do not carry both lines (chunks=%q)", joined, chunks)
	}
	if len(chunks) < 2 {
		t.Fatalf("expected at least one chunk per line, got %d: %q", len(chunks), chunks)
	}
}

func TestRegistryShellStreamingRedactsChunks(t *testing.T) {
	var chunks []string
	r := Registry{Root: t.TempDir()}
	r.OnShellOutput = func(c string) { chunks = append(chunks, c) }
	out, err := r.Call(context.Background(), llm.ToolCall{
		Name: "run_command",
		Args: json.RawMessage(`{"command":"echo API_KEY=supersecret99"}`),
	})
	if err != nil {
		t.Fatalf("run_command: %v out=%q", err, out)
	}
	if len(chunks) == 0 {
		t.Fatal("expected streamed chunks, got none")
	}
	for _, c := range chunks {
		if strings.Contains(c, "supersecret99") {
			t.Fatalf("secret leaked in streamed chunk %q", c)
		}
	}
	if !strings.Contains(strings.Join(chunks, ""), "redacted") {
		t.Fatalf("chunks should carry the redaction marker: %q", chunks)
	}
}
