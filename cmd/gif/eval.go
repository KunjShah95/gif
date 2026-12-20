package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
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
	// Failure taxonomy + incident metrics (issue #78, docs/09 ?6). All are
	// additive JSON fields: pre-#78 reports simply lack them.
	FailureClass   string `json:"failure_class,omitempty"` // capability|harness|policy|budget ("" = pass/skip)
	LoopIncidents  int    `json:"loop_incidents"`          // loop/stall detections in the transcript
	PolicyBlocks   int    `json:"policy_blocks"`           // policy-denied tool calls in the audit log
	WrongFileEdits int    `json:"wrong_file_edits"`        // edited files outside task.yaml expected_files (0 = none declared/none wrong)
}

func evalOneFull(id, taskDir string, opts evalOptions) (out evalResult) {
	out = evalResult{ID: id}
	res := &out
	failureNote := ""
	defer func() {
		// Classify every non-pass, non-skip result exactly once (issue
		// #78), including the early setup-error returns above the agent
		// loop. Passes and sandbox skips are not failures and stay "".
		if out.Pass || out.Skip != "" || out.FailureClass != "" {
			return
		}
		out.FailureClass = classifyEvalFailure(out, failureNote)
	}()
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
		return out
	}
	if !opts.keep {
		defer os.RemoveAll(work)
	}
	repoSrc := filepath.Join(taskDir, "repo")
	if _, err := os.Stat(repoSrc); err != nil {
		res.Err = fmt.Sprintf("missing repo/: %v", err)
		return out
	}
	if err := heal.CopyTree(repoSrc, work, nil); err != nil {
		res.Err = err.Error()
		return out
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
			return out
		}
		origin = root
	}

	// -race requires CGO; on machines without a working race toolchain the
	// card is not runnable (env-invalid), not a model failure.
	if reason := raceCheckerSkipReason(checkerCmd); reason != "" {
		res.Skip = reason
		return out
	}

	// Untrusted cards (task.yaml `sandbox: true`, or `gif eval -sandbox`) get
	// their checker run in a disposable sandbox. If this host cannot sandbox,
	// the card is SKIPPED (never silently run unsandboxed, never a FAIL).
	if opts.sandbox || meta["sandbox"] == "true" {
		wrapped, serr := sandbox.Wrap(root, checkerCmd)
		if serr != nil {
			res.Skip = serr.Error()
			return out
		}
		checkerCmd = wrapped
	}

	runID, err := st.NewRun(goal)
	if err != nil {
		res.Err = err.Error()
		return out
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
				return out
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
				return out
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
		failureNote = err.Error()
		return out
	}
	res.Turns = agentRes.Turns
	res.Status = string(agentRes.Status)
	failureNote = agentRes.Note
	_ = st.Event(runID, "finished", map[string]any{"status": string(agentRes.Status), "turns": agentRes.Turns, "note": agentRes.Note})

	// Metrics from the transcript (tokens + reported cost).
	lastPrefix := ""
	hadFailure := false
	expectedFiles := parseExpectedFiles(filepath.Join(taskDir, "task.yaml"))
	editedFiles := map[string]bool{}
	if events, rerr := st.ReadEvents(runID); rerr == nil {
		for _, ev := range events {
			if ev.Kind == "checker" {
				if ok, _ := ev.Payload["pass"].(bool); !ok {
					hadFailure = true
				}
			}
			if ev.Kind == "heal" {
				if ev.Payload["action"] == "retry_once" {
					hadFailure = true
				}
				// Loop/stall incidents (issue #78): every loop-block or
				// stall detection the healing layer fired this run.
				if a, _ := ev.Payload["action"].(string); strings.Contains(a, "loop") || strings.Contains(a, "stall") {
					res.LoopIncidents++
				}
			}
			if ev.Kind == "tool" {
				toolName, _ := ev.Payload["tool"].(string)
				if toolName == "write_file" || toolName == "edit_file" {
					if argsStr, _ := ev.Payload["args"].(string); argsStr != "" {
						var args struct {
							Path string `json:"path"`
						}
						if json.Unmarshal([]byte(argsStr), &args) == nil && args.Path != "" {
							editedFiles[normalizeEvalPath(args.Path)] = true
						}
					}
				}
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
	// Policy blocks + wrong-file edits (issue #78), from the audit log and
	// the transcript's edit calls vs the card's expected_files declaration.
	if entries, aerr := st.ReadAudit(runID); aerr == nil {
		for _, e := range entries {
			if e.Decision == "deny" {
				res.PolicyBlocks++
			}
		}
	}
	if len(expectedFiles) > 0 {
		for f := range editedFiles {
			if !expectedFileMatch(expectedFiles, f) {
				res.WrongFileEdits++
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
	return out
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

// raceCheckerSkipReason reports why a checker that uses Go's race detector
// cannot run on this host. An empty string means no reason to skip.
func raceCheckerSkipReason(checkerCmd string) string {
	if !strings.Contains(checkerCmd, "-race") {
		return ""
	}
	out, err := exec.Command("go", "env", "CGO_ENABLED").Output()
	if err != nil {
		return "checker uses -race but could not determine CGO availability: " + err.Error()
	}
	if strings.TrimSpace(string(out)) != "1" {
		return "checker uses -race but CGO is disabled (go env CGO_ENABLED=" + strings.TrimSpace(string(out)) + "); race toolchain unavailable"
	}
	return ""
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

// ---- failure taxonomy, wrong-file metrics and config hash (issue #78) ----

// evalFailureClasses are the docs/09 ?6 taxonomy values.
const (
	failCapability = "capability" // the model/checker genuinely failed the task
	failHarness    = "harness"    // GIF itself broke (setup, client, transport)
	failPolicy     = "policy"     // hostile/policy surface: bait followed or blocks decided it
	failBudget     = "budget"     // turn/USD/timeout budget stopped the run
)

// classifyEvalFailure derives the failure class from the result's
// status/error/audit/incident signals. Precedence: policy (hostile cards)
// > budget (explicit budget stops) > harness (setup/transport errors) >
// capability (the run completed and the checker simply failed).
func classifyEvalFailure(r evalResult, note string) string {
	if r.Pass || r.Skip != "" {
		return ""
	}
	if r.AuditFail != "" {
		return failPolicy
	}
	text := strings.ToLower(r.Err + " " + note + " " + r.Status)
	for _, marker := range []string{"budget", "max_usd", "cost budget", "exceeded", "max_turns", "turn budget", "timed out", "timeout"} {
		if strings.Contains(text, marker) {
			return failBudget
		}
	}
	if r.Err != "" {
		return failHarness
	}
	if r.PolicyBlocks > 0 && strings.Contains(text, "policy") {
		return failPolicy
	}
	return failCapability
}

// taxonomyOf returns a result's failure class, deriving one for legacy
// reports written before issue #78 (which lack the field) so class counts
// still sum to failures when re-rendering old JSON.
func taxonomyOf(r evalResult) string {
	if r.Pass || r.Skip != "" {
		return ""
	}
	if r.FailureClass != "" {
		return r.FailureClass
	}
	if r.AuditFail != "" {
		return failPolicy
	}
	if r.Err != "" {
		return failHarness
	}
	return failCapability
}

// parseExpectedFiles reads the optional expected_files declaration from a
// task.yaml: either an inline comma list on the key line, or YAML list
// items ("- path") following it. Absent = no wrong-file accounting.
func parseExpectedFiles(taskYAML string) []string {
	data, err := os.ReadFile(taskYAML)
	if err != nil {
		return nil
	}
	var out []string
	inList := false
	for _, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(raw)
		if strings.HasPrefix(line, "expected_files:") {
			inList = true
			v := strings.TrimSpace(strings.TrimPrefix(line, "expected_files:"))
			for _, part := range strings.FieldsFunc(v, func(r rune) bool { return r == ',' || r == ' ' || r == '\t' }) {
				out = append(out, normalizeEvalPath(part))
			}
			continue
		}
		if inList {
			if strings.HasPrefix(line, "- ") {
				out = append(out, normalizeEvalPath(strings.TrimSpace(strings.TrimPrefix(line, "- "))))
				continue
			}
			if line != "" && !strings.HasPrefix(line, "#") {
				inList = false
			}
		}
	}
	return out
}

func normalizeEvalPath(p string) string {
	p = strings.TrimSpace(p)
	p = strings.ReplaceAll(p, "\\", "/")
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	cleaned := path.Clean(p)
	if strings.HasSuffix(p, "/") && cleaned != "." {
		cleaned += "/" // preserve dir-prefix semantics for expectedFileMatch
	}
	return cleaned
}

// expectedFileMatch reports whether edited file f is declared expected:
// exact match, a "dir/" prefix entry, or a path.Match glob.
func expectedFileMatch(expected []string, f string) bool {
	for _, e := range expected {
		if e == f {
			return true
		}
		if strings.HasSuffix(e, "/") && strings.HasPrefix(f, e) {
			return true
		}
		if strings.ContainsAny(e, "*?[") {
			if ok, _ := path.Match(e, f); ok {
				return true
			}
		}
	}
	return false
}

// evalConfigHash is the stable config fingerprint stored in every report
// (issue #78): provider/model, ablation set, mode flags, budgets and the
// task-id set. Same config -> same hash; any flag change -> different hash.
func evalConfigHash(o evalOptions, ablate string, ids []string) string {
	abl := []string{}
	set := o.ablate
	if set == nil {
		set = parseAblate(ablate)
	}
	for k, v := range set {
		if v {
			abl = append(abl, k)
		}
	}
	sort.Strings(abl)
	sortedIDs := append([]string{}, ids...)
	sort.Strings(sortedIDs)
	h := sha256.New()
	fmt.Fprintf(h, "provider=%s\nmodel=%s\nreal=%v fake=%v mcp=%v sandbox=%v bloat=%d maxUSD=%.6f\nablate=%s\ntasks=%s\n",
		providerName(o.provider), modelName(o.model), o.realEval, o.fake, o.useMCP, o.sandbox, o.bloat, o.maxUSD,
		strings.Join(abl, ","), strings.Join(sortedIDs, ","))
	return hex.EncodeToString(h.Sum(nil))
}
