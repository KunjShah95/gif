package main

import (
	"flag"
	"fmt"
	"strings"

	"github.com/KunjShah95/gif/internal/config"
)

// cmdMCP manages the external MCP servers in <workspace>/gif.yaml:
//
//	gif mcp list
//	gif mcp add NAME COMMAND-OR-URL...
//	gif mcp remove NAME
func cmdMCP(args []string) error {
	fs := flag.NewFlagSet("mcp", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	_ = fs.Parse(args)
	rest := fs.Args()
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	sub := "list"
	if len(rest) > 0 {
		sub, rest = rest[0], rest[1:]
	}
	switch sub {
	case "list", "ls":
		cfg, err := config.Load(root)
		if err != nil {
			return err
		}
		if len(cfg.MCPServers) == 0 {
			fmt.Println("no MCP servers configured (add one: gif mcp add NAME COMMAND-OR-URL)")
			return nil
		}
		for _, s := range cfg.MCPServers {
			fmt.Printf("%-16s %s\n", s.Name, describeMCP(s))
		}
		return nil
	case "add":
		if len(rest) < 2 {
			return fmt.Errorf("usage: gif mcp add NAME COMMAND-OR-URL...")
		}
		if err := config.AddMCPServer(root, rest[0], strings.Join(rest[1:], " ")); err != nil {
			return err
		}
		fmt.Printf("added MCP server %q to %s (used by the next run)\n", rest[0], config.Path(root))
		return nil
	case "remove", "rm":
		if len(rest) != 1 {
			return fmt.Errorf("usage: gif mcp remove NAME")
		}
		ok, err := config.RemoveMCPServer(root, rest[0])
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("no MCP server named %q in %s", rest[0], config.Path(root))
		}
		fmt.Printf("removed MCP server %q\n", rest[0])
		return nil
	}
	return fmt.Errorf("unknown mcp subcommand %q (list | add | remove)", sub)
}

func describeMCP(s config.MCPServer) string {
	if s.URL != "" {
		return s.URL
	}
	return strings.TrimSpace(s.Command + " " + strings.Join(s.Args, " "))
}
