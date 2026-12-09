package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/pack"
	"github.com/KunjShah95/gif/internal/store"
)

// packageMCP returns MCP servers contributed by installed packages: user
// scope always, workspace scope only when the workspace is trusted (they
// spawn processes).
func packageMCP(root, home string, trusted bool) []config.MCPServer {
	var out []config.MCPServer
	conv := func(ss []pack.MCPServer) {
		for _, s := range ss {
			out = append(out, config.MCPServer{Name: s.Name, Command: s.Command, Args: s.Args, URL: s.URL})
		}
	}
	if home != "" {
		conv(pack.Resolve(home).MCPServers)
	}
	if trusted {
		conv(pack.Resolve(root).MCPServers)
	}
	return out
}

type catalogEntry struct {
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Source      string `json:"source"` // directory, or https git URL
}

func loadCatalog(loc string) ([]catalogEntry, error) {
	var data []byte
	var err error
	if strings.HasPrefix(loc, "https://") {
		c := &http.Client{Timeout: 20 * time.Second}
		resp, gerr := c.Get(loc)
		if gerr != nil {
			return nil, gerr
		}
		defer resp.Body.Close()
		data, err = io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	} else {
		data, err = os.ReadFile(loc)
	}
	if err != nil {
		return nil, err
	}
	var out []catalogEntry
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("catalog %s: %w", loc, err)
	}
	return out, nil
}

// cmdPackage: validate | install | list | remove | cost | catalog.
func cmdPackage(args []string) error {
	fs := flag.NewFlagSet("package", flag.ExitOnError)
	ws := fs.String("workspace", ".", "workspace root")
	user := fs.Bool("user", false, "user scope (~/.gif) instead of the workspace")
	catalog := fs.String("catalog", "", "catalog index (JSON file or https URL) for `catalog` / `install NAME`")
	delta := fs.Float64("delta", 800, "assumed tokens saved per use, for the break-even report")
	_ = fs.Parse(args)
	rest := fs.Args()
	if len(rest) == 0 {
		return fmt.Errorf("usage: gif package validate DIR | install DIR|NAME | list | remove NAME | cost | catalog  [-user] [-catalog FILE|URL]")
	}
	root, err := absRoot(*ws)
	if err != nil {
		return err
	}
	base, scope := root, "workspace"
	if *user {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return herr
		}
		base, scope = home, "user"
	}
	switch rest[0] {
	case "validate":
		if len(rest) < 2 {
			return fmt.Errorf("usage: gif package validate DIR")
		}
		m, errs := pack.LoadManifest(rest[1])
		if len(errs) > 0 {
			for _, e := range errs {
				fmt.Println("  ✗", e)
			}
			return fmt.Errorf("%d problem(s)", len(errs))
		}
		fmt.Printf("ok: %s %s (%d skills, %d commands, %d mcp servers)\n", m.Name, m.Version, len(m.Skills), len(m.Commands), len(m.MCPServers))
	case "install":
		if len(rest) < 2 {
			return fmt.Errorf("usage: gif package install DIR|NAME")
		}
		src := rest[1]
		cleanup := func() {}
		if _, serr := os.Stat(src); serr != nil && *catalog != "" {
			entries, cerr := loadCatalog(*catalog)
			if cerr != nil {
				return cerr
			}
			found := false
			for _, e := range entries {
				if e.Name == src {
					src, found = e.Source, true
					break
				}
			}
			if !found {
				return fmt.Errorf("%q is not in the catalog", src)
			}
		}
		if strings.HasPrefix(src, "https://") {
			tmp, terr := os.MkdirTemp("", "gif-pkg-*")
			if terr != nil {
				return terr
			}
			cleanup = func() { _ = os.RemoveAll(tmp) }
			// Clone into a fresh dir; nothing from the package is executed.
			if out, cerr := exec.Command("git", "clone", "--depth", "1", src, tmp).CombinedOutput(); cerr != nil {
				cleanup()
				return fmt.Errorf("git clone %s: %v: %s", src, cerr, strings.TrimSpace(string(out)))
			}
			_ = os.RemoveAll(filepath.Join(tmp, ".git"))
			src = tmp
		}
		defer cleanup()
		rec, ierr := pack.Install(src, base, scope)
		if ierr != nil {
			return ierr
		}
		fmt.Printf("installed %s %s (%s scope): %d skills, %d commands, hooks=%v, %d mcp servers\n",
			rec.Name, rec.Version, scope, len(rec.SkillNames), len(rec.Commands), rec.Hooks != "", len(rec.MCPServers))
		if scope == "workspace" && (rec.Hooks != "" || len(rec.MCPServers) > 0) {
			fmt.Println("note: workspace hooks and MCP servers run commands, so they only activate with -trust-config")
		}
	case "list", "ls":
		ps := pack.List(base)
		if len(ps) == 0 {
			fmt.Println("no packages installed (" + scope + " scope)")
		}
		for _, p := range ps {
			fmt.Printf("%-20s %-8s %s\n", p.Name, p.Version, p.Description)
		}
	case "remove", "rm", "uninstall":
		if len(rest) < 2 {
			return fmt.Errorf("usage: gif package remove NAME")
		}
		if err := pack.Remove(base, rest[1]); err != nil {
			return err
		}
		fmt.Println("removed", rest[1])
	case "cost":
		turns := 0
		if st, serr := store.Open(root); serr == nil {
			if runs, _ := st.ListRuns(); runs != nil {
				for _, r := range runs {
					turns += r.Turns
				}
			}
		}
		fmt.Println(pack.RenderCost(pack.Cost(base), turns, *delta))
	case "catalog", "search":
		if *catalog == "" {
			return fmt.Errorf("-catalog FILE|URL is required")
		}
		entries, err := loadCatalog(*catalog)
		if err != nil {
			return err
		}
		q := ""
		if len(rest) > 1 {
			q = strings.ToLower(strings.Join(rest[1:], " "))
		}
		for _, e := range entries {
			if q == "" || strings.Contains(strings.ToLower(e.Name+" "+e.Description), q) {
				fmt.Printf("%-20s %-8s %s\n", e.Name, e.Version, e.Description)
			}
		}
	default:
		return fmt.Errorf("unknown package command %q", rest[0])
	}
	return nil
}
