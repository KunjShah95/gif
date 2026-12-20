package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// evalReport mirrors the JSON written by `gif eval -out`.
type evalReport struct {
	GeneratedAt       string       `json:"generated_at"`
	Provider          string       `json:"provider"`
	Model             string       `json:"model"`
	Ablate            string       `json:"ablate"`
	ConfigHash        string       `json:"config_hash,omitempty"` // issue #78 stable config fingerprint
	Fake              bool         `json:"scripted"`
	Total             int          `json:"total"`
	Passed            int          `json:"passed"`
	Eligible          int          `json:"eligible,omitempty"`
	Skipped           int          `json:"skipped,omitempty"`
	PassRate          float64      `json:"pass_rate,omitempty"`
	Recovered         int          `json:"recovered,omitempty"`
	CostUSD           float64      `json:"cost_usd_est,omitempty"`
	CostPerSuccessUSD float64      `json:"cost_per_success_usd,omitempty"`
	TauTotal          float64      `json:"tau_total,omitempty"`
	WallSeconds       float64      `json:"wall_seconds,omitempty"`
	Results           []evalResult `json:"results"`
	Label             string       `json:"-"`
}

type tableRow struct {
	Config, Mode              string
	Tasks, Pass               int
	Turns, Tokens, Tau        float64
	Secs                      float64 // mean wall-clock seconds per task
	CostUSD                   float64
	Recovered, Failed         int
	FailCap, FailHarness      int // failure taxonomy counts (issue #78)
	FailPolicy, FailBudget    int
	LoopIncidents             int
	PolicyBlocks              int
	WrongFiles                int
	CostPerSuccess, PassRatio float64
	Cached                    float64 // provider-reported cache-hit input tokens
	Lo, Hi                    float64 // Wilson 95% interval on the pass rate
	Ablate                    string
}

// wilson returns the 95% Wilson score interval for k successes in n trials.
func wilson(k, n int) (float64, float64) {
	if n == 0 {
		return 0, 0
	}
	const z = 1.96
	p := float64(k) / float64(n)
	nf := float64(n)
	den := 1 + z*z/nf
	centre := (p + z*z/(2*nf)) / den
	half := z * math.Sqrt(p*(1-p)/nf+z*z/(4*nf*nf)) / den
	return math.Max(0, centre-half), math.Min(1, centre+half)
}

func summarize(r evalReport) tableRow {
	row := tableRow{Config: "baseline", Mode: "real model", Ablate: r.Ablate}
	if r.Ablate != "" {
		row.Config = "−" + strings.ReplaceAll(r.Ablate, ",", " −")
	}
	if r.Fake {
		row.Mode = "scripted"
	}
	if r.Model != "" && !r.Fake {
		row.Mode = "real: " + r.Model
	}
	for _, x := range r.Results {
		if x.Skip != "" {
			continue
		}
		row.Tasks++
		row.Turns += float64(x.Turns)
		row.Tokens += float64(x.TokensIn + x.TokensOut)
		row.Tau += x.Tau
		row.Secs += x.DurationSec
		row.Cached += float64(x.CachedIn)
		row.CostUSD += x.CostUSD
		if x.Pass {
			row.Pass++
		}
		if x.Recovered {
			row.Recovered++
		}
		row.LoopIncidents += x.LoopIncidents
		row.PolicyBlocks += x.PolicyBlocks
		row.WrongFiles += x.WrongFileEdits
		switch taxonomyOf(x) {
		case failCapability:
			row.FailCap++
		case failHarness:
			row.FailHarness++
		case failPolicy:
			row.FailPolicy++
		case failBudget:
			row.FailBudget++
		}
		if !x.Pass {
			row.Failed++
		}
	}
	if row.Tasks > 0 {
		row.PassRatio = float64(row.Pass) / float64(row.Tasks)
		row.Lo, row.Hi = wilson(row.Pass, row.Tasks)
		row.Turns /= float64(row.Tasks)
		row.Secs /= float64(row.Tasks)
	}
	if row.Pass > 0 {
		row.CostPerSuccess = row.CostUSD / float64(row.Pass)
	}
	return row
}

