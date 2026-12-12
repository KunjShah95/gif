// Package config reads the optional per-repository gif.yaml profile.
//
// The file lives in the workspace root and is read at startup. Precedence is
// always: explicit command-line flag > environment variable > gif.yaml >
// built-in default. gif.yaml never holds API keys — only provider/model
// names and a base_url for a local gateway. Keys stay in environment
// variables (see docs/17 and docs/23).
package config

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// FileName is the profile file looked up in the workspace root.
const FileName = "gif.yaml"

// Config is the subset of run settings a repository profile can set.
type Config struct {
	Provider      string
	Model         string
	BaseURL       string
	Checker       string
	MaxTurns      int
	ContextTokens int
	Approve       bool
	SystemAppend  string
	// Websearch selects the opt-in web_search/web_fetch backend
	// (duckduckgo|searxng|brave|tavily|exa); empty/off = local-only.
	Websearch string
	// MCPServers are external MCP tool servers ("plugin slots") started with
	// the agent. Declared as a YAML block list under mcp_servers.
	MCPServers []MCPServer
	// AutoLearn runs the local, model-free half of the improvement loop
	// (sleep consolidation + golden-card mining) after each run.
	AutoLearn bool
}

// MCPServer is one external tool server: either a stdio command (Command +
// Args) or an HTTP endpoint (URL).
type MCPServer struct {
	Name    string
	Command string
	Args    []string
	URL     string
}

// Path returns the profile path for a workspace root.
func Path(root string) string { return filepath.Join(root, FileName) }

// Load reads <root>/gif.yaml. A missing file is not an error: it returns the
// zero Config. Unknown keys are ignored so newer profiles stay readable.
func Load(root string) (Config, error) {
	var cfg Config
	data, err := os.ReadFile(Path(root))
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, nil
		}
		return cfg, err
	}
	return Parse(string(data))
}

// Parse decodes the flat "key: value" YAML subset gif.yaml uses.
func Parse(text string) (Config, error) {
	var cfg Config
	sc := bufio.NewScanner(strings.NewReader(text))
	lineNo := 0
	inMCP := false
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") || line == "---" {
			continue
		}
		if inMCP {
			if strings.HasPrefix(line, "-") {
				item := strings.TrimSpace(strings.TrimPrefix(line, "-"))
				name, rawv, ok := strings.Cut(item, ":")
				if !ok {
					return cfg, fmt.Errorf("%s line %d: mcp_servers item needs \"- name: command|url\"", FileName, lineNo)
				}
				srv, err := parseMCPServer(strings.TrimSpace(name), parseValue(rawv))
				if err != nil {
					return cfg, fmt.Errorf("%s line %d: %w", FileName, lineNo, err)
				}
				cfg.MCPServers = append(cfg.MCPServers, srv)
				continue
			}
			inMCP = false
		}
		key, raw, ok := strings.Cut(line, ":")
		if !ok {
			return cfg, fmt.Errorf("%s line %d: expected \"key: value\", got %q", FileName, lineNo, line)
		}
		key = strings.ToLower(strings.TrimSpace(key))
		val := parseValue(raw)
		var err error
		switch key {
		case "provider":
			cfg.Provider = val
		case "model":
			cfg.Model = val
		case "base_url", "baseurl":
			cfg.BaseURL = val
		case "checker":
			cfg.Checker = val
		case "system_append", "system":
			cfg.SystemAppend = val
		case "websearch", "web_search":
			cfg.Websearch = strings.ToLower(val)
		case "max_turns", "maxturns":
			var n int
			n, err = strconv.Atoi(val)
			cfg.MaxTurns = n
		case "context_tokens", "contexttokens":
			var n int
			n, err = strconv.Atoi(val)
			cfg.ContextTokens = n
		case "approve":
			var b bool
			b, err = strconv.ParseBool(val)
			cfg.Approve = b
		case "auto_learn", "autolearn":
			var b bool
			b, err = strconv.ParseBool(val)
			cfg.AutoLearn = b
		case "mcp_servers":
			if val != "" {
				err = fmt.Errorf("mcp_servers must be a block list (\"- name: command\")")
			} else {
				inMCP = true
			}
		default:
			// Unknown key: ignore (forward compatible).
		}
		if err != nil {
			return cfg, fmt.Errorf("%s line %d: %s: %w", FileName, lineNo, key, err)
		}
	}
	return cfg, sc.Err()
}

// parseValue trims whitespace and an inline comment, then unquotes.
func parseValue(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if s[0] == '"' || s[0] == '\'' {
		quote := s[0]
		end := -1
		for i := 1; i < len(s); i++ {
			if s[i] == quote && s[i-1] != '\\' {
				end = i
				break
			}
		}
		if end > 0 {
			body := s[1:end]
			if quote == '"' {
				if un, err := strconv.Unquote(s[:end+1]); err == nil {
					return un
				}
			}
			return body
		}
	}
	if i := strings.Index(s, " #"); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

// parseMCPServer reads "- name: <http(s) URL | command args...>".
func parseMCPServer(name, val string) (MCPServer, error) {
	if name == "" {
		return MCPServer{}, fmt.Errorf("mcp_servers item needs a name")
	}
	if val == "" {
		return MCPServer{}, fmt.Errorf("mcp_servers %q needs a command or URL", name)
	}
	if strings.HasPrefix(val, "http://") || strings.HasPrefix(val, "https://") {
		return MCPServer{Name: name, URL: val}, nil
	}
	fields := splitCommand(val)
	if len(fields) == 0 {
		return MCPServer{}, fmt.Errorf("mcp_servers %q has an empty command", name)
	}
	return MCPServer{Name: name, Command: fields[0], Args: fields[1:]}, nil
}

// splitCommand splits a command line on whitespace, honouring single/double
// quotes. Backslashes are preserved (Windows paths).
func splitCommand(s string) []string {
	var out []string
	var cur strings.Builder
	var quote byte
	flush := func() {
		if cur.Len() > 0 {
			out = append(out, cur.String())
			cur.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote = c
		case c == ' ' || c == '\t':
			flush()
		default:
			cur.WriteByte(c)
		}
	}
	flush()
	return out
}
