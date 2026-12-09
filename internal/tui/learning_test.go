package tui

import (
	"strings"
	"testing"

	"github.com/KunjShah95/gif/internal/learn"
	"github.com/charmbracelet/x/ansi"
)

func TestFormatLearnEvent(t *testing.T) {
	ev := FormatEvent("learn", map[string]any{
		"applied": []string{"skill create add-test"},
		"refused": []any{"skill create evil: refused: prompt-injection"},
	})
	txt := ansi.Strip(ev.Text)
	if !strings.Contains(txt, "learned: skill create add-test") || !strings.Contains(txt, "refused:") {
		t.Fatalf("%q", txt)
	}
	if e := ansi.Strip(FormatEvent("learn", map[string]any{"error": "boom"}).Text); !strings.Contains(e, "skipped") {
		t.Fatalf("%q", e)
	}
}

func TestSkillsAndMemoryDialogs(t *testing.T) {
	var submits []string
	m := newMultiModel(t, &submits)
	ws := m.cmdState.Workspace
	t.Setenv("GIF_HOME", t.TempDir())
	_ = learn.CreateSkill(ws, learn.Skill{Name: "fix-go-tests", Description: "fix failing go tests", Body: "steps"})
	_ = learn.MemoryAdd(ws, "project", "uses table tests")

	m.openLearningDialog("Skills the agent learned", false)
	if m.dlg == nil || !strings.Contains(ansi.Strip(m.View()), "fix-go-tests") {
		t.Fatal("/skills dialog should list skills")
	}
	m.dlg = nil
	m.openLearningDialog("Persistent memory", true)
	if !strings.Contains(ansi.Strip(m.View()), "uses table tests") {
		t.Fatal("/memory dialog should list entries")
	}
}
