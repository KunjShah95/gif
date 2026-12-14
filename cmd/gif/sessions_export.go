package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"html"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/KunjShah95/gif/internal/store"
)

// cmdSessionsFork implements `gif sessions fork <run-id> [-at SEQ]` and
// `gif sessions clone <run-id>` (pi parity): branch a recorded run at a
// transcript sequence point, or clone it whole, without touching the
// original. Resume the branch with `gif run -resume <new-id>`.
func cmdSessionsFork(args []string, clone bool) error {
	name := "sessions fork"
	if clone {
		name = "sessions clone"
	}
	fs := flag.NewFlagSet(name, flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	at := fs.Int("at", 0, "fork point: keep events up to this seq (0 = whole run; fork only)")
	_ = fs.Parse(intersperseFlags(args))
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: gif %s [-workspace DIR] [-at SEQ] <run-id>", name)
	}
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	st, err := store.Open(root)
	if err != nil {
		return err
	}
	upTo := *at
	if clone {
		upTo = 0
	}
	newID, err := st.ForkRun(fs.Arg(0), upTo)
	if err != nil {
		return err
	}
	verb := "forked"
	if clone {
		verb = "cloned"
	}
	fmt.Printf("%s %s -> %s\n", verb, fs.Arg(0), newID)
	fmt.Printf("resume with: gif run -resume %s\n", newID)
	return nil
}

// cmdSessionsExport implements `gif sessions export <run-id>` (pi parity
// with --export): render one recorded run as standalone HTML (default),
// markdown, or JSON.
func cmdSessionsExport(args []string) error {
	fs := flag.NewFlagSet("sessions export", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	format := fs.String("format", "html", "output format: html | md | json")
	outPath := fs.String("o", "", "write to this file instead of stdout")
	_ = fs.Parse(intersperseFlags(args))
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: gif sessions export [-workspace DIR] [-format html|md|json] [-o FILE] <run-id>")
	}
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	content, err := renderExport(root, fs.Arg(0), *format)
	if err != nil {
		return err
	}
	if *outPath == "" {
		fmt.Print(content)
		return nil
	}
	if err := os.WriteFile(*outPath, []byte(content), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "export written: %s\n", *outPath)
	return nil
}

type exportRun struct {
	RunID     string        `json:"run_id"`
	Task      string        `json:"task"`
	StartedAt string        `json:"started_at,omitempty"`
	Status    string        `json:"status"`
	Turns     int           `json:"turns"`
	Events    []store.Event `json:"events"`
}

func loadExportRun(root, runID string) (exportRun, error) {
	if !store.ValidRunID(runID) {
		return exportRun{}, fmt.Errorf("invalid run id %q (list ids with: gif sessions)", runID)
	}
	st, err := store.Open(root)
	if err != nil {
		return exportRun{}, err
	}
	if _, err := os.Stat(st.RunDir(runID)); err != nil {
		return exportRun{}, fmt.Errorf("no such run %q under %s", runID, filepath.Join(root, ".gif", "runs"))
	}
	r := exportRun{RunID: runID, Status: "unfinished"}
	if data, err := os.ReadFile(filepath.Join(st.RunDir(runID), "meta.json")); err == nil {
		var meta struct {
			Task      string `json:"task"`
			StartedAt string `json:"started_at"`
		}
		_ = json.Unmarshal(data, &meta)
		r.Task, r.StartedAt = meta.Task, meta.StartedAt
	}
	evs, err := st.ReadEvents(runID)
	if err != nil {
		return exportRun{}, err
	}
	r.Events = evs
	for _, ev := range evs {
		if ev.Kind == "finished" || ev.Kind == "api_finished" {
			if s, _ := ev.Payload["status"].(string); s != "" {
				r.Status = s
			}
			if n, ok := ev.Payload["turns"].(float64); ok {
				r.Turns = int(n)
			}
		}
	}
	return r, nil
}