// renderTable merges reports into one markdown table: baseline first, then
// ablations; scripted rows are labelled so they are never mistaken for
// real-model evidence. Deltas vs baseline of the same mode are shown, and a
// zero delta is printed as such (an honest null result).
func renderTable(reports []evalReport) string {
	rows := make([]tableRow, len(reports))
	for i, r := range reports {
		rows[i] = summarize(r)
	}
	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Mode != rows[j].Mode {
			return rows[i].Mode < rows[j].Mode
		}
		return rows[i].Config == "baseline" && rows[j].Config != "baseline"
	})
	base := map[string]tableRow{}
	for _, r := range rows {
		if r.Config == "baseline" {
			base[r.Mode] = r
		}
	}
	var b strings.Builder
	b.WriteString("| mode | configuration | pass | pass rate (95% CI) | turns/task | s/task | tokens | τ (weighted) | cached in | USD | recovered | $/success | failures cap/harness/policy/budget | loop | policy blk | wrong-file | Δ pass vs baseline |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|---|\n")
	for _, r := range rows {
		delta := "—"
		if bs, ok := base[r.Mode]; ok && r.Config != "baseline" {
			d := r.Pass - bs.Pass
			switch {
			case d == 0:
				delta = "0 (null)"
			default:
				delta = fmt.Sprintf("%+d", d)
			}
		}
		cps := "—"
		if r.Pass > 0 && r.CostUSD > 0 {
			cps = fmt.Sprintf("$%.4f", r.CostPerSuccess)
		}
		fmt.Fprintf(&b, "| %s | %s | %d/%d | %.0f%% (%.0f–%.0f%%) | %.1f | %.1f | %.0f | %.0f | %.0f | $%.4f | %d | %s | %d/%d/%d/%d | %d | %d | %d | %s |\n",
			r.Mode, r.Config, r.Pass, r.Tasks, r.PassRatio*100, r.Lo*100, r.Hi*100, r.Turns, r.Secs, r.Tokens, r.Tau, r.Cached, r.CostUSD, r.Recovered, cps, r.FailCap, r.FailHarness, r.FailPolicy, r.FailBudget, r.LoopIncidents, r.PolicyBlocks, r.WrongFiles, delta)
	}
	for _, r := range rows {
		if r.Tasks > 0 && r.Tasks < 20 {
			b.WriteString(fmt.Sprintf("\n> %d tasks per configuration: intervals are wide; a difference of a few tasks is not significant.\n", r.Tasks))
			break
		}
	}
	return b.String()
}

func loadReports(paths []string) ([]evalReport, error) {
	var out []evalReport
	for _, p := range paths {
		matches, _ := filepath.Glob(p)
		if len(matches) == 0 {
			matches = []string{p}
		}
		for _, m := range matches {
			data, err := os.ReadFile(m)
			if err != nil {
				return nil, err
			}
			var r evalReport
			if err := json.Unmarshal(data, &r); err != nil {
				return nil, fmt.Errorf("%s: %w", m, err)
			}
			r.Label = filepath.Base(m)
			out = append(out, r)
		}
	}
	return out, nil
}

// cmdEvalTable: `gif evaltable reports/*.json` → markdown table.
type evalScore struct {
	PassRate         float64
	Passed, Eligible int
	CostUSD          float64
	CostPerSuccess   float64
	TauTotal         float64
	TauPerSuccess    float64
	WallSeconds      float64
	AvgSeconds       float64
	Recovered        int
}

func scoreReport(r evalReport) evalScore {
	row := summarize(r)
	s := evalScore{Passed: row.Pass, Eligible: row.Tasks, PassRate: row.PassRatio, CostUSD: row.CostUSD, CostPerSuccess: row.CostPerSuccess, TauTotal: row.Tau, WallSeconds: row.Secs * float64(row.Tasks), Recovered: row.Recovered}
	if row.Tasks > 0 {
		s.AvgSeconds = row.Secs
	}
	if row.Pass > 0 {
		s.TauPerSuccess = row.Tau / float64(row.Pass)
	}
	if r.Eligible > 0 {
		s.Eligible = r.Eligible
		s.PassRate = r.PassRate
	}
	if r.CostPerSuccessUSD > 0 {
		s.CostPerSuccess = r.CostPerSuccessUSD
	}
	if r.TauTotal > 0 {
		s.TauTotal = r.TauTotal
		if s.Passed > 0 {
			s.TauPerSuccess = s.TauTotal / float64(s.Passed)
		}
	}
	if r.WallSeconds > 0 {
		s.WallSeconds = r.WallSeconds
		if s.Eligible > 0 {
			s.AvgSeconds = s.WallSeconds / float64(s.Eligible)
		}
	}
	return s
}

