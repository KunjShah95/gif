package tools

import (
	"encoding/json"
	"strings"

	"github.com/KunjShah95/gif/internal/llm"
)

// NormalizeCall maps common cross-harness tool names/args (Claude Code,
// Codex, OpenCode, etc.) to GIF's canonical names. It returns a normalized
// copy; the original is not mutated.
func NormalizeCall(call llm.ToolCall) llm.ToolCall {
	name := call.Name
	m := argsMap(call.Args)
	changed := false
	set := func(k, v string) { m[k] = v; changed = true }
	switch name {
	case "bash", "shell", "exec_command":
		name = "run_command"
		changed = true
		if strArg(m, "command", "cmd") == "" {
			for _, k := range []string{"cmd", "script"} {
				if v := strArg(m, k); v != "" {
					set("command", v)
					break
				}
			}
		}
	case "read", "read_file_text":
		name = "read_file"
		changed = true
		if strArg(m, "path", "file") == "" {
			if v := strArg(m, "file_path"); v != "" {
				set("path", v)
			}
		}
	case "write":
		name = "write_file"
		changed = true
		if strArg(m, "path", "file") == "" {
			if v := strArg(m, "file_path"); v != "" {
				set("path", v)
			}
		}
	case "edit", "patch", "str_replace_editor":
		name = "edit_file"
		changed = true
		if strArg(m, "path", "file") == "" {
			if v := strArg(m, "file_path"); v != "" {
				set("path", v)
			}
		}
		if strArg(m, "old") == "" {
			if v := strArg(m, "old_string"); v != "" {
				set("old", v)
			}
		}
		if strArg(m, "new") == "" {
			if v := strArg(m, "new_string"); v != "" {
				set("new", v)
			}
		}
	case "grep", "rg":
		name = "search"
		changed = true
		if strArg(m, "query", "pattern") == "" {
			if v := strArg(m, "regex"); v != "" {
				set("query", v)
			}
		}
		if strArg(m, "path", "dir") == "" {
			if v := strArg(m, "directory"); v != "" {
				set("path", v)
			}
		}
	case "glob", "find_files":
		name = "find"
		changed = true
		if strArg(m, "pattern", "glob") == "" {
			if v := strArg(m, "file_pattern"); v != "" {
				set("pattern", v)
			}
		}
	case "ls":
		name = "list_dir"
		changed = true
	}
	if !changed {
		return call
	}
	out := call
	out.Name = name
	if b, err := json.Marshal(m); err == nil {
		out.Args = b
	}
	// preserve original raw args only when no arg remap happened but name changed
	_ = strings.TrimSpace
	return out
}
