package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/store"
)

// cmdSessions lists past runs stored under <workspace>/.gif/runs. Everything
// stays on this device; the command only reads local JSONL.
func cmdSessions(args []string) error {
	if len(args) > 0 {
		switch args[0] {
		case "prune":
			return cmdSessionsPrune(args[1:])
		case "fork":
			return cmdSessionsFork(args[1:], false)
		case "clone":
			return cmdSessionsFork(args[1:], true)
		case "export":
			return cmdSessionsExport(args[1:])
		case "share":
			return cmdSessionsShare(args[1:])
		}
	}
	fs := flag.NewFlagSet("sessions", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	asJSON := fs.Bool("json", false, "machine-readable output")
	limit := fs.Int("limit", 30, "max runs to show (0 = all)")
	_ = fs.Parse(args)
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	st, err := store.Open(root)
	if err != nil {
		return err
	}
	runs, err := st.ListRuns()
	if err != nil {
		return err
	}
	if *limit > 0 && len(runs) > *limit {
		runs = runs[:*limit]
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(runs)
	}
	if len(runs) == 0 {
		fmt.Printf("no sessions in %s yet (run `gif run` first)\n", filepath.Join(root, ".gif", "runs"))
		return nil
	}
	fmt.Printf("sessions in %s\n", filepath.Join(root, ".gif", "runs"))
	fmt.Printf("%-24s %-10s %-6s %s\n", "RUN ID", "STATUS", "TURNS", "TASK")
	byID := map[string]string{}
	for _, r := range runs {
		byID[r.ID] = r.ForkedFrom
	}
	depthOf := func(id string) int {
		d, seen := 0, map[string]bool{}
		for cur := byID[id]; cur != "" && !seen[cur] && d < 8; cur = byID[cur] {
			seen[cur] = true
			d++
		}
		return d
	}
	for _, r := range runs {
		indent := ""
		if d := depthOf(r.ID); d > 0 {
			indent = strings.Repeat("  ", d) + "⤷ "
		}
		fmt.Printf("%s%-24s %-10s %-6d %s\n", indent, r.ID, r.Status, r.Turns, truncate(firstLine(r.Task), 60))
	}
	fmt.Println("\nresume one with: gif run -resume <RUN ID> [-task \"next step\"]  (or -continue for the newest, sessions fork/clone to branch, sessions export to render)")
	return nil
}

// loadResume reconstructs conversational history from a past run's local
// transcript so a new run can continue where it stopped.
func loadResume(root, runID string) ([]llm.Message, string, error) {
	if !store.ValidRunID(runID) {
		return nil, "", fmt.Errorf("invalid run id %q (list ids with: gif sessions)", runID)
	}
	st, err := store.Open(root)
	if err != nil {
		return nil, "", err
	}
	dir := st.RunDir(runID)
	if _, err := os.Stat(dir); err != nil {
		return nil, "", fmt.Errorf("no such run %q under %s (try: gif sessions)", runID, filepath.Join(root, ".gif", "runs"))
	}
	task := ""
	if data, err := os.ReadFile(filepath.Join(dir, "meta.json")); err == nil {
		var meta struct {
			Task string `json:"task"`
		}
		_ = json.Unmarshal(data, &meta)
		task = meta.Task
	}
	events, err := st.ReadEvents(runID)
	if err != nil {
		return nil, task, err
	}
	var hist []llm.Message
	// pending holds tool names from the most recent llm event that have no
	// recorded result yet. If the list is non-empty at the end, the process
	// died mid-call: the call may already have taken effect.
	var pending []string
	for _, ev := range events {
		switch ev.Kind {
		case "llm":
			text, _ := ev.Payload["text"].(string)
			if strings.TrimSpace(text) != "" {
				hist = append(hist, llm.Message{Role: "assistant", Content: text})
			}
			pending = toolCallNames(ev.Payload["tool_calls"])
		case "tool":
			name, _ := ev.Payload["tool"].(string)
			args, _ := ev.Payload["args"].(string)
			result, _ := ev.Payload["result"].(string)
			if len(pending) > 0 {
				pending = pending[1:] // results are recorded in call order
			}
			if strings.TrimSpace(result) != "" {
				msg := fmt.Sprintf("%s result:\n%s", name, result)
				if strings.TrimSpace(args) != "" {
					msg = fmt.Sprintf("%s(%s) result:\n%s", name, truncate(args, 1000), result)
				}
				hist = append(hist, llm.Message{Role: "tool", Content: msg})
			}
		case "checker_fail":
			pending = nil
			detail, _ := ev.Payload["detail"].(string)
			if strings.TrimSpace(detail) != "" {
				hist = append(hist, llm.Message{Role: "tool", Content: "checker output:\n" + detail})
			}
		}
	}
	if len(pending) > 0 {
		hist = append(hist, llm.Message{Role: "user", Content: fmt.Sprintf("Note: your previous run was interrupted after requesting tool call(s) %s, but no result was recorded for them \u2014 the call(s) may already have taken effect (files changed, command run). Check the current state (git status, re-read the touched files) before repeating any of those calls.", strings.Join(pending, ", "))})
	}
	const maxHistory = 20
	if len(hist) > maxHistory {
		hist = hist[len(hist)-maxHistory:]
	}
	return hist, task, nil
}

// toolCallNames extracts tool names from an llm event payload (names only;
// arguments are not recorded on that event).
func toolCallNames(v any) []string {
	list, _ := v.([]any)
	var out []string
	for _, it := range list {
		if name, ok := it.(string); ok && name != "" {
			out = append(out, name)
		}
	}
	return out
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

// cmdSessionsPrune implements `gif sessions prune` (issue #76): dry-run by
// default, mirroring `gif package prune`. Pass -apply to delete.
func cmdSessionsPrune(args []string) error {
	fs := flag.NewFlagSet("sessions prune", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	keep := fs.Int("keep", -1, "retain this many newest runs (-1 = unset)")
	older := fs.Duration("older-than", 0, "prune runs older than this duration (e.g. 720h)")
	apply := fs.Bool("apply", false, "actually delete (default is a dry-run listing)")
	asJSON := fs.Bool("json", false, "machine-readable output")
	_ = fs.Parse(args)
	if *keep < 0 && *older <= 0 {
		return fmt.Errorf("sessions prune needs -keep N or -older-than D (dry-run; add -apply to delete)")
	}
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	st, err := store.Open(root)
	if err != nil {
		return err
	}
	candidates, err := st.PruneRuns(store.PruneOptions{Keep: *keep, OlderThan: *older, Apply: *apply})
	if err != nil {
		return err
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if candidates == nil {
			candidates = []string{}
		}
		return enc.Encode(map[string]any{"candidates": candidates, "applied": *apply})
	}
	if len(candidates) == 0 {
		fmt.Println("nothing to prune")
		return nil
	}
	verb := "would prune"
	if *apply {
		verb = "pruned"
	}
	for _, id := range candidates {
		fmt.Printf("%s %s\n", verb, id)
	}
	if !*apply {
		fmt.Printf("dry-run only (%d run(s)): re-run with -apply to delete\n", len(candidates))
	}
	return nil
}