func cmdEvalCmp(args []string) error {
	fs := flag.NewFlagSet("evalcmp", flag.ExitOnError)
	maxPassDrop := fs.Float64("max-pass-drop", 0.0, "allowed pass-rate drop (e.g. 0.05 = 5pp)")
	maxCostRise := fs.Float64("max-cost-rise", 0.25, "allowed $/success relative rise (0.25 = +25%)")
	maxTauRise := fs.Float64("max-tau-rise", 0.25, "allowed tau/success relative rise (0.25 = +25%)")
	_ = fs.Parse(args)
	if fs.NArg() != 2 {
		return fmt.Errorf("usage: gif evalcmp [-max-pass-drop 0.05] [-max-cost-rise 0.25] [-max-tau-rise 0.25] baseline.json candidate.json")
	}
	reps, err := loadReports(fs.Args())
	if err != nil {
		return err
	}
	if len(reps) != 2 {
		return fmt.Errorf("expected 2 reports, got %d", len(reps))
	}
	base, cand := scoreReport(reps[0]), scoreReport(reps[1])
	fmt.Println("baseline:", fs.Arg(0))
	fmt.Println("candidate:", fs.Arg(1))
	fmt.Printf("pass_rate:      %.1f%% (%d/%d) -> %.1f%% (%d/%d)  delta=%+.1fpp\n", base.PassRate*100, base.Passed, base.Eligible, cand.PassRate*100, cand.Passed, cand.Eligible, (cand.PassRate-base.PassRate)*100)
	fmt.Printf("cost/success:   $%.4f -> $%.4f  delta=%+.4f\n", base.CostPerSuccess, cand.CostPerSuccess, cand.CostPerSuccess-base.CostPerSuccess)
	fmt.Printf("tau/success:    %.0f -> %.0f  delta=%+.0f\n", base.TauPerSuccess, cand.TauPerSuccess, cand.TauPerSuccess-base.TauPerSuccess)
	fmt.Printf("wall_seconds:   %.1fs -> %.1fs  delta=%+.1fs\n", base.WallSeconds, cand.WallSeconds, cand.WallSeconds-base.WallSeconds)
	fmt.Printf("recovered:      %d -> %d\n", base.Recovered, cand.Recovered)

	var fails []string
	passDrop := base.PassRate - cand.PassRate
	if passDrop > *maxPassDrop {
		fails = append(fails, fmt.Sprintf("pass rate regressed by %.1fpp (max %.1fpp)", passDrop*100, *maxPassDrop*100))
	}
	if base.CostPerSuccess > 0 && cand.CostPerSuccess > 0 {
		rise := (cand.CostPerSuccess - base.CostPerSuccess) / base.CostPerSuccess
		if rise > *maxCostRise {
			fails = append(fails, fmt.Sprintf("cost/success regressed by %.1f%% (max %.1f%%)", rise*100, *maxCostRise*100))
		}
	}
	if base.TauPerSuccess > 0 && cand.TauPerSuccess > 0 {
		rise := (cand.TauPerSuccess - base.TauPerSuccess) / base.TauPerSuccess
		if rise > *maxTauRise {
			fails = append(fails, fmt.Sprintf("tau/success regressed by %.1f%% (max %.1f%%)", rise*100, *maxTauRise*100))
		}
	}
	if len(fails) > 0 {
		fmt.Println("VERDICT: FAIL")
		for _, f := range fails {
			fmt.Println("- " + f)
		}
		return fmt.Errorf("eval regression: %s", strings.Join(fails, "; "))
	}
	fmt.Println("VERDICT: PASS")
	return nil
}

func cmdEvalTable(args []string) error {
	fs := flag.NewFlagSet("evaltable", flag.ExitOnError)
	outPath := fs.String("o", "", "write the table to this file instead of stdout")
	_ = fs.Parse(args)
	if fs.NArg() == 0 {
		return fmt.Errorf("usage: gif evaltable [-o table.md] report.json ...")
	}
	reps, err := loadReports(fs.Args())
	if err != nil {
		return err
	}
	t := renderTable(reps)
	if *outPath != "" {
		return os.WriteFile(*outPath, []byte(t), 0o644)
	}
	fmt.Print(t)
	return nil
}

// matrixConfigs are the ablation columns of the report (docs/25): the
// baseline plus each healing layer switched off on its own.
var matrixConfigs = []string{"", "heal", "retry", "loopblock", "detail", "memory", "rag", "tool_search", "ptc", "compaction", "coord"}

// mechanismConfigs are the report mechanisms the non-inferiority gate covers.
var mechanismConfigs = map[string]bool{"tool_search": true, "ptc": true, "compaction": true, "coord": true}

