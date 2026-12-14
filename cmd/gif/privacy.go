package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
)

// cmdPrivacy explains exactly where GIF keeps data and what leaves the
// machine. It performs no network calls.
func cmdPrivacy(args []string) error {
	fs := flag.NewFlagSet("privacy", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	_ = fs.Parse(args)
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	cfgDir, _ := os.UserConfigDir()
	data := filepath.Join(root, ".gif")
	fmt.Printf(`GIF local-data summary

Where your data lives (on this device only):
  %s
    runs/<id>/meta.json      task, start time
    runs/<id>/events.jsonl   transcript (LLM text, tool calls/results)
    runs/<id>/audit.jsonl    policy decisions
    runs/<id>/checkpoints/   workspace snapshots before mutations
    index.json              code index for RAG-lite
    lessons.json            sleep-time consolidation notes
  TUI preferences: %s

What leaves this device:
  - Your prompts, file excerpts and tool results are sent ONLY to the
    LLM provider endpoint you selected (and to a TTS/STT provider when
    you enable voice). GIF has no telemetry, analytics, crash upload or
    cloud sync of its own. (Opt-in exception: GIF_OTEL_EXPORTER=file|http
    exports OpenTelemetry spans/metrics - names, counts and durations only,
    unless you also set GIF_OTEL_INCLUDE_CONTENT=1; see docs/23. It's off by
    default and no endpoint/token can come from gif.yaml.)
  - Web access is OFF by default. Only if you opt in (GIF_WEBSEARCH=
    duckduckgo|searxng|brave|tavily|exa, or websearch: in gif.yaml) can the
    agent send search queries (and fetch public pages) to that service.
    Queries or URLs that contain secret-looking files or API-key shapes are
    refused, and private/loopback addresses are never fetched.
  - API keys come from environment variables or, if you ran gif auth login
    (or /connect), from the user-config auth store (0600 / owner-only ACL,
    outside the workspace). They are never written to .gif or gif.yaml.
  - 'gif catalog refresh' downloads the public models.dev model list (limits,
    prices) once, when YOU run it. It sends no prompts or keys; nothing is
    fetched in the background.

Keep it private / wipe it:
  - .gif/ is git-ignored by default; do not commit it.
  - Delete %s to erase every local run, index, lesson and checkpoint.
  - Use a local provider (ollama, lmstudio, vllm, llamacpp) for fully
    offline operation: gif run -provider ollama -model <tag> ...
`, data, filepath.Join(cfgDir, "gif"), data)
	return nil
}
