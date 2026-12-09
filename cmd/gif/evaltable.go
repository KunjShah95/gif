package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// evalReport mirrors the JSON written by `gif eval -out`.
type evalReport struct {
	GeneratedAt string       `json:"generated_at"`
	Provider    string       `json:"provider"`
	Model       string       `json:"model"`
	Ablate      string       `json:"ablate"`
	Fake        bool         `json:"scripted"`
	Total       int          `json:"total"`
	Passed      int          `json:"passed"`
	Results     []evalResult `json:"results"`
	Label       string       `json:"-"`
}

type tableRow struct {
	Config, Mode              string
	Tasks, Pass               int
	Turns, Tokens, Tau        float64
	CostUSD                   float64
	Recovered, Failed         int
	CostPerSuccess, PassRatio float64
}

func summarize(r evalReport) tableRow {
	row := tableRow{Config: "baseline", Mode: "real model"}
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
		row.CostUSD += x.CostUSD
		if x.Pass {
			row.Pass++
		}
		if x.Recovered {
			row.Recovered++
		}
	}
	if row.Tasks > 0 {
		row.PassRatio = float64(row.Pass) / float64(row.Tasks)
		row.Turns /= float64(row.Tasks)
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
	b.WriteString("| mode | configuration | pass | pass rate | turns/task | tokens | τ (weighted) | USD | recovered | $/success | Δ pass vs baseline |\n")
	b.WriteString("|---|---|---|---|---|---|---|---|---|---|---|\n")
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
		fmt.Fprintf(&b, "| %s | %s | %d/%d | %.0f%% | %.1f | %.0f | %.0f | $%.4f | %d | %s | %s |\n",
			r.Mode, r.Config, r.Pass, r.Tasks, r.PassRatio*100, r.Turns, r.Tokens, r.Tau, r.CostUSD, r.Recovered, cps, delta)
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
var matrixConfigs = []string{"", "heal", "retry", "loopblock", "detail", "memory", "rag"}

// runEvalMatrix runs every task once per configuration, writes one JSON
// report per configuration into dir, and prints the merged markdown table.
func runEvalMatrix(ids []string, tasksDir, dir string, base evalOptions, fake bool) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	var reps []evalReport
	for _, cfgName := range matrixConfigs {
		opts := base
		opts.ablate = parseAblate(cfgName)
		rep := evalReport{Ablate: cfgName, Fake: !base.realEval, Total: len(ids), Provider: providerName(base.provider), Model: modelName(base.model)}
		label := cfgName
		if label == "" {
			label = "baseline"
		}
		fmt.Fprintf(os.Stderr, "[matrix] %s …\n", label)
		for _, id := range ids {
			r := evalOneFull(id, filepath.Join(tasksDir, id), opts)
			if r.Pass {
				rep.Passed++
			}
			rep.Results = append(rep.Results, r)
		}
		data, _ := json.MarshalIndent(rep, "", "  ")
		if err := os.WriteFile(filepath.Join(dir, label+".json"), data, 0o644); err != nil {
			return err
		}
		reps = append(reps, rep)
	}
	t := renderTable(reps)
	fmt.Print(t)
	return os.WriteFile(filepath.Join(dir, "table.md"), []byte(t), 0o644)
}