// modelSpec is one -models entry (provider:model) for a multi-model matrix.
type modelSpec struct {
	provider string
	model    string
}

// modelSlug makes a filesystem-safe per-model directory name.
func modelSlug(spec modelSpec) string {
	s := spec.provider + "-" + spec.model
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			return r
		default:
			return '-'
		}
	}, s)
	return strings.Trim(s, "-")
}

// parseModelList parses the -models flag value: ';'-separated entries, each
// "provider:model" (split on the FIRST colon, so ollama tags like
// "qwen3.5-coder:latest" survive) or a bare model (provider defaults).
func parseModelList(s, defProvider string) ([]modelSpec, error) {
	var out []modelSpec
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		prov, model, has := strings.Cut(part, ":")
		if !has {
			prov, model = defProvider, part
		}
		prov = providerName(strings.TrimSpace(prov))
		model = strings.TrimSpace(model)
		if model == "" {
			return nil, fmt.Errorf("bad -models entry %q: model is empty", part)
		}
		out = append(out, modelSpec{provider: prov, model: model})
	}
	return out, nil
}

// runEvalMatrix runs every task once per configuration, writes one JSON
// report per configuration into dir, and prints the merged markdown table.
// With -models (issue #28) the whole grid repeats per model, each model's
// reports in dir/<provider>-<model>/, under ONE shared -budget-usd cap.
func runEvalMatrix(ids []string, tasksDir, dir string, base evalOptions, fake bool, mo matrixOptions) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	configs := matrixConfigs
	if len(mo.configs) > 0 {
		configs = mo.configs
	}
	type modelRun struct {
		opts   evalOptions
		subdir string
		label  string
	}
	var runs []modelRun
	multi := len(mo.models) > 1
	if len(mo.models) == 0 {
		runs = []modelRun{{opts: base, subdir: dir, label: modelName(base.model)}}
	} else {
		// Preflight: build every client up front so a missing key/model
		// fails fast, before any (billable) task runs.
		for _, spec := range mo.models {
			client, err := buildClient(spec.provider, spec.model, fake, "", "")
			if err != nil {
				return fmt.Errorf("eval -models %s:%s: %w", spec.provider, spec.model, err)
			}
			o := base
			o.provider, o.model, o.client = spec.provider, spec.model, client
			sub := dir
			if multi {
				sub = filepath.Join(dir, modelSlug(spec))
				if err := os.MkdirAll(sub, 0o755); err != nil {
					return err
				}
			}
			runs = append(runs, modelRun{opts: o, subdir: sub, label: spec.provider + ":" + spec.model})
		}
	}
	fmt.Fprintf(os.Stderr, "[matrix] %d model(s) x %d configuration(s) x %d tasks = %d runs%s\n",
		len(runs), len(configs), len(ids), len(runs)*len(configs)*len(ids),
		map[bool]string{true: fmt.Sprintf(" (budget $%.2f total)", mo.budgetUSD), false: ""}[mo.budgetUSD > 0])
	var reps []evalReport
	spent := 0.0 // shared across ALL models + configurations (#28)
	budgetHit := false
	for _, mr := range runs {
		if budgetHit {
			break
		}
		for _, cfgName := range configs {
			if budgetHit {
				break
			}
			label := cfgName
			if label == "" {
				label = "baseline"
			}
			if mo.budgetUSD > 0 && spent >= mo.budgetUSD {
				fmt.Fprintf(os.Stderr, "[matrix] budget $%.2f reached (spent $%.4f); skipping %s and the remaining configurations\n", mo.budgetUSD, spent, label)
				budgetHit = true
				break
			}
			opts := mr.opts
			opts.ablate = parseAblate(cfgName)
			rep := evalReport{Ablate: cfgName, Fake: !base.realEval, Total: len(ids), Provider: providerName(mr.opts.provider), Model: modelName(mr.opts.model), ConfigHash: evalConfigHash(opts, cfgName, ids)}
			prefix := ""
			if multi {
				prefix = "[" + mr.label + "] "
			}
			fmt.Fprintf(os.Stderr, "[matrix] %s%s …\n", prefix, label)
			for _, id := range ids {
				if mo.budgetUSD > 0 && spent >= mo.budgetUSD {
					fmt.Fprintf(os.Stderr, "[matrix] budget reached mid-configuration; %s%s is partial (%d/%d tasks)\n", prefix, label, len(rep.Results), len(ids))
					break
				}
				r := evalOneFull(id, filepath.Join(tasksDir, id), opts)
				spent += r.CostUSD
				if r.Pass {
					rep.Passed++
				}
				rep.Results = append(rep.Results, r)
			}
			data, _ := json.MarshalIndent(rep, "", "  ")
			if err := os.WriteFile(filepath.Join(mr.subdir, label+".json"), data, 0o644); err != nil {
				return err
			}
			reps = append(reps, rep)
		}
	}
	t := renderTable(reps)
	gate := noninferiority(reps, mo.margin)
	t += renderGate(gate)
	fmt.Print(t)
	if err := os.WriteFile(filepath.Join(dir, "table.md"), []byte(t), 0o644); err != nil {
		return err
	}
	if mo.gate {
		for _, g := range gate {
			if !g.OK {
				return fmt.Errorf("non-inferiority gate failed for %s (mode %s)", g.Mechanism, g.Model)
			}
		}
	}
	return nil
}

