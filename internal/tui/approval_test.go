package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/KunjShah95/gif/internal/commands"
)

func TestApprovalDialogApproveAndDeny(t *testing.T) {
	for _, tc := range []struct {
		key  string
		want bool
	}{{"y", true}, {"n", false}, {"esc", false}} {
		m := NewRun(func() {})
		out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		m = out.(Model)
		reply := make(chan bool, 1)
		out, _ = m.Update(ApprovalMsg{Tool: "run_command", Reason: "destructive pattern", Args: `{"command":"rm -rf build"}`, Reply: reply})
		m = out.(Model)
		view := m.View()
		if !strings.Contains(view, "Approve tool call?") || !strings.Contains(view, "run_command") {
			t.Fatalf("dialog not rendered:\n%s", view)
		}
		var msg tea.KeyMsg
		if tc.key == "esc" {
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		} else {
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(tc.key)}
		}
		out, _ = m.Update(msg)
		m = out.(Model)
		if got := <-reply; got != tc.want {
			t.Fatalf("%s: reply=%v want %v", tc.key, got, tc.want)
		}
		if m.approval != nil {
			t.Fatalf("%s: dialog should close", tc.key)
		}
	}
}

func TestPlanModeIsPassedToSubmit(t *testing.T) {
	var gotPlan bool
	submitted := 0
	m := NewRunWithInfo(func() {}, "ollama", "qwen", "")
	m.EnableSessionPrompt(&commands.State{Provider: "ollama", Model: "qwen", Plan: true}, nil, nil,
		func(_ string, _ []string, plan bool) { submitted++; gotPlan = plan }, nil)
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	m = typeText(m, "plan this")
	out, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = out.(Model)
	if cmd != nil {
		cmd()
	}
	if submitted != 1 || !gotPlan {
		t.Fatalf("submitted=%d plan=%v; /plan on should reach the submit callback", submitted, gotPlan)
	}
}

func TestApprovalDialogSessionAllowKey(t *testing.T) {
	m := NewRun(func() {})
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	reply := make(chan bool, 1)
	var remembered string
	out, _ = m.Update(ApprovalMsg{
		Tool: "run_command", Reason: "destructive pattern", Args: `{"command":"go test ./..."}`, Reply: reply,
		Rule:     "run_command(go test*)",
		Always:   func(string) error { t.Error("s must not persist"); return nil },
		Remember: func(r string) error { remembered = r; return nil },
	})
	m = out.(Model)
	if view := m.View(); !strings.Contains(view, "s allow this session") {
		t.Fatalf("session hint missing:\n%s", view)
	}
	out, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("s")})
	m = out.(Model)
	if got := <-reply; !got {
		t.Fatal("s must approve")
	}
	if remembered != "run_command(go test*)" {
		t.Fatalf("remembered=%q", remembered)
	}
}

func TestPermissionsPanelListsAndRemoves(t *testing.T) {
	var removed []string
	rules := map[string][]string{"allow": {"run_command(go test*)"}, "sess": {"write_file(docs/*)"}}
	PermissionsSnapshot = func() (allow, ask, deny, sess []string) {
		return rules["allow"], nil, nil, rules["sess"]
	}
	PermissionsHandler = func(args string) (string, error) {
		removed = append(removed, args)
		// emulate removal so the refreshed list shrinks
		for k := range rules {
			out := rules[k][:0]
			for _, r := range rules[k] {
				if "remove "+r != args {
					out = append(out, r)
				}
			}
			rules[k] = out
		}
		return "removed", nil
	}
	t.Cleanup(func() { PermissionsSnapshot, PermissionsHandler = nil, nil })

	m := NewRun(func() {})
	out, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = out.(Model)
	if cmd := m.openPermissionsDialog(); cmd != nil {
		t.Fatalf("open panel cmd=%v", cmd)
	}
	if !m.pickMode || m.pickKind != "perms" {
		t.Fatalf("panel not open: mode=%v kind=%q", m.pickMode, m.pickKind)
	}
	if view := m.View(); !strings.Contains(view, "run_command(go t") || !strings.Contains(view, "session only") {
		t.Fatalf("panel should list persisted + session rules:\n%s", view)
	}
	if _, ok := m.pickedExtra("perms", "run_command(go test*)"); !ok {
		t.Fatal("perms pick not handled")
	}
	if len(removed) != 1 || removed[0] != "remove run_command(go test*)" {
		t.Fatalf("handler calls=%v", removed)
	}
	if !m.pickMode || m.pickKind != "perms" {
		t.Fatal("panel should re-open after removal")
	}
}
