package main

import (
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/store"
)

func TestRenderExportFormatsAndEscapes(t *testing.T) {
	ws := t.TempDir()
	st, err := store.Open(ws)
	if err != nil {
		t.Fatal(err)
	}
	id, _ := st.NewRun("export <script>alert(1)</script> task")
	_ = st.Event(id, "llm", map[string]any{"turn": 1, "text": "<b>hello</b>"})
	_ = st.Event(id, "tool", map[string]any{"tool": "read_file", "result": "ok"})
	_ = st.Event(id, "finished", map[string]any{"status": "done", "turns": 2})

	htmlOut, err := renderExport(ws, id, "html")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(htmlOut, "<!DOCTYPE html>") || !strings.Contains(htmlOut, "&lt;script&gt;") {
		t.Fatalf("html export must escape markup:\n%s", htmlOut[:400])
	}
	if strings.Contains(htmlOut, "<script>alert(1)</script>") {
		t.Fatal("html export must not embed raw script tags")
	}

	mdOut, err := renderExport(ws, id, "md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(mdOut, "## 1. llm") || !strings.Contains(mdOut, "status: done") {
		t.Fatalf("md export wrong:\n%s", mdOut)
	}

	jsonOut, err := renderExport(ws, id, "json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(jsonOut, "\"status\": \"done\"") || !strings.Contains(jsonOut, "\"run_id\"") {
		t.Fatalf("json export wrong:\n%s", jsonOut)
	}
	if _, err := renderExport(ws, id, "yaml"); err == nil {
		t.Fatal("unknown format must error")
	}
	if _, err := renderExport(ws, "../escape", "html"); err == nil {
		t.Fatal("traversal run id must error")
	}
}
