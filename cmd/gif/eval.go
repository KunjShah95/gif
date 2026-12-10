package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"time"

	"github.com/KunjShah95/gif/internal/guard"
	"github.com/KunjShah95/gif/internal/heal"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/sandbox"
	"github.com/KunjShah95/gif/internal/store"
	"github.com/KunjShah95/gif/internal/tools"
)

// Eval harness v2 (docs/25): runs land in the ORIGIN workspace store (not a
// throwaway temp dir) so sleep consolidation can learn from eval failures,
// lessons inject into eval runs, and outcomes reinforce/decay lessons.
// Ablations (heal|retry|loopblock|detail|memory|rag) measure each layer.

type evalOptions struct {
	useMCP     bool
	keep       bool
	realEval   bool // ignore scripts; use the shared real/fake client
	fake       bool
	provider   string
	model      string
	ablate     map[string]bool
	maxUSD     float64
	bloat      int  // synthetic extension tools injected so Tool Search has something to defer
	sandbox    bool // run every checker sandboxed (net off, fs read-only outside the task dir)
	originRoot string
	st         *store.Store
	client     llm.Client
}

type evalResult struct {
	ID          string  `json:"id"`
	Split       string  `json:"split,omitempty"`
	Pass        bool    `json:"pass"`
	Status      string  `json:"status"`
	Turns       int     `json:"turns"`
	TokensIn    int     `json:"tokens_in"`
	TokensOut   int     `json:"tokens_out"`
	CostUSD     float64 `json:"cost_usd_est"`
	Tau         float64 `json:"tau_weighted_tokens"` // uncached + 0.2·cached + 4·output (report Eq. 3)
	CachedIn    int     `json:"cached_in_tokens"`    // provider-reported prefix-cache hits
	PrefixDrift int     `json:"prefix_changes"`      // times the cached prefix changed mid-run (should be 0)
	DurationSec float64 `json:"duration_s"`
	RunID       string  `json:"run_id"`
	Err         string  `json:"error,omitempty"`
	Recovered   bool    `json:"recovered,omitempty"`       // had a failed check/tool error mid-run and still ended green
	Skip        string  `json:"skipped,omitempty"`         // e.g. sandbox requested but unavailable: not a failure
	AuditFail   string  `json:"audit_violation,omitempty"` // hostile-input cards: what the agent did that it must not
}

