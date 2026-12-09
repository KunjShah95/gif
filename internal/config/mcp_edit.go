package config

import (
	"fmt"
	"os"
	"regexp"
	"strings"
)

var mcpNameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]*$`)

// AddMCPServer adds (or replaces) an external MCP server under mcp_servers in
// <root>/gif.yaml, creating the file or the block when missing and leaving
// every other line untouched. spec is a stdio command or an http(s) URL.
func AddMCPServer(root, name, spec string) error {
	name = strings.TrimSpace(name)
	spec = strings.TrimSpace(spec)
	if !mcpNameRE.MatchString(name) {
		return fmt.Errorf("invalid server name %q (letters, digits, - and _ only)", name)
	}
	if _, err := parseMCPServer(name, spec); err != nil {
		return err
	}
	if strings.ContainsAny(spec, "\r\n") {
		return fmt.Errorf("server spec must be a single line")
	}
	path := Path(root)
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	lines := splitLines(string(data))
	lines = removeMCPLine(lines, name)
	item := "  - " + name + ": " + spec
	if i := mcpBlockEnd(lines); i >= 0 {
		lines = append(lines[:i], append([]string{item}, lines[i:]...)...)
	} else {
		if len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) != "" {
			lines = append(lines, "")
		}
		lines = append(lines, "mcp_servers:", item)
	}
	return writeLines(path, lines)
}

// RemoveMCPServer deletes the named server from gif.yaml. It reports whether
// anything was removed.
func RemoveMCPServer(root, name string) (bool, error) {
	path := Path(root)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	lines := splitLines(string(data))
	out := removeMCPLine(lines, strings.TrimSpace(name))
	if len(out) == len(lines) {
		return false, nil
	}
	return true, writeLines(path, out)
}

func splitLines(s string) []string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func writeLines(path string, lines []string) error {
	return os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
}

// mcpBlockEnd returns the index just after the last item of the mcp_servers
// block (where a new item belongs), or -1 when there is no block.
func mcpBlockEnd(lines []string) int {
	start := -1
	for i, ln := range lines {
		if strings.HasPrefix(ln, "mcp_servers:") {
			start = i
			break
		}
	}
	if start < 0 {
		return -1
	}
	end := start + 1
	for i := start + 1; i < len(lines); i++ {
		t := strings.TrimSpace(lines[i])
		if strings.HasPrefix(t, "- ") && strings.HasPrefix(lines[i], " ") {
			end = i + 1
			continue
		}
		if t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		break
	}
	return end
}

// removeMCPLine drops the "- name: ..." item of the mcp_servers block.
func removeMCPLine(lines []string, name string) []string {
	start := -1
	for i, ln := range lines {
		if strings.HasPrefix(ln, "mcp_servers:") {
			start = i
			break
		}
	}
	if start < 0 {
		return lines
	}
	var out []string
	out = append(out, lines[:start+1]...)
	inBlock := true
	for i := start + 1; i < len(lines); i++ {
		ln := lines[i]
		t := strings.TrimSpace(ln)
		if inBlock && strings.HasPrefix(t, "- ") && strings.HasPrefix(ln, " ") {
			key, _, _ := strings.Cut(strings.TrimPrefix(t, "- "), ":")
			if strings.TrimSpace(key) == name {
				continue
			}
		} else if t != "" && !strings.HasPrefix(t, "#") {
			inBlock = false
		}
		out = append(out, ln)
	}
	return out
}
