package main

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/agent"
	"github.com/KunjShah95/gif/internal/learn"
	"github.com/KunjShah95/gif/internal/llm"
)

// learningOn reports whether the Hermes-style learning loop (skills, memory,
// session search, reflection) is active for this run. It is off for scripted
// (fake) clients so deterministic tests/evals never change, and can be turned
// off with GIF_LEARN=off or -ablate learn.
func learningOn(cfg runConfig, client llm.Client) bool {
	if cfg.noLearn || strings.EqualFold(os.Getenv("GIF_LEARN"), "off") {
		return false
	}
	if _, fake := client.(*llm.Fake); fake {
		return false
	}
	return true
}

func (cfg runConfig) learnWS() string {
	if cfg.learnRoot != "" {
		return cfg.learnRoot
	}
	return cfg.root
}

// learnAfter closes the loop once a run ends: credit/debit the skills it
// used, then (for non-trivial runs) ask the model to reflect and save what
// is reusable. Failures here never affect the run.
func learnAfter(ctx context.Context, cfg runConfig, client llm.Client, res agent.Result) {
	ws := cfg.learnWS()
	status := string(res.Status)
	if status == "" {
		return
	}
	_ = learn.TrackSkillsStatus(ws, cfg.runID, status)
	if cfg.noReflect {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	applied, refused, err := learn.ReflectWith(rctx, client, ws, cfg.runID, status)
	report := func(kind string, p map[string]any) {
		if cfg.st != nil {
			_ = cfg.st.Event(cfg.runID, kind, p)
		}
		if cfg.eventHook != nil {
			cfg.eventHook(kind, p)
		}
	}
	switch {
	case err != nil:
		report("learn", map[string]any{"error": err.Error()})
	case len(applied) > 0 || len(refused) > 0:
		report("learn", map[string]any{"applied": applied, "refused": refused})
		if cfg.eventHook == nil && len(applied) > 0 {
			fmt.Fprintf(os.Stderr, "[learn] %s\n", strings.Join(applied, "; "))
		}
	}
}
