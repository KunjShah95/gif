package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/project"
)

// gif attach: thin client for `gif serve-api` (OpenCode `attach` parity).
// The server owns the workspace, model and tools; this client only starts
// a run and renders its streamed events, so the heavy lifting (and API
// keys) never leave the serve-api process. The bearer token comes from
// -token or GIF_API_TOKEN (serve-api prints a generated one-time token at
// startup when the env var is unset).

func cmdAttach(args []string) error {
	fs := flag.NewFlagSet("attach", flag.ExitOnError)
	server := fs.String("server", "http://127.0.0.1:4096", "serve-api base URL")
	tokenF := fs.String("token", "", "bearer token (or GIF_API_TOKEN)")
	task := fs.String("task", "", "task to run on the server (omit with -run/-list)")
	followID := fs.String("run", "", "follow an existing run id's events instead of starting a run")
	listF := fs.Bool("list", false, "list runs on the server and exit")
	modeF := fs.String("mode", "", "agent mode: build|plan|readonly")
	maxTurns := fs.Int("max-turns", 0, "max agent turns (0 = server default)")
	_ = fs.Parse(args)
	if strings.TrimSpace(*task) == "" && fs.NArg() > 0 && *followID == "" && !*listF {
		*task = strings.Join(fs.Args(), " ")
	}
	if *followID == "" && !*listF && strings.TrimSpace(*task) == "" {
		return fmt.Errorf("attach: -task is required (or -run ID to follow, -list to list; usage: gif attach -server URL -task \"...\")")
	}
	token := strings.TrimSpace(*tokenF)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("GIF_API_TOKEN"))
	}
	if token == "" {
		return fmt.Errorf("attach: no token: pass -token or set GIF_API_TOKEN (serve-api prints its one-time token at startup)")
	}
	mode := project.NormalizeModeName(*modeF)
	if *modeF != "" {
		if _, ok := project.LookupMode(mode); !ok {
			return fmt.Errorf("attach: invalid mode %q (want %s)", *modeF, project.ModeNames())
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	if *listF {
		return apiListRuns(ctx, *server, token, os.Stdout)
	}
	id := strings.TrimSpace(*followID)
	if id == "" {
		var err error
		id, err = apiCreateRun(ctx, *server, token, apiRunRequest{Task: *task, Mode: mode, MaxTurns: *maxTurns})
		if err != nil {
			return err
		}
	}
	fmt.Fprintf(os.Stderr, "gif attach: run %s on %s\n", id, *server)
	// Ctrl+C cancels the run ON THE SERVER (then keeps streaming until
	// it ends) instead of orphaning it; a second Ctrl+C detaches now.
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, os.Interrupt)
	defer signal.Stop(sigCh)
	go func() {
		<-sigCh
		fmt.Fprintln(os.Stderr, "\nattach: cancelling run on server (Ctrl+C again to detach)...")
		cctx, ccancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer ccancel()
		_ = apiCancelRun(cctx, *server, token, id)
		<-sigCh
		os.Exit(130)
	}()
	return apiStreamRun(ctx, *server, token, id, os.Stdout)
}

func apiURL(server, path string) string {
	return strings.TrimSuffix(server, "/") + path
}

func apiCreateRun(ctx context.Context, server, token string, req apiRunRequest) (string, error) {
	body, _ := json.Marshal(req)
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(server, "/api/runs"), bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return "", fmt.Errorf("attach: cannot reach serve-api at %s: %w", server, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusAccepted {
		return "", fmt.Errorf("attach: create run: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	var started struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(b, &started); err != nil || started.ID == "" {
		return "", fmt.Errorf("attach: bad create-run response %q: %v", string(b), err)
	}
	return started.ID, nil
}

// apiCancelRun asks the server to cancel a live run. A 404 (already
// finished) is not an error.
func apiCancelRun(ctx context.Context, server, token, id string) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, apiURL(server, "/api/runs/"+id+"/cancel"), nil)
	if err != nil {
		return err
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusNotFound {
		return fmt.Errorf("attach: cancel: %s", resp.Status)
	}
	return nil
}

// apiStreamRun renders a run's SSE events until the stream ends. Shell
// chunks print verbatim (they already end with newlines); other kinds
// print a compact one-line summary. Full events stay in the server store.
func apiStreamRun(ctx context.Context, server, token, id string, out io.Writer) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL(server, "/api/runs/"+id+"/events"), nil)
	if err != nil {
		return err
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	httpReq.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("attach: cannot reach serve-api at %s: %w", server, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return fmt.Errorf("attach: events: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 16<<20)
	kind := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			kind = strings.TrimSpace(strings.TrimPrefix(line, "event: "))
			if kind == "end" {
				return nil
			}
		case strings.HasPrefix(line, "data: "):
			renderAttachEvent(out, kind, []byte(strings.TrimPrefix(line, "data: ")))
		}
	}
	if err := sc.Err(); err != nil {
		return fmt.Errorf("attach: event stream: %w", err)
	}
	return nil
}

// apiListRuns prints the server's runs (newest first) as a compact table.
func apiListRuns(ctx context.Context, server, token string, out io.Writer) error {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL(server, "/api/runs?limit=20"), nil)
	if err != nil {
		return err
	}
	httpReq.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		return fmt.Errorf("attach: cannot reach serve-api at %s: %w", server, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("attach: list runs: %s: %s", resp.Status, strings.TrimSpace(string(b)))
	}
	var runs []struct {
		ID        string `json:"id"`
		Task      string `json:"task"`
		Status    string `json:"status"`
		Turns     int    `json:"turns"`
		StartedAt string `json:"started_at"`
	}
	if err := json.Unmarshal(b, &runs); err != nil {
		return fmt.Errorf("attach: bad runs response: %w", err)
	}
	if len(runs) == 0 {
		fmt.Fprintln(out, "no runs on this server yet")
		return nil
	}
	for _, r := range runs {
		fmt.Fprintf(out, "%s  %-10s turns=%-4d %s  %s\n", r.ID, r.Status, r.Turns, r.StartedAt, truncate(strings.TrimSpace(r.Task), 60))
	}
	return nil
}

func renderAttachEvent(out io.Writer, kind string, data []byte) {
	var ev struct {
		Kind    string         `json:"kind"`
		Payload map[string]any `json:"payload"`
	}
	if err := json.Unmarshal(data, &ev); err != nil {
		return
	}
	if ev.Kind != "" {
		kind = ev.Kind
	}
	p := ev.Payload
	switch kind {
	case "shell_output":
		if chunk, ok := p["chunk"].(string); ok {
			fmt.Fprint(out, chunk)
		}
	case "llm":
		if txt, ok := p["text"].(string); ok && strings.TrimSpace(txt) != "" {
			fmt.Fprintf(out, "%s\n", txt)
		}
	case "tool":
		fmt.Fprintf(out, "[tool %v]\n", p["tool"])
	case "checker":
		fmt.Fprintf(out, "[checker] %v pass=%v\n", p["command"], p["pass"])
	case "mode":
		fmt.Fprintf(out, "[mode] %v\n", p["mode"])
	case "api_finished", "finished":
		fmt.Fprintf(out, "[%s] status=%v turns=%v", kind, p["status"], p["turns"])
		if note, ok := p["note"].(string); ok && note != "" {
			fmt.Fprintf(out, " note=%s", note)
		}
		if fin, ok := p["final"].(string); ok && fin != "" {
			fmt.Fprintf(out, "\n%s", fin)
		}
		fmt.Fprint(out, "\n")
	}
}