func renderExport(root, runID, format string) (string, error) {
	r, err := loadExportRun(root, runID)
	if err != nil {
		return "", err
	}
	switch strings.ToLower(format) {
	case "json":
		data, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			return "", err
		}
		return string(data) + "\n", nil
	case "md", "markdown":
		var b strings.Builder
		fmt.Fprintf(&b, "# gif run %s\n\n- task: %s\n- status: %s · turns: %d\n- started: %s\n", r.RunID, r.Task, r.Status, r.Turns, r.StartedAt)
		for i, ev := range r.Events {
			payload, _ := json.MarshalIndent(ev.Payload, "", "  ")
			fmt.Fprintf(&b, "\n## %d. %s\n\n```json\n%s\n```\n", i+1, ev.Kind, payload)
		}
		return b.String(), nil
	case "html", "":
		var b strings.Builder
		b.WriteString("<!DOCTYPE html>\n<html lang=\"en\"><head><meta charset=\"utf-8\"><title>gif run ")
		b.WriteString(html.EscapeString(r.RunID))
		b.WriteString("</title><style>")
		b.WriteString("body{font:15px/1.5 system-ui,sans-serif;background:#141310;color:#ebe7db;margin:2rem auto;max-width:900px;padding:0 1rem}h1{font-size:1.4rem}pre{background:#1c1b17;border:1px solid #333;padding:.75rem;overflow:auto;border-radius:8px}.ev{margin:1rem 0}.k{color:#a9cf8e;font-family:monospace}.m{color:#8f8b7e;font-size:.85rem}</style></head><body>\n")
		fmt.Fprintf(&b, "<h1>%s</h1><p class=\"m\">run %s · status %s · turns %d · started %s</p>\n", html.EscapeString(r.Task), html.EscapeString(r.RunID), html.EscapeString(r.Status), r.Turns, html.EscapeString(r.StartedAt))
		for i, ev := range r.Events {
			payload, _ := json.MarshalIndent(ev.Payload, "", "  ")
			fmt.Fprintf(&b, "<section class=\"ev\"><span class=\"k\">%d. %s</span><pre>%s</pre></section>\n", i+1, html.EscapeString(ev.Kind), html.EscapeString(string(payload)))
		}
		b.WriteString("</body></html>\n")
		return b.String(), nil
	}
	return "", fmt.Errorf("unknown export format %q (want html|md|json)", format)
}

// intersperseFlags hoists flags ahead of positionals so both
// `sessions fork -at 2 <id>` and `sessions fork <id> -at 2` work (Go's
// flag package stops at the first non-flag argument).
func intersperseFlags(args []string) []string {
	valueFlags := map[string]bool{"workspace": true, "at": true, "format": true, "o": true, "limit": true, "keep": true, "older-than": true}
	boolFlags := map[string]bool{"apply": true, "json": true}
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && a != "-" {
			name := strings.TrimLeft(a, "-")
			flags = append(flags, a)
			if !strings.Contains(name, "=") && valueFlags[name] && !boolFlags[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return append(flags, pos...)
}

// gistArgs builds the `gh gist create` argv for a share (issue #89).
// Private by default: session exports can contain prompts, tool output
// and file contents.
func gistArgs(public bool, file string) []string {
	args := []string{"gist", "create"}
	if public {
		args = append(args, "--public")
	}
	return append(args, file)
}

// cmdSessionsShare implements `gif sessions share <run-id> --yes` (pi
// /share parity): renders the HTML export and uploads it as a GitHub
// gist via the gh CLI, printing the gist URL. Requires --yes and gh;
// the export can contain secrets, so there is no implicit sharing.
func cmdSessionsShare(args []string) error {
	fs := flag.NewFlagSet("sessions share", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	yes := fs.Bool("yes", false, "confirm publishing the session export (can contain secrets)")
	public := fs.Bool("public", false, "create a public gist (default: private)")
	_ = fs.Parse(intersperseFlags(args))
	if fs.NArg() != 1 {
		return fmt.Errorf("usage: gif sessions share [-workspace DIR] --yes [--public] <run-id>")
	}
	if !*yes {
		return fmt.Errorf("refusing to share without --yes: session exports can contain prompts, tool output and file contents (review first with: gif sessions export %s)", fs.Arg(0))
	}
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	gh, err := exec.LookPath("gh")
	if err != nil {
		return fmt.Errorf("share needs the GitHub CLI (gh) on PATH: %w", err)
	}
	content, err := renderExport(root, fs.Arg(0), "html")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp("", "gif-session-"+fs.Arg(0)+"-*.html")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return err
	}
	_ = tmp.Close()
	out, err := exec.Command(gh, gistArgs(*public, tmp.Name())...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("gh gist create: %v: %s", err, strings.TrimSpace(string(out)))
	}
	fmt.Print(string(out))
	if !strings.HasSuffix(string(out), "\n") {
		fmt.Println()
	}
	return nil
}
