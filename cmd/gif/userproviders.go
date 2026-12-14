package main

import (
	"fmt"
	"os"

	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/llm"
)

// registerUserProviders loads custom providers from the user-level gif.yaml
// (<config dir>/gif.yaml). That file is outside every workspace, so only the
// user can write it and it is trusted without -trust-config. Problems are
// warnings: a bad entry never stops gif from starting.
func registerUserProviders() {
	cfg, err := config.LoadUser()
	if err != nil {
		fmt.Fprintf(os.Stderr, "warning: %s: %v\n", config.UserFile(), err)
		return
	}
	for _, e := range llm.RegisterDefs(cfg.Providers) {
		fmt.Fprintf(os.Stderr, "warning: %s providers: %v\n", config.UserFile(), e)
	}
}
