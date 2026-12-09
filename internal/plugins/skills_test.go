package plugins

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSkill(t *testing.T, root, dir, body string) {
	t.Helper()
	p := filepath.Join(Dir(root), dir)
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "skill.json"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLoadSkills(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "good", `{"name":"echo","description":"echo args","command":["go","version"]}`)
	writeSkill(t, root, "broken", `{not json`)
	writeSkill(t, root, "badname", `{"name":"../escape","command":["x"]}`)
	writeSkill(t, root, "nocmd", `{"name":"nocmd"}`)
	writeSkill(t, root, "dup", `{"name":"echo","command":["x"]}`)

	res := Load(root)
	if len(res.Skills) != 1 || res.Skills[0].Name != "skill__echo" {
		t.Fatalf("skills = %+v", res.Skills)
	}
	if string(res.Skills[0].Parameters) != `{"type":"object"}` {
		t.Fatalf("default parameters = %s", res.Skills[0].Parameters)
	}
	if len(res.Warnings) != 4 {
		t.Fatalf("warnings = %v", res.Warnings)
	}
}

func TestLoadSkillsMissingDir(t *testing.T) {
	res := Load(t.TempDir())
	if len(res.Skills) != 0 || len(res.Warnings) != 0 {
		t.Fatalf("empty workspace: %+v", res)
	}
}

func TestSkillRun(t *testing.T) {
	root := t.TempDir()
	prog := filepath.Join(root, "progs", "echo")
	if err := os.MkdirAll(prog, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package main
import ("io"; "os")
func main() { b, _ := io.ReadAll(os.Stdin); os.Stdout.Write(b) }
`
	if err := os.WriteFile(filepath.Join(prog, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	s := Skill{
		Name: "skill__echo", Root: root,
		Command: []string{"go", "run", filepath.Join("progs", "echo", "main.go")},
	}
	args := json.RawMessage(`{"path":"a.go"}`)
	out, err := s.Run(context.Background(), args)
	if err != nil {
		t.Fatal(err)
	}
	if out != string(args) {
		t.Fatalf("out = %q, want %q", out, args)
	}
}

func TestSkillRunFailure(t *testing.T) {
	root := t.TempDir()
	prog := filepath.Join(root, "progs", "fail")
	if err := os.MkdirAll(prog, 0o755); err != nil {
		t.Fatal(err)
	}
	src := `package main
import ("fmt"; "os")
func main() { fmt.Fprintln(os.Stderr, "boom"); os.Exit(1) }
`
	if err := os.WriteFile(filepath.Join(prog, "main.go"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	s := Skill{Name: "skill__fail", Root: root, Command: []string{"go", "run", filepath.Join("progs", "fail", "main.go")}}
	_, err := s.Run(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("expected stderr in the error, got %v", err)
	}
}

func TestLoadIgnoresLearnedSkillDirs(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(Dir(root), "learned-one")
	_ = os.MkdirAll(dir, 0o755)
	_ = os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte("---\nname: learned-one\n---\nsteps\n"), 0o644)
	res := Load(root)
	if len(res.Skills) != 0 || len(res.Warnings) != 0 {
		t.Fatalf("learned skills must not be treated as broken local tools: %+v", res)
	}
}
