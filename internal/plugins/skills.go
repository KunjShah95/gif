// Package plugins loads local "skill" tools from <workspace>/.gif/skills.
//
// A skill is a directory with a skill.json manifest:
//
//	{
//	  "name": "count_lines",
//	  "description": "Count lines in a file",
//	  "command": ["python", "count.py"],
//	  "parameters": {"type": "object", "properties": {"path": {"type": "string"}}},
//	  "mutating": false
//	}
//
// The command runs without a shell, with the workspace as its working
// directory and the tool arguments (JSON) on stdin. Its stdout is the tool
// result. Because a skill executes workspace-supplied code, callers must only
// load skills from a trusted workspace (see -trust-config in gif).
package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/KunjShah95/gif/internal/llm"
	"github.com/KunjShah95/gif/internal/sandbox"
)

// Skill is one loaded local tool.
type Skill struct {
	Name        string // catalogue name (skill__<manifest name>)
	Description string
	Command     []string
	Parameters  json.RawMessage
	Mutating    bool
	Root        string // workspace, used as the command's working directory
}

// LoadResult is the outcome of scanning the skills directory. Warnings are
// per-skill problems: a malformed skill is skipped, the rest still load.
type LoadResult struct {
	Skills   []Skill
	Warnings []string
}

// Dir is the skills directory for a workspace.
func Dir(root string) string { return filepath.Join(root, ".gif", "skills") }

type manifest struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Command     []string        `json:"command"`
	Parameters  json.RawMessage `json:"parameters"`
	Mutating    bool            `json:"mutating"`
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// Load scans .gif/skills/*/skill.json. A missing directory is not an error.
func Load(root string) LoadResult {
	var res LoadResult
	entries, err := os.ReadDir(Dir(root))
	if err != nil {
		if !os.IsNotExist(err) {
			res.Warnings = append(res.Warnings, "skills dir: "+err.Error())
		}
		return res
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		path := filepath.Join(Dir(root), e.Name(), "skill.json")
		data, err := os.ReadFile(path)
		if err != nil {
			// A learned skill (SKILL.md, written by the agent — see internal/learn)
			// shares this directory but is not an executable local tool.
			if _, serr := os.Stat(filepath.Join(Dir(root), e.Name(), "SKILL.md")); serr == nil {
				continue
			}
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: %v", e.Name(), err))
			continue
		}
		var m manifest
		if err := json.Unmarshal(data, &m); err != nil {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: invalid skill.json: %v", e.Name(), err))
			continue
		}
		if !nameRe.MatchString(m.Name) {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: invalid name %q (letters, digits, _ and -)", e.Name(), m.Name))
			continue
		}
		if len(m.Command) == 0 || strings.TrimSpace(m.Command[0]) == "" {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: command is required", e.Name()))
			continue
		}
		name := "skill__" + m.Name
		if seen[name] {
			res.Warnings = append(res.Warnings, fmt.Sprintf("%s: duplicate skill name %q", e.Name(), m.Name))
			continue
		}
		seen[name] = true
		params := m.Parameters
		if len(params) == 0 {
			params = json.RawMessage(`{"type":"object"}`)
		}
		res.Skills = append(res.Skills, Skill{
			Name: name, Description: m.Description, Command: m.Command,
			Parameters: params, Mutating: m.Mutating, Root: root,
		})
	}
	sort.Slice(res.Skills, func(i, j int) bool { return res.Skills[i].Name < res.Skills[j].Name })
	return res
}

// Schema is the tool definition advertised to the model.
func (s Skill) Schema() llm.ToolSchema {
	return llm.ToolSchema{Name: s.Name, Description: s.Description + " (local skill)", Parameters: s.Parameters}
}

// RunSandboxed executes the skill under the sandbox wrapper (issue #43):
// the skill script runs with workDir as its only writable tree and the
// network off (subject to allowNet). Refused (ErrUnavailable wrapped) when
// the host cannot sandbox — never silently run unsandboxed.
func (s Skill) RunSandboxed(ctx context.Context, args json.RawMessage, workDir string, allowNet []string) (string, error) {
	if len(s.Command) == 0 {
		return "", fmt.Errorf("skill %s: no command", s.Name)
	}
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	line, err := sandbox.WrapArgv(workDir, s.Command, sandbox.WrapOpts{AllowNet: allowNet})
	if err != nil {
		return "", fmt.Errorf("skill %s: sandbox: %w", s.Name, err)
	}
	cmd := sandbox.ShellExec(ctx, line)
	cmd.Dir = s.Root
	cmd.Stdin = bytes.NewReader(args)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		return strings.TrimSpace(out.String()), fmt.Errorf("skill %s: %v: %s", s.Name, err, msg)
	}
	return strings.TrimSpace(out.String()), nil
}

// Run executes the skill with args (JSON) on stdin and returns its stdout.
func (s Skill) Run(ctx context.Context, args json.RawMessage) (string, error) {
	if len(s.Command) == 0 {
		return "", fmt.Errorf("skill %s: no command", s.Name)
	}
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	cmd := exec.CommandContext(ctx, s.Command[0], s.Command[1:]...)
	cmd.Dir = s.Root
	cmd.Stdin = bytes.NewReader(args)
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(errb.String())
		if msg == "" {
			msg = strings.TrimSpace(out.String())
		}
		return strings.TrimSpace(out.String()), fmt.Errorf("skill %s: %v: %s", s.Name, err, msg)
	}
	return strings.TrimSpace(out.String()), nil
}
