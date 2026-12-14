package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/KunjShah95/gif/internal/llm"
)

// cmdCatalog manages the optional models.dev model catalog. It is the ONLY
// place gif fetches it: nothing is downloaded in the background.
func cmdCatalog(args []string) error {
	if len(args) == 0 {
		fmt.Println("usage: gif catalog <refresh|info|providers [filter]>")
		fmt.Println("  providers  list catalog providers usable with -provider <id> (after refresh)")
		fmt.Println("  refresh  download the models.dev catalog (limits, tool/vision support, prices) to the local cache")
		fmt.Println("  info     show the cache location, age and size")
		fmt.Println("env: GIF_MODELS_URL overrides the source (mirror / air-gapped)")
		return nil
	}
	switch args[0] {
	case "refresh":
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		st, err := llm.RefreshCatalog(ctx)
		if err != nil {
			return err
		}
		fmt.Printf("catalog updated: %d providers, %d models\n  %s\n", st.Providers, st.Models, st.Path)
		fmt.Println("prices and limits now apply to -max-usd budgets and context sizing")
		return nil
	case "info":
		st := llm.CatalogInfo()
		if st.Fetched.IsZero() {
			fmt.Printf("no catalog cached (using the small built-in one)\n  would be stored at %s\n  fetch it with: gif catalog refresh\n", st.Path)
			return nil
		}
		age := time.Since(st.Fetched).Round(time.Hour)
		fmt.Printf("catalog: %d providers, %d models, fetched %s ago\n  %s\n", st.Providers, st.Models, age, st.Path)
		if age > 30*24*time.Hour {
			fmt.Println("  older than 30 days — consider: gif catalog refresh")
		}
		return nil
	case "providers":
		ps := llm.DevProviders()
		if len(ps) == 0 {
			fmt.Println("no catalog cached: run `gif catalog refresh` first")
			return nil
		}
		filter := ""
		if len(args) > 1 {
			filter = strings.ToLower(args[1])
		}
		n := 0
		for _, p := range ps {
			if filter != "" && !strings.Contains(strings.ToLower(p.Name+" "+p.Label), filter) {
				continue
			}
			env := strings.Join(p.KeyEnvs, ",")
			if env == "" {
				env = "-"
			}
			fmt.Printf("%-24s %-28s %s\n", p.Name, env, p.BaseURL)
			n++
		}
		fmt.Printf("%d OpenAI-compatible providers usable as: gif run -provider <id> (key: env var above, or gif auth login -provider <id>)\n", n)
		return nil
	default:
		return fmt.Errorf("unknown catalog subcommand %q (refresh|info|providers)", args[0])
	}
}
