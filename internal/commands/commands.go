// Package commands implements GIF's slash-command system (OpenTUI
// command-palette pattern): /help /provider /providers /model /models
// /attach /image /speak /tts /voice /tools /status /clear /plan /sessions
// /run /update /exit. One registry drives the TUI compose screen, the Ctrl+P
// palette, and the plain-terminal REPL, so behaviour is identical everywhere.
package commands

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/project"
)

// State is the mutable session configuration slash commands operate on.
type State struct {
	Provider string
	Model    string
	Task     string
	Images   []string
	Speak    bool
	MCP      bool
	BaseURL  string // display only (resolved provider endpoint)
	// Session display context for the TUI sidebar (GIF-style panels).
	Workspace string   // absolute workspace root
	Files     []string // workspace-relative file paths for @-mention completion
	Lessons   int      // sleep-consolidation lessons available
	Plan      bool     // plan-and-execute mode for submitted tasks
	Thinking  string   // reasoning-effort level for submitted tasks ("" = provider default)
	Mode      string   // agent mode: build|plan|readonly (project.LookupMode)
	// ModelCycle is the scoped model list ctrl+x m cycles through
	// (gif run -models a,b,c; pi --models + Ctrl+P parity).
	ModelCycle []string
}

// NextModel advances st.Model to the next entry of st.ModelCycle (wrapping;
// a model not in the list jumps to the first) and returns it, "" when no
// cycle is configured.
func NextModel(st *State) string {
	if st == nil || len(st.ModelCycle) == 0 {
		return ""
	}
	next := st.ModelCycle[0]
	for i, m := range st.ModelCycle {
		if m == st.Model {
			next = st.ModelCycle[(i+1)%len(st.ModelCycle)]
			break
		}
	}
	st.Model = next
	return next
}

// Callbacks supply context-specific effects. Nil callbacks fall back to
// built-in defaults (provider/table listing, file checks) or a clear
// "not configured here" message — never a panic.
type Callbacks struct {
	Attach    func(path string) error
	Paste     func() (string, error) // save the clipboard image, return its path
	Unattach  func(i int) bool       // remove attachment i (0-based); i<0 = all
	Speak     func(text string) error
	Dictate   func() (string, error)
	Providers func() string
	Models    func() ([]string, error)
	Tools     func() string
	Clear     func()
	Resume    func(id string) error // load a past run's transcript as context
	// Restore rolls the workspace back to a run checkpoint; apply=false only
	// describes what would change (confirmation step).
	Restore func(runID string, seq int, apply bool) (string, error)
	// Cost reports this session's real token/cost totals.
	Cost func() string
	// Update checks for and installs a newer gif release, returning a
	// human-readable summary.
	Update func() (string, error)
	// Permissions lists or edits persisted tool rules (args: "" | "allow RULE" | ...).
	Permissions func(args string) (string, error)
}

type Command struct {
	Name  string
	Desc  string
	Usage string
}