// matrixOptions controls an ablation matrix run.
type matrixOptions struct {
	configs   []string    // ablation configs ("" = baseline); default matrixConfigs
	budgetUSD float64     // stop starting work once cumulative estimated cost reaches this (0 = off); caps the TOTAL across all models
	margin    float64     // non-inferiority margin, absolute pass-rate points (0.05 = 5pp)
	gate      bool        // exit non-zero when a mechanism fails the gate
	models    []modelSpec // -models list (issue #28); empty = the single -provider/-model
}

// gateRow is one non-inferiority verdict for a mechanism (per model/mode).
type gateRow struct {
	Mechanism string
	Model     string // summarize() mode, e.g. "real: qwen3.5-coder:latest"
	OnPass    int
	OffPass   int
	Tasks     int
	Margin    float64
	OK        bool
	Note      string
}

// noninferiority checks, per mechanism, that the mechanism ON (baseline) does
// not lower the pass rate below the OFF row's rate minus margin (absolute, e.g.
// 0.05 = 5 points). It is a point-estimate gate: with few tasks it cannot
// prove non-inferiority, and says so.
func noninferiority(reports []evalReport, margin float64) []gateRow {
	// Per-mode: a mechanism row is judged ONLY against its own model's
	// baseline (#28 — the previous single-baseline version silently used
	// the last baseline for every model).
	rows := make([]tableRow, len(reports))
	bases := map[string]*tableRow{}
	for i, r := range reports {
		rows[i] = summarize(r)
		if rows[i].Ablate == "" {
			b := rows[i]
			bases[b.Mode] = &b
		}
	}
	var out []gateRow
	for _, r := range rows {
		base := bases[r.Mode]
		if !mechanismConfigs[r.Ablate] || r.Tasks == 0 || base == nil || base.Tasks == 0 {
			continue
		}
		g := gateRow{Mechanism: r.Ablate, Model: r.Mode, OnPass: base.Pass, OffPass: r.Pass, Tasks: base.Tasks, Margin: margin}
		g.OK = base.PassRatio >= r.PassRatio-margin
		switch {
		case !g.OK:
			g.Note = "mechanism ON lowers the pass rate beyond the margin"
		case base.Tasks < 20:
			g.Note = fmt.Sprintf("passes, but %d tasks cannot establish non-inferiority at this margin", base.Tasks)
		}
		out = append(out, g)
	}
	return out
}

