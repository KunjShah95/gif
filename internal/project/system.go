package project

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// SystemFiles loads the system-prompt override and append files (pi
// parity): SYSTEM.md replaces GIF's default prompt preamble (project
// .gif/SYSTEM.md wins over ~/.gif/SYSTEM.md); APPEND_SYSTEM.md from both
// places is appended (home first, project last). Missing files are "".
func SystemFiles(root, home string) (override, appendText string) {
	read := func(p string) string {
		data, err := os.ReadFile(p)
		if err != nil {
			return ""
		}
		s := strings.TrimSpace(string(data))
		if len(s) > maxInstructionBytes {
			s = s[:maxInstructionBytes] + "\n...[truncated]"
		}
		return s
	}
	var dirs []string
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".gif"))
	}
	if root != "" {
		dirs = append(dirs, filepath.Join(root, ".gif"))
	}
	var apps []string
	for _, d := range dirs {
		if s := read(filepath.Join(d, "SYSTEM.md")); s != "" {
			override = s // later (project) wins
		}
		if s := read(filepath.Join(d, "APPEND_SYSTEM.md")); s != "" {
			apps = append(apps, s)
		}
	}
	return override, strings.Join(apps, "\n\n")
}

// ToolGuidelines is the default operating guidance placed in the system
// prompt (omitted when a SYSTEM.md override is present).
const ToolGuidelines = `Working guidelines:
- Explore before changing: use search (regex grep), find (glob) and list_dir to locate code, then read_file the relevant parts. Prefer these tools over shell equivalents.
- read_file returns large files in windows; follow its "offset=" hint to page instead of re-reading from the top.
- Change files with edit_file (exact old text copied from the file; use edits:[...] for several changes to one file). Use write_file only for new files or complete rewrites.
- Independent read-only calls in one turn run in parallel: batch them.
- After changing code, run the tests or the relevant command and fix what fails before finishing.
- When done, reply briefly: what changed (file paths) and how it was verified.`

// Environment describes the host so the model writes commands for the
// right shell. Date-granular so the system prompt stays cache-stable
// within a day.
func Environment(root string, now time.Time) string {
	shell := "sh -c (POSIX shell)"
	if runtime.GOOS == "windows" {
		shell = "cmd.exe /C - use Windows cmd syntax (dir, type, findstr, set VAR=x &&), not bash; or use the file tools"
	}
	git := "no"
	branch := ""
	dirty := ""
	for d := root; d != ""; {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			git = "yes"
			branch = gitOut(d, "rev-parse", "--abbrev-ref", "HEAD")
			st := gitOut(d, "status", "--short")
			if strings.TrimSpace(st) == "" {
				dirty = "clean"
			} else {
				lines := strings.Split(strings.TrimSpace(st), "\n")
				dirty = fmt.Sprintf("dirty (%d changed)", len(lines))
			}
			break
		}
		p := filepath.Dir(d)
		if p == d {
			break
		}
		d = p
	}
	s := fmt.Sprintf("Environment:\n- OS: %s/%s\n- run_command shell: %s\n- Workspace root: %s (tool paths are relative to it)\n- Git repository: %s", runtime.GOOS, runtime.GOARCH, shell, root, git)
	if branch != "" {
		s += fmt.Sprintf("\n- Git branch: %s (%s)", branch, dirty)
	}
	s += fmt.Sprintf("\n- Date: %s", now.Format("2006-01-02"))
	return s
}

func gitOut(dir string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