var All = []Command{
	{"help", "list slash commands", "/help"},
	{"provider", "show/set LLM provider", "/provider [name]"},
	{"providers", "list providers (US/China/EU/India/local)", "/providers"},
	{"model", "show/set model", "/model [name]"},
	{"models", "list models available from the current provider", "/models"},
	{"connect", "add/replace an API key for a provider, then pick a model", "/connect [provider]"},
	{"attach", "attach an image file (vision)", "/attach <path.png>"},
	{"image", "alias of attach", "/image <path>"},
	{"skills", "show skills the agent learned", "/skills"},
	{"memory", "show persistent memory", "/memory"},
	{"paste", "attach the image on the clipboard (or ctrl+v)", "/paste"},
	{"preview", "show a thumbnail of the attached image(s)", "/preview"},
	{"images", "list attached images", "/images"},
	{"unimage", "remove an attached image", "/unimage <n|all>"},
	{"speak", "speak text aloud (TTS)", "/speak [text]"},
	{"tts", "alias of speak", "/tts [text]"},
	{"voice", "dictate the task by microphone (STT)", "/voice"},
	{"tools", "list coding tools", "/tools"},
	{"status", "show session configuration", "/status"},
	{"clear", "clear the transcript/output area", "/clear"},
	{"plan", "toggle plan-and-execute mode", "/plan [on|off]"},
	{"thinking", "show/cycle reasoning effort level", "/thinking [level]"},
	{"mode", "show/set agent mode (build|plan|readonly)", "/mode [build|plan|readonly]"},
	{"sessions", "list past runs, or reopen a transcript", "/sessions [run-id]"},
	{"undo", "revert the file changes of the last task", "/undo"},
	{"redo", "re-apply the changes you just undid", "/redo"},
	{"mcp", "list, add or remove external MCP servers (gif.yaml)", "/mcp [add NAME CMD|URL | remove NAME]"},
	{"restore", "roll the workspace back to a run checkpoint and resume its transcript", "/restore <run-id> [seq] [yes]"},
	{"resume", "load a past run's context into the next task", "/resume <run-id>"},
	{"run", "run the agent now with a task", "/run <task...>"},
	{"compact", "compact conversation history before the next task (optional focus for the summary)", "/compact [focus]"},
	{"thinking", "show or set the reasoning effort for the next tasks", "/thinking [off|minimal|low|medium|high|xhigh|max|default]"},
	{"steer", "send a message to the running task; delivered before the model's next turn", "/steer <message>"},
	{"init", "have the agent write an AGENTS.md for this project", "/init"},
	{"review", "review the uncommitted changes for bugs", "/review [focus]"},
	{"diff", "show current git diff (or pass args like --staged)", "/diff [git-diff-args]"},
	{"permissions", "show or edit persisted allow/ask/deny tool rules", "/permissions [allow|ask|deny|remove RULE]"},
	{"cost", "explain where to see token/cost totals", "/cost"},
	{"update", "check for and install the latest gif release", "/update"},
	{"exit", "quit", "/exit"},
}

type Result struct {
	Output string
	Quit   bool
	Action string // "", "run", "pick_providers", "pick_commands"
}

var compactRequested atomic.Bool

// RequestCompact asks the harness to compact conversation history before the
// next run, even if it is under the token budget (GIF "compact session").
func RequestCompact() { compactRequested.Store(true) }

// TakeCompact reports and clears a pending compaction request.
func TakeCompact() bool { return compactRequested.Swap(false) }

// Selection is the provider/model the interactive session has chosen.
type Selection struct{ Provider, Model string }

var selected atomic.Value // Selection

// PublishSelection records the session's provider/model as a task is
// submitted (called on the UI goroutine, so the run goroutine reads a
// consistent snapshot instead of racing the UI's state).
func PublishSelection(provider, model string) { selected.Store(Selection{provider, model}) }

// Selected returns the last published selection.
func Selected() Selection {
	v, _ := selected.Load().(Selection)
	return v
}

var thinkingLevel atomic.Value // string: /thinking override for interactive runs

// SetThinking sets the session's thinking level for the next runs.
func SetThinking(level string) { thinkingLevel.Store(level) }

// Thinking returns the /thinking override ("" = use the run default).
func Thinking() string {
	v, _ := thinkingLevel.Load().(string)
	return v
}

var compactFocus atomic.Value // string: what the next compaction summary should emphasise

// RequestCompactFocus is RequestCompact with instructions for the summary
// (pi /compact <instructions>), e.g. "keep the failing test names".
func RequestCompactFocus(focus string) {
	compactFocus.Store(focus)
	RequestCompact()
}

// TakeCompactFocus returns and clears the pending compaction focus.
func TakeCompactFocus() string {
	v, _ := compactFocus.Swap("").(string)
	return v
}

var (
	steerMu sync.Mutex
	steerQ  []string
)