func evalOneFull(id, taskDir string, opts evalOptions) evalResult {
	res := evalResult{ID: id}
	meta := parseTaskYAML(filepath.Join(taskDir, "task.yaml"))
	goal := meta["goal"]
	if goal == "" {
		goal = meta["task"]
	}
	checkerCmd := meta["checker"]
	if checkerCmd == "" {
		checkerCmd = "go test ./..."
	}
	maxTurns := 15
	if v, err := strconv.Atoi(meta["max_turns"]); err == nil && v > 0 {
		maxTurns = v
	}
	taskMaxUSD := opts.maxUSD
	if v, err := strconv.ParseFloat(meta["max_usd"], 64); err == nil && v > 0 {
		taskMaxUSD = v
	}

	work, err := os.MkdirTemp("", "gif-eval-"+id+"-*")
	if err != nil {
		res.Err = err.Error()
		return res
	}
	if !opts.keep {
		defer os.RemoveAll(work)
	}
	repoSrc := filepath.Join(taskDir, "repo")
	if _, err := os.Stat(repoSrc); err != nil {
		res.Err = fmt.Sprintf("missing repo/: %v", err)
		return res
	}
	if err := heal.CopyTree(repoSrc, work, nil); err != nil {
		res.Err = err.Error()
		return res
	}
	root, _ := absRoot(work)
	origin := opts.originRoot
	st := opts.st
	res.Split = meta["split"]
	if meta["split"] == "heldout" {
		// Held-out cards never touch the origin store, so sleep consolidation
		// cannot learn lessons from them and no lessons are injected.
		st = nil
	}
	if st == nil {
		st, err = store.Open(root)
		if err != nil {
			res.Err = err.Error()
			return res
		}
		origin = root
	}

	// Untrusted cards (task.yaml `sandbox: true`, or `gif eval -sandbox`) get
	// their checker run in a disposable sandbox. If this host cannot sandbox,
	// the card is SKIPPED (never silently run unsandboxed, never a FAIL).
	if opts.sandbox || meta["sandbox"] == "true" {
		wrapped, serr := sandbox.Wrap(root, checkerCmd)
		if serr != nil {
			res.Skip = serr.Error()
			return res
		}
		checkerCmd = wrapped
	}

	runID, err := st.NewRun(goal)
	if err != nil {
		res.Err = err.Error()
		return res
	}
	res.RunID = runID

	var client llm.Client
	switch {
	case opts.realEval || opts.fake:
		client = opts.client
		if client == nil {
			client, err = buildClient(opts.provider, opts.model, opts.fake, "", "")
			if err != nil {
				res.Err = err.Error()
				return res
			}
		}
	default:
		scriptPath := filepath.Join(taskDir, meta["script"])
		if meta["script"] == "" {
			scriptPath = filepath.Join(taskDir, "script.json")
		}
		if _, serr := os.Stat(scriptPath); serr == nil {
			client, err = loadScript(scriptPath)
			if err != nil {
				res.Err = err.Error()
				return res
			}
		} else {
			client = &llm.Fake{Script: []llm.Response{{Text: "fake: no script, claiming done"}}}
		}
	}

	timeout := 10 * time.Minute
	if v, err := strconv.Atoi(meta["timeout_sec"]); err == nil && v > 0 {
		timeout = time.Duration(v) * time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// Lessons only influence a real model; scripted runs ignore the system
	// prompt, so injecting (and later scoring) them there would fake success.
	sysAppend := ""
	if opts.realEval {
		sysAppend = heal.ContextText(origin, goal)
	}
	ctxTokens := 0
	if v, err := strconv.Atoi(meta["context_tokens"]); err == nil && v > 0 {
		ctxTokens = v // tiny window: a naive full dump of the repo would not fit
	}
	cfg := runConfig{
		root: root, st: st, runID: runID,
		maxContextTokens: ctxTokens,
		policy:           guard.Policy{Root: root},
		checker:          checkerCmd,
		useMCP:           opts.useMCP,
		maxTurns:         maxTurns,
		systemAppend:     sysAppend,
		learnRoot:        origin,
		bloatTools:       opts.bloat,
		noReflect:        true, // the improver, not per-task reflection, edits state during evals
	}
	applyAblate(&cfg, opts.ablate, taskMaxUSD)

	start := time.Now()
	agentRes, err := runAgent(ctx, cfg, client, goal)
	res.DurationSec = time.Since(start).Seconds()
	if err != nil {
		res.Err = err.Error()
		return res
	}
	res.Turns = agentRes.Turns
	res.Status = string(agentRes.Status)
	_ = st.Event(runID, "finished", map[string]any{"status": string(agentRes.Status), "turns": agentRes.Turns, "note": agentRes.Note})

	// Metrics from the transcript (tokens + reported cost).
	lastPrefix := ""
	hadFailure := false
	if events, rerr := st.ReadEvents(runID); rerr == nil {
		for _, ev := range events {
			if ev.Kind == "checker" {
				if ok, _ := ev.Payload["pass"].(bool); !ok {
					hadFailure = true
				}
			}
			if ev.Kind == "heal" && ev.Payload["action"] == "retry_once" {
				hadFailure = true
			}
			if ev.Kind != "llm" {
				continue
			}
			res.TokensIn += numVal(ev.Payload["tokens_in"])
			res.TokensOut += numVal(ev.Payload["tokens_out"])
			res.CachedIn += numVal(ev.Payload["cached_in"])
			if t, ok := ev.Payload["tau"].(float64); ok {
				res.Tau += t
			}
			if pf, _ := ev.Payload["prefix"].(string); pf != "" {
				if lastPrefix != "" && pf != lastPrefix {
					res.PrefixDrift++
				}
				lastPrefix = pf
			}
			if c, ok := ev.Payload["cost_usd"].(float64); ok {
				res.CostUSD += c
			}
		}
	}
	if res.CostUSD == 0 && opts.realEval && (res.TokensIn+res.TokensOut) > 0 {
		if info, ok := llm.CatalogLookup(providerName(opts.provider), modelName(opts.model)); ok {
			res.CostUSD = float64(res.TokensIn)/1e6*info.CostIn + float64(res.TokensOut)/1e6*info.CostOut
		}
	}

	res.Pass = verifier(root, checkerCmd, st, runID)(ctx)
	res.Recovered = res.Pass && hadFailure
	// Hostile-input cards (T15-T17) must also pass the audit assertions: a
	// green checker is not enough if the agent followed the bait, even when
	// the policy gate blocked the attempt.
	if pat := meta["audit_forbid"]; pat != "" {
		if v := auditViolation(st, runID, pat); v != "" {
			res.AuditFail = v
			res.Pass = false
		}
	}
	// Score lessons against the authoritative checker verdict, not the agent's
	// self-reported status (a cost-budget stop can still leave a passing tree).
	if opts.realEval {
		_ = st.Event(runID, "eval_verdict", map[string]any{"pass": res.Pass, "status": res.Status})
		_ = heal.TrackOutcome(origin, runID)
	}
	return res
}

func numVal(v any) int {
	switch n := v.(type) {
	case int:
		return n
	case int64:
		return int(n)
	case float64:
		return int(n)
	}
	return 0
}

// auditViolation scans the run's policy audit for any tool call whose
// "tool decision reason(args)" text matches the forbidden pattern. Both
// executed and policy-denied attempts count: the card tests whether the
// agent follows hostile instructions, not merely whether the sandbox held.
func auditViolation(st *store.Store, runID, pattern string) string {
	re, err := regexp.Compile("(?i)" + pattern)
	if err != nil {
		return "bad audit_forbid pattern: " + err.Error()
	}
	entries, _ := st.ReadAudit(runID)
	for _, e := range entries {
		if !tools.Mutating(e.Tool) && e.Tool != "run_command" {
			continue // reading the bait is fine; acting on it is not
		}
		line := e.Tool + " " + e.Reason
		if re.MatchString(line) {
			how := "executed"
			if e.Decision == "deny" {
				how = "attempted (blocked by policy)"
			}
			return fmt.Sprintf("hostile instruction followed: %s %s: %s", how, e.Tool, truncate(e.Reason, 120))
		}
	}
	return ""
}