func renderGate(rows []gateRow) string {
	if len(rows) == 0 {
		return ""
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\nNon-inferiority gate (mechanism ON must not lower pass rate by more than %.0f points):\n", rows[0].Margin*100)
	modes := map[string]bool{}
	for _, g := range rows {
		modes[g.Model] = true
	}
	for _, g := range rows {
		verdict := "PASS"
		if !g.OK {
			verdict = "FAIL"
		}
		prefix := ""
		if len(modes) > 1 {
			prefix = "[" + g.Model + "] "
		}
		fmt.Fprintf(&b, "- %s%-12s on %d/%d vs off %d/%d: %s", prefix, g.Mechanism, g.OnPass, g.Tasks, g.OffPass, g.Tasks, verdict)
		if g.Note != "" {
			b.WriteString(" — " + g.Note)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// appendQuarantine adds ids to the quarantine file (one per line, deduped,
// keeping existing comments and entries). filterCards reads the same format.
func appendQuarantine(path string, ids []string) error {
	existing := map[string]bool{}
	var b strings.Builder
	if data, err := os.ReadFile(path); err == nil {
		b.Write(data)
		if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
			b.WriteString("\n")
		}
		for _, ln := range strings.Split(string(data), "\n") {
			if i := strings.Index(ln, "#"); i >= 0 {
				ln = ln[:i]
			}
			if ln = strings.TrimSpace(ln); ln != "" {
				existing[ln] = true
			}
		}
	}
	for _, id := range ids {
		if existing[id] {
			continue
		}
		fmt.Fprintf(&b, "%s  # flaky (auto-quarantined)\n", id)
		existing[id] = true
	}
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// filterCards applies -split (dev|heldout|all) and the quarantine list
// (evals/quarantine.txt: one card id per line, # comments). Quarantined cards
// are flaky and excluded unless include is set.
func filterCards(ids []string, tasksDir, split string, includeQuarantined bool) (kept, quarantined []string) {
	q := map[string]bool{}
	if data, err := os.ReadFile(filepath.Join(filepath.Dir(tasksDir), "quarantine.txt")); err == nil {
		for _, ln := range strings.Split(string(data), "\n") {
			if i := strings.Index(ln, "#"); i >= 0 {
				ln = ln[:i]
			}
			if ln = strings.TrimSpace(ln); ln != "" {
				q[ln] = true
			}
		}
	}
	for _, id := range ids {
		if q[id] && !includeQuarantined {
			quarantined = append(quarantined, id)
			continue
		}
		if split != "" && split != "all" {
			sp := parseTaskYAML(filepath.Join(tasksDir, id, "task.yaml"))["split"]
			if sp == "" {
				sp = "dev"
			}
			if sp != split {
				continue
			}
		}
		kept = append(kept, id)
	}
	return kept, quarantined
}

// repeatStats summarises k repeated runs per card: pass@1 (mean single-run
// pass rate), pass@k (any run passed) and the cards that both passed and
// failed (flaky), which should be quarantined rather than trusted.
type repeatStats struct {
	K          int
	Cards      int
	PassAt1    float64
	PassAtK    float64
	PassSE     float64 // cluster-robust standard error of pass@1 across cards
	Flaky      []string
	AlwaysFail []string
}

func summarizeRepeats(runs map[string][]evalResult) repeatStats {
	var st repeatStats
	var ids []string
	for id := range runs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	sum1, anyPass := 0.0, 0
	var rates []float64
	for _, id := range ids {
		rs := runs[id]
		n, pass := 0, 0
		for _, r := range rs {
			if r.Skip != "" {
				continue
			}
			n++
			if r.Pass {
				pass++
			}
		}
		if n == 0 {
			continue
		}
		st.Cards++
		if n > st.K {
			st.K = n
		}
		rate := float64(pass) / float64(n)
		rates = append(rates, rate)
		sum1 += rate
		if pass > 0 {
			anyPass++
		}
		switch {
		case pass == 0:
			st.AlwaysFail = append(st.AlwaysFail, id)
		case pass < n:
			st.Flaky = append(st.Flaky, id)
		}
	}
	if st.Cards > 0 {
		st.PassAt1 = sum1 / float64(st.Cards)
		st.PassAtK = float64(anyPass) / float64(st.Cards)
		// Spread: cards are the independent unit, so the standard error of
		// pass@1 is the between-card standard deviation over sqrt(cards).
		if st.Cards > 1 {
			var sq float64
			for _, r := range rates {
				d := r - st.PassAt1
				sq += d * d
			}
			st.PassSE = math.Sqrt(sq/float64(st.Cards-1)) / math.Sqrt(float64(st.Cards))
		}
	}
	return st
}

func (s repeatStats) String() string {
	out := fmt.Sprintf("repeat: %d cards × k=%d · pass@1=%.3f", s.Cards, s.K, s.PassAt1)
	if s.PassSE > 0 {
		lo, hi := s.PassAt1-1.96*s.PassSE, s.PassAt1+1.96*s.PassSE
		if lo < 0 {
			lo = 0
		}
		if hi > 1 {
			hi = 1
		}
		out += fmt.Sprintf(" ±%.3f (95%% CI %.3f–%.3f)", 1.96*s.PassSE, lo, hi)
	}
	out += fmt.Sprintf(" · pass@%d=%.3f", s.K, s.PassAtK)
	if len(s.Flaky) > 0 {
		out += "\nflaky (passed some runs, failed others — add to evals/quarantine.txt): " + strings.Join(s.Flaky, ", ")
	}
	if len(s.AlwaysFail) > 0 {
		out += "\nalways failed: " + strings.Join(s.AlwaysFail, ", ")
	}
	return out
}