// Steer queues a user message for the running task (pi-style steering:
// it is injected before the model's next turn instead of waiting for the
// run to end, unlike a queued follow-up task).
func Steer(msg string) {
	steerMu.Lock()
	steerQ = append(steerQ, msg)
	steerMu.Unlock()
}

// DrainSteer returns and clears pending steering messages.
func DrainSteer() []string {
	steerMu.Lock()
	defer steerMu.Unlock()
	out := steerQ
	steerQ = nil
	return out
}

func Names() []string {
	var out []string
	for _, c := range All {
		out = append(out, c.Name)
	}
	return out
}

// Parse splits "/name args…" into name/args. ok=false for non-commands.
func Parse(line string) (name, args string, ok bool) {
	s := strings.TrimSpace(line)
	if !strings.HasPrefix(s, "/") {
		return "", "", false
	}
	s = strings.TrimPrefix(s, "/")
	name, rest, _ := strings.Cut(s, " ")
	return strings.ToLower(strings.TrimSpace(name)), strings.TrimSpace(rest), true
}

func helpText() string {
	var b strings.Builder
	b.WriteString("Slash commands (custom ones live in .gif/commands/*.md):\n")
	for _, c := range All {
		fmt.Fprintf(&b, "  /%-10s %-52s %s\n", c.Name, c.Desc, c.Usage)
	}
	return strings.TrimRight(b.String(), "\n")
}

func providersText() string {
	var b strings.Builder
	for _, p := range llm.AllProviders() {
		fmt.Fprintf(&b, "  %-12s %-22s %-18s %s\n", p.Name, p.Label, p.Region, p.Notes)
	}
	return strings.TrimRight(b.String(), "\n")
}

func toolsText() string {
	return "tools: list_dir, read_file, write_file, search, run_tests, run_command, git_status, git_diff (native + MCP)"
}

func isImageFile(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
	default:
		return false
	}
	info, err := os.Stat(p)
	return err == nil && !info.IsDir()
}

