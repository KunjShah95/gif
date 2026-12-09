package learn

import (
	"strings"
	"time"
)

// Context builds the learning block appended to a run's system prompt:
// memory snapshot, the evolved playbook, an index of relevant skills (full
// text is loaded on demand with skill_view — progressive disclosure keeps
// tokens low), and short instructions for self-improvement.
func Context(ws, task string) string {
	var b strings.Builder
	if m := ReadMemory(ws, "user"); len(m) > 0 {
		b.WriteString("About the user (persistent memory):\n- " + strings.Join(m, "\n- ") + "\n\n")
	}
	if m := ReadMemory(ws, "project"); len(m) > 0 {
		b.WriteString("About this project (persistent memory):\n- " + strings.Join(m, "\n- ") + "\n\n")
	}
	if p := ReadPlaybook(ws); p != "" {
		b.WriteString("Playbook (rules distilled from past runs):\n" + p + "\n\n")
	}
	if cat := Catalog(ws, task, 0, time.Now()); cat != "" {
		b.WriteString(cat + "\n\n")
	}
	b.WriteString("Self-improvement: after a non-trivial task with a repeatable procedure, save it with skill_manage(create). " +
		"If a skill you used was wrong or incomplete, fix it with skill_manage(patch). " +
		"Record durable project/user facts with memory(add). Use session_search to recall earlier similar work.")
	return b.String()
}
