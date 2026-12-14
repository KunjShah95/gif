package main

import (
	"context"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
)

type doctorCheck struct {
	name, status, detail, hint string // status: PASS | WARN | FAIL
}

func fileHash(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

// cmdDoctor diagnoses provider connection + environment so users can detect
// problems (no key, wrong model, server down, stale binary) before a run.
func cmdDoctor(args []string) error {
	fs := flag.NewFlagSet("doctor", flag.ExitOnError)
	providerF := fs.String("provider", "", "provider to check (default GIF_PROVIDER/openai)")
	modelF := fs.String("model", "", "model to check exists (default GIF_LLM_MODEL)")
	ws := fs.String("workspace", ".", "workspace to check")
	trustF := fs.Bool("trust-config", false, "evaluate gif.yaml as if -trust-config were passed to `gif run`")
	plannerModelF := fs.String("planner-model", "", "planner-role model to resolve (issue #82)")
	summariseModelF := fs.String("summarise-model", "", "summarise/reflect-role model to resolve (issue #82)")
	workerModelF := fs.String("worker-model", "", "worker-role model to resolve (issue #82)")
	_ = fs.Parse(args)

	var checks []doctorCheck
	add := func(name, status, detail, hint string) {
		checks = append(checks, doctorCheck{name, status, detail, hint})
	}
	pass := func(name, detail string) { add(name, "PASS", detail, "") }
	warn := func(name, detail, hint string) { add(name, "WARN", detail, hint) }
	fail := func(name, detail, hint string) { add(name, "FAIL", detail, hint) }

	// 1. Binary identity / stale-install detection.
	if exe, err := os.Executable(); err == nil {
		detail := exe
		if info, err := os.Stat(exe); err == nil {
			detail += " (modified " + info.ModTime().Format("2006-01-02 15:04") + ")"
		}
		pass("binary", version+" at "+detail)
		local := filepath.Join(*ws, "gif.exe")
		if abs, _ := filepath.Abs(local); abs != "" && exe != abs {
			if _, err := os.Stat(abs); err == nil {
				if fileHash(exe) != fileHash(abs) {
					warn("binary freshness", "installed `gif` differs from "+abs, "you may be running a stale build: rebuild with `go build -o gif.exe ./cmd/gif` in the repo and copy it over, or use .\\gif.exe from the repo")
				} else {
					pass("binary freshness", "installed binary matches repo gif.exe")
				}
			}
		}
	}

	// 2. Provider + key. A workspace gif.yaml supplies defaults when no
	// flag/env is set (same precedence as `gif run`).
	prof, profErr := config.Load(*ws)
	pname := providerName(*providerF)
	if *providerF == "" && os.Getenv("GIF_PROVIDER") == "" && prof.Provider != "" {
		pname = prof.Provider
	}
	model := modelName(*modelF)
	if *modelF == "" && os.Getenv("GIF_LLM_MODEL") == "" && prof.Model != "" {
		model = prof.Model
	}
	// Per-role models (issue #82): flag > env > gif.yaml > main model.
	roleModel := func(flagVal, envName, profVal string) string {
		if flagVal != "" {
			return flagVal
		}
		if v := os.Getenv(envName); v != "" {
			return v
		}
		if profVal != "" {
			return profVal
		}
		return model
	}
	pass("role models", fmt.Sprintf("planner=%s summarise/reflect=%s worker=%s (main=%s)",
		orDash(roleModel(*plannerModelF, "GIF_PLANNER_MODEL", prof.PlannerModel)),
		orDash(roleModel(*summariseModelF, "GIF_SUMMARISE_MODEL", prof.RoleModel("reflect"))),
		orDash(roleModel(*workerModelF, "GIF_WORKER_MODEL", prof.WorkerModel)),
		orDash(model)))
	if profErr != nil {
		warn("profile", "gif.yaml could not be read: "+profErr.Error(), "fix the YAML or remove the file")
	} else if _, err := os.Stat(filepath.Join(*ws, "gif.yaml")); err == nil {
		pass("profile", fmt.Sprintf("gif.yaml: provider=%s model=%s", orDash(prof.Provider), orDash(prof.Model)))
	}
	p, ok := llm.Lookup(pname)
	if !ok {
		fail("provider", pname+" not found", "run `gif providers` for valid names")
	} else {
		pass("provider", fmt.Sprintf("%s (%s, %s)", p.Name, p.Label, p.Region))
		if p.KeyNeeded {
			if src := llm.KeySource(p); src != "" {
				pass("api key", "found via "+src+" (value hidden)")
			} else {
				fail("api key", "no key found (checked "+strings.Join(p.KeyEnvs, ", ")+", GIF_LLM_API_KEY, auth store)",
					"set env $env:"+p.KeyEnvs[0]+"=\"<your key>\" or run: gif auth login -provider "+p.Name+"  (see docs/17, docs/24)")
			}
		} else {
			pass("api key", "not required for "+p.Name)
		}
	}

	// 3. Endpoint / model reachability.
	if ok {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		if p.Name == "ollama" {
			c, _, err := llm.ResolveClient("ollama", "")
			if err != nil {
				fail("ollama endpoint", err.Error(), "check OLLAMA_HOST / GIF_LLM_BASE_URL")
			} else if models, err := llm.OllamaModels(ctx, c.BaseURL); err != nil {
				fail("ollama endpoint", err.Error(), "start the server: `ollama serve`, then re-check")
			} else {
				pass("ollama endpoint", fmt.Sprintf("%d local models at %s", len(models), c.BaseURL))
				if model != "" {
					lm := strings.ToLower(model)
					switch {
					case strings.Contains(lm, "embed") || strings.Contains(lm, "bge"):
						fail("model", model+" looks like an embedding model — it cannot chat or call tools", "pick a chat/coder model, e.g. from `gif models -provider ollama`")
					default:
						found := false
						for _, m := range models {
							if m == model {
								found = true
							}
						}
						if found {
							pass("model", model+" is installed locally")
						} else {
							fail("model", model+" not in local models", "install it: ollama pull "+model+"  — or pick one from `gif models -provider ollama`")
						}
					}
				} else {
					warn("model", "no -model/GIF_LLM_MODEL set", "pass -model <tag> from the list above")
				}
			}
		} else if p.KeyNeeded && llm.KeySource(p) != "" {
			models, err := llm.ListModelsFor(ctx, pname)
			if err != nil {
				warn("endpoint", "model list failed: "+err.Error(), "check key validity, network, and GIF_LLM_BASE_URL override")
			} else {
				pass("endpoint", fmt.Sprintf("reachable, %d models listed", len(models)))
				if model != "" {
					found := false
					for _, m := range models {
						if m == model {
							found = true
						}
					}
					if found {
						pass("model", model+" exists at this provider")
					} else {
						warn("model", model+" not in provider list (list may be truncated or name differs)", "check exact id via `gif models -provider "+pname+"`")
					}
				}
			}
		} else if !p.KeyNeeded {
			models, err := llm.ListModelsFor(ctx, pname)
			if err != nil {
				warn("endpoint", "model list failed: "+err.Error(), "is the local server running on its usual port?")
			} else {
				pass("endpoint", fmt.Sprintf("reachable, %d models", len(models)))
			}
		}
	}

	// 4. Voice tools.
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		pass("voice (ffmpeg)", "found — microphone dictation available")
	} else {
		warn("voice (ffmpeg)", "not found", "install ffmpeg for -voice/Ctrl+R dictation (TTS playback still saves audio files)")
	}
	if _, err := exec.LookPath("ffplay"); err == nil {
		pass("voice playback (ffplay)", "found")
	} else {
		warn("voice playback (ffplay)", "not found — TTS will save audio files (Windows WAV playback may still work)", "optional: install ffplay for louder playback")
	}

	// 5. Terminal + workspace.
	if fi, _ := os.Stdin.Stat(); fi != nil && (fi.Mode()&os.ModeCharDevice) != 0 {
		pass("terminal", "interactive stdin — TUI (-tui) available")
	} else {
		warn("terminal", "stdin is piped — TUI falls back to plain mode", "run `gif run -tui` in a real terminal window for the interactive UI")
	}
	root, err := absRoot(*ws)
	if err != nil {
		fail("workspace", err.Error(), "pass -workspace <dir>")
	} else if info, err := os.Stat(root); err != nil || !info.IsDir() {
		fail("workspace", root+" is not a directory", "pass -workspace <repo dir>")
	} else {
		probe := filepath.Join(root, ".gif", "doctor.tmp")
		writeOK := os.MkdirAll(filepath.Join(root, ".gif"), 0o755) == nil &&
			os.WriteFile(probe, []byte("x"), 0o644) == nil
		_ = os.Remove(probe)
		if writeOK {
			pass("workspace", root+" writable")
		} else {
			fail("workspace", root+" not writable", "runs store state under .gif/ — pick a writable repo copy")
		}
		if _, err := os.Stat(filepath.Join(root, "go.mod")); err == nil {
			pass("checker", "go.mod found — default checker `go test ./...` available")
		} else {
			warn("checker", "no go.mod here", "pass -checker \"<your test command>\" for verified stops, or the model claim ends runs")
		}
	}

	// gif.yaml trust model (docs/17, docs/23): report what applies and what
	// is ignored, so a missing effect is never a mystery.
	if _, err := os.Stat(filepath.Join(*ws, config.FileName)); err == nil && profErr == nil {
		trusted := *trustF || os.Getenv("GIF_TRUST_WORKSPACE_CONFIG") != ""
		applied, ignored := profileReport(prof, trusted)
		if len(applied) > 0 {
			pass("gif.yaml", "applied: "+strings.Join(applied, ", "))
		}
		if len(ignored) > 0 {
			warn("gif.yaml untrusted", "ignored: "+strings.Join(ignored, ", "), "these fields run commands or redirect traffic, so they need trust: pass -trust-config (or set GIF_TRUST_WORKSPACE_CONFIG=1) after reviewing the file")
		}
	}

	// Persisted tool permission rules (settings.json): show what is active.
	{
		ps := project.LoadPermissions(*ws, homeDir(), *trustF || os.Getenv("GIF_TRUST_WORKSPACE_CONFIG") != "")
		if snap := ps.Snapshot(); len(snap.Allow)+len(snap.Ask)+len(snap.Deny) > 0 {
			pass("permissions", fmt.Sprintf("%d deny · %d ask · %d allow rule(s) active (see /permissions)", len(snap.Deny), len(snap.Ask), len(snap.Allow)))
		}
		for _, w := range ps.Warn {
			warn("permissions", w, "review the file, then pass -trust-config to apply workspace allow rules")
		}
	}

	fails, warns := 0, 0
	for _, c := range checks {
		line := fmt.Sprintf("[%-4s] %-24s %s", c.status, c.name, c.detail)
		fmt.Println(line)
		if c.hint != "" && c.status != "PASS" {
			fmt.Printf("         fix: %s\n", c.hint)
		}
		switch c.status {
		case "FAIL":
			fails++
		case "WARN":
			warns++
		}
	}
	fmt.Printf("doctor: %d pass, %d warn, %d fail\n", len(checks)-fails-warns, warns, fails)
	if fails > 0 {
		return fmt.Errorf("doctor found %d failing check(s) — fix the FAIL lines above", fails)
	}
	return nil
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// profileReport splits a gif.yaml profile into fields that apply without
// trust (provider, model, max_turns, context_tokens, websearch) and fields
// that execute code, redirect API traffic, inject prompts or weaken approvals
// (checker, base_url, mcp_servers, system_append, approve), which are
// ignored until the workspace is trusted.
func profileReport(p config.Config, trusted bool) (applied, ignored []string) {
	harmless := []struct {
		name string
		set  bool
	}{{"provider", p.Provider != ""}, {"model", p.Model != ""}, {"max_turns", p.MaxTurns != 0},
		{"context_tokens", p.ContextTokens != 0}, {"websearch", p.Websearch != ""},
		{"planner_model", p.PlannerModel != ""}, {"summarise_model", p.SummariseModel != ""},
		{"reflect_model", p.ReflectModel != ""}, {"worker_model", p.WorkerModel != ""}}
	for _, h := range harmless {
		if h.set {
			applied = append(applied, h.name)
		}
	}
	risky := []struct {
		name string
		set  bool
	}{{"checker", p.Checker != ""}, {"base_url", p.BaseURL != ""}, {"mcp_servers", len(p.MCPServers) > 0},
		{"system_append", p.SystemAppend != ""}, {"approve", p.Approve}}
	for _, r := range risky {
		if !r.set {
			continue
		}
		if trusted {
			applied = append(applied, r.name+" (trusted)")
		} else {
			ignored = append(ignored, r.name+" — untrusted (pass -trust-config)")
		}
	}
	return
}