// Execute runs one slash-command line against state.
func Execute(ctx context.Context, st *State, cb Callbacks, line string) (Result, error) {
	name, args, ok := Parse(line)
	if !ok {
		return Result{}, fmt.Errorf("not a slash command: %q", line)
	}
	switch name {
	case "help":
		return Result{Output: helpText()}, nil
	case "exit", "quit", "q":
		return Result{Output: "bye", Quit: true}, nil
	case "provider":
		if args == "" {
			return Result{Output: fmt.Sprintf("provider: %s (try /providers, or /provider <name>)", st.Provider), Action: "pick_providers"}, nil
		}
		p, found := llm.Lookup(args)
		if !found {
			return Result{Output: fmt.Sprintf("unknown provider %q — /providers lists them", args)}, nil
		}
		if st.Provider != p.Name {
			st.Model = "" // a model id from another vendor is stale
		}
		st.Provider = p.Name
		st.BaseURL = p.BaseURL
		return Result{Output: fmt.Sprintf("provider set: %s (%s, %s)", p.Name, p.Label, p.Region)}, nil
	case "providers":
		if cb.Providers != nil {
			return Result{Output: cb.Providers()}, nil
		}
		return Result{Output: providersText()}, nil
	case "model":
		if args == "" {
			return Result{Output: fmt.Sprintf("model: %s (provider %s) — set with /model <name>", orNone(st.Model), st.Provider)}, nil
		}
		st.Model = args
		return Result{Output: fmt.Sprintf("model set: %s (provider %s)", st.Model, st.Provider)}, nil
	case "connect":
		return Result{Output: "store a key with: gif auth login -provider <name>  (the interactive TUI has a masked /connect dialog)"}, nil
	case "models":
		if cb.Models == nil {
			return Result{Output: "model listing not wired in this context"}, nil
		}
		models, err := cb.Models()
		if err != nil {
			return Result{Output: "models error: " + err.Error()}, nil
		}
		if len(models) == 0 {
			return Result{Output: fmt.Sprintf("no models reported by provider %s (is it running? try `gif models -provider %s`)", st.Provider, st.Provider)}, nil
		}
		var b strings.Builder
		for i, m := range models {
			fmt.Fprintf(&b, "  %2d. %s\n", i+1, m)
		}
		return Result{Output: strings.TrimRight(b.String(), "\n")}, nil
	case "paste":
		if cb.Paste == nil {
			return Result{Output: "clipboard images are only available in the TUI (use ctrl+v)"}, nil
		}
		p, err := cb.Paste()
		if err != nil {
			return Result{Output: "paste: " + err.Error()}, nil
		}
		if cb.Attach != nil {
			if err := cb.Attach(p); err != nil {
				return Result{Output: "attach error: " + err.Error()}, nil
			}
		} else {
			st.Images = append(st.Images, p)
		}
		return Result{Output: fmt.Sprintf("🖼 pasted: %s (%d total)", filepath.Base(p), len(st.Images))}, nil
	case "images":
		if len(st.Images) == 0 {
			return Result{Output: "no images attached (ctrl+v pastes the clipboard image · /attach <path>)"}, nil
		}
		var b strings.Builder
		for i, p := range st.Images {
			size := ""
			if fi, err := os.Stat(p); err == nil {
				size = fmt.Sprintf(" (%d KB)", (fi.Size()+1023)/1024)
			}
			fmt.Fprintf(&b, "  %d. %s%s\n", i+1, p, size)
		}
		return Result{Output: strings.TrimRight(b.String(), "\n")}, nil
	case "unimage":
		if len(st.Images) == 0 {
			return Result{Output: "no images attached"}, nil
		}
		idx := -1
		if a := strings.TrimSpace(args); a != "" && a != "all" {
			n, err := strconv.Atoi(a)
			if err != nil || n < 1 || n > len(st.Images) {
				return Result{Output: fmt.Sprintf("usage: /unimage <1-%d|all>", len(st.Images))}, nil
			}
			idx = n - 1
		}
		if cb.Unattach != nil {
			cb.Unattach(idx)
		}
		if idx < 0 {
			st.Images = nil
		} else {
			st.Images = append(append([]string{}, st.Images[:idx]...), st.Images[idx+1:]...)
		}
		return Result{Output: fmt.Sprintf("🖼 %d attached", len(st.Images))}, nil
	case "attach", "image":
		if args == "" {
			return Result{Output: "usage: /attach <path.png|jpg|gif|webp>"}, nil
		}
		if cb.Attach != nil {
			if err := cb.Attach(args); err != nil {
				return Result{Output: "attach error: " + err.Error()}, nil
			}
		} else {
			if !isImageFile(args) {
				return Result{Output: fmt.Sprintf("not an existing image file: %s", args)}, nil
			}
			st.Images = append(st.Images, args)
		}
		return Result{Output: fmt.Sprintf("🖼 attached: %s (%d total)", args, len(st.Images))}, nil
	case "speak", "tts":
		text := args
		if text == "" {
			text = st.Task
		}
		if text == "" {
			return Result{Output: "nothing to speak: /speak <text> or set a task first"}, nil
		}
		if cb.Speak == nil {
			return Result{Output: "TTS not configured in this context (set GIF_TTS_PROVIDER + key)"}, nil
		}
		if err := cb.Speak(text); err != nil {
			return Result{Output: "tts error: " + err.Error()}, nil
		}
		return Result{Output: "🔊 spoken"}, nil
	case "voice", "dictate":
		if cb.Dictate == nil {
			return Result{Output: "dictation not available here (in the TUI press Ctrl+R)"}, nil
		}
		text, err := cb.Dictate()
		if err != nil {
			return Result{Output: "voice error: " + err.Error()}, nil
		}
		if strings.TrimSpace(st.Task) == "" {
			st.Task = text
		} else {
			st.Task += " " + text
		}
		return Result{Output: "🎙 dictated: " + text}, nil
	case "tools":
		if cb.Tools != nil {
			return Result{Output: cb.Tools()}, nil
		}
		return Result{Output: toolsText()}, nil
	case "status":
		modeName, _ := project.LookupMode(st.Mode)
		return Result{Output: fmt.Sprintf("provider=%s model=%s thinking=%s mode=%s mcp=%v speak=%v images=%d task=%q",
			st.Provider, orNone(st.Model), orNone(st.Thinking), modeName.Name, st.MCP, st.Speak, len(st.Images), truncate(st.Task, 80))}, nil
	case "clear":
		if cb.Clear != nil {
			cb.Clear()
		}
		return Result{Output: ""}, nil
	case "thinking":
		lv := strings.ToLower(strings.TrimSpace(args))
		if lv == "" {
			st.Thinking = NextThinking(st.Thinking)
			SetThinking(st.Thinking)
			return Result{Output: fmt.Sprintf("thinking: %s (applies to the next task; /thinking <level> to set)", st.Thinking)}, nil
		}
		if lv == "default" {
			st.Thinking = ""
			SetThinking("")
			return Result{Output: "thinking: back to the run default"}, nil
		}
		if !llm.ValidThinkingLevel(lv) {
			return Result{Output: fmt.Sprintf("thinking: invalid level %q (want off|minimal|low|medium|high|xhigh|max)", args)}, nil
		}
		st.Thinking = lv
		SetThinking(lv)
		return Result{Output: fmt.Sprintf("thinking set: %s (applies to the next task)", lv)}, nil
	case "plan":
		switch args {
		case "on":
			st.Plan = true
		case "off":
			st.Plan = false
		default:
			st.Plan = !st.Plan
		}
		state := "off"
		if st.Plan {
			state = "on"
		}
		return Result{Output: fmt.Sprintf("plan mode %s (applies to the next task)", state)}, nil
	case "mode":
		cur, _ := project.LookupMode(st.Mode)
		if args == "" {
			var b strings.Builder
			b.WriteString(fmt.Sprintf("agent mode: %s (applies to the next task)\n", cur.Name))
			for _, m := range project.AllModes() {
				b.WriteString(fmt.Sprintf("  %-9s %s\n", m.Name, m.Description))
			}
			return Result{Output: strings.TrimRight(b.String(), "\n")}, nil
		}
		m, ok := project.LookupMode(args)
		if !ok {
			return Result{Output: fmt.Sprintf("unknown mode %q (want %s)", args, project.ModeNames())}, nil
		}
		st.Mode = m.Name
		return Result{Output: fmt.Sprintf("agent mode set: %s (%s)", m.Name, m.Description)}, nil
	case "sessions":
		return Result{Output: listSessions(st.Workspace, args)}, nil
	case "resume":
		if args == "" {
			return Result{Output: "usage: /resume <run-id> (list ids with /sessions)"}, nil
		}
		if cb.Resume == nil {
			return Result{Output: "resume is not available here; restart with: gif run -resume " + args}, nil
		}
		if err := cb.Resume(args); err != nil {
			return Result{Output: "resume error: " + err.Error()}, nil
		}
		return Result{Output: "resumed " + args + ": its transcript is now context for the next task"}, nil
	case "run":
		if args == "" {
			args = st.Task
		}
		if strings.TrimSpace(args) == "" {
			return Result{Output: "usage: /run <task...> (or just type the task)"}, nil
		}
		st.Task = args
		return Result{Output: "running: " + args, Action: "run"}, nil
	case "restore":
		f := strings.Fields(args)
		if len(f) == 0 || cb.Restore == nil {
			return Result{Output: "usage: /restore <run-id> [seq] [yes] — list ids with /sessions; without 'yes' it only shows what would be overwritten"}, nil
		}
		id, seq, yes := f[0], 0, false
		for _, a := range f[1:] {
			if a == "yes" || a == "-y" {
				yes = true
			} else if n, err := strconv.Atoi(a); err == nil {
				seq = n
			}
		}
		out, err := cb.Restore(id, seq, yes)
		if err != nil {
			return Result{Output: "restore error: " + err.Error()}, nil
		}
		return Result{Output: out}, nil
	case "steer":
		if strings.TrimSpace(args) == "" {
			return Result{Output: "usage: /steer <message> — delivered to the running task before its next model turn"}, nil
		}
		Steer(strings.TrimSpace(args))
		return Result{Output: "steering message queued for the running task's next turn"}, nil
	case "compact":
		if f := strings.TrimSpace(args); f != "" {
			RequestCompactFocus(f)
			return Result{Output: "history will be compacted before the next task, focusing on: " + f}, nil
		}
		RequestCompact()
		return Result{Output: "history will be compacted before the next task"}, nil
	case "init":
		st.Task = "Explore this repository and write an AGENTS.md at its root: build/test/lint commands, architecture overview, code conventions, and gotchas an agent must know. Keep it under 80 lines and only state facts you verified in the code."
		return Result{Output: "running /init", Action: "run"}, nil
	case "review":
		st.Task = "Review the uncommitted changes (git diff, git status) for correctness bugs, missing tests and risky edits. Do not modify files; report findings ranked by severity with file:line." + func() string {
			if args != "" {
				return " Focus on: " + args
			}
			return ""
		}()
		return Result{Output: "running /review", Action: "run"}, nil
	case "diff":
		cmdArgs := []string{"diff"}
		if strings.TrimSpace(args) != "" {
			cmdArgs = append(cmdArgs, strings.Fields(args)...)
		}
		cmd := exec.CommandContext(ctx, "git", cmdArgs...)
		if st.Workspace != "" {
			cmd.Dir = st.Workspace
		}
		out, err := cmd.CombinedOutput()
		s := strings.TrimSpace(string(out))
		if err != nil && s == "" {
			return Result{Output: "git diff error: " + err.Error()}, nil
		}
		if s == "" {
			return Result{Output: "(no diff)"}, nil
		}
		if len(s) > 12000 {
			s = s[:12000] + "\n...[truncated]"
		}
		return Result{Output: s}, nil
	case "permissions", "perms":
		if cb.Permissions == nil {
			return Result{Output: "permissions are not available in this screen; edit .gif/settings.json or ~/.gif/settings.json"}, nil
		}
		out, err := cb.Permissions(args)
		if err != nil {
			return Result{Output: "permissions error: " + err.Error()}, nil
		}
		return Result{Output: out}, nil
	case "cost":
		if cb.Cost != nil {
			return Result{Output: cb.Cost()}, nil
		}
		return Result{Output: "totals for past runs: gif stats"}, nil
	case "update":
		if cb.Update == nil {
			return Result{Output: "update is not available here; run `gif update` in a terminal"}, nil
		}
		out, err := cb.Update()
		if err != nil {
			return Result{Output: "update error: " + err.Error()}, nil
		}
		return Result{Output: out}, nil
	default:
		home, _ := os.UserHomeDir()
		if c, ok := project.FindCommand(project.LoadCommands(st.Workspace, home), name); ok {
			st.Task = c.Render(args)
			return Result{Output: "running /" + name, Action: "run"}, nil
		}
		return Result{Output: fmt.Sprintf("unknown command /%s — try /help", name)}, nil
	}
}

func orNone(s string) string {
	if s == "" {
		return "(unset)"
	}
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// ThinkingLevels are the reasoning-effort levels in cycle order (pi parity).
var ThinkingLevels = []string{"off", "minimal", "low", "medium", "high", "xhigh", "max"}

// NextThinking returns the next level after cur (wrapping to off).
func NextThinking(cur string) string {
	idx := -1
	for i, l := range ThinkingLevels {
		if l == strings.ToLower(strings.TrimSpace(cur)) {
			idx = i
		}
	}
	return ThinkingLevels[(idx+1)%len(ThinkingLevels)]
}
