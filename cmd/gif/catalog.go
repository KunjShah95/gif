package main

import (
	"context"
	"fmt"
	"time"

	"github.com/KunjShah95/gif/internal/llm"
)

// cmdCatalog manages the optional models.dev model catalog. It is the ONLY
// place gif fetches it: nothing is downloaded in the background.
func cmdCatalog(args []string) error {
	if len(args) == 0 {
		fmt.Println("usage: gif catalog <refresh|info>")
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
	default:
		return fmt.Errorf("unknown catalog subcommand %q (refresh|info)", args[0])
	}
}
