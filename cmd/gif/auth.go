package main

import (
	"bufio"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/charmbracelet/x/term"

	"github.com/KunjShah95/gif/internal/config"
	"github.com/KunjShah95/gif/internal/llm"
)

// cmdAuth manages stored API keys (auth.json in the GIF config dir).
// Keys are never printed back; env vars still take precedence over the store.
func cmdAuth(args []string) error {
	if len(args) == 0 {
		fmt.Println("usage: gif auth <login|list|logout> [-provider NAME]")
		fmt.Println("  login    prompt for (or take) a key and store it (0600)")
		fmt.Println("  list     show which providers have a key (source only)")
		fmt.Println("  logout   remove the stored key for a provider")
		return nil
	}
	switch args[0] {
	case "login":
		fs := flag.NewFlagSet("auth login", flag.ExitOnError)
		provider := fs.String("provider", "", "provider name (default GIF_PROVIDER/openai)")
		apiKey := fs.String("api-key", "", "key value (prefer the prompt; scripts may pass -key-env)")
		keyEnv := fs.String("key-env", "", "name of env var holding the key")
		_ = fs.Parse(args[1:])
		p, ok := llm.Lookup(providerName(*provider))
		if !ok {
			return fmt.Errorf("unknown provider %q (try: gif providers)", *provider)
		}
		key := *apiKey
		if key != "" {
			fmt.Fprintln(os.Stderr, "warning: -api-key leaks the key into shell history and the process list; prefer the prompt or -key-env")
		}
		if key == "" && *keyEnv != "" {
			key = os.Getenv(*keyEnv)
		}
		if key == "" {
			k, err := promptAPIKey(p.Label)
			if err != nil {
				return err
			}
			key = k
		}
		key = config.CleanKey(key)
		if key == "" {
			return fmt.Errorf("empty API key — nothing stored")
		}
		if strings.ContainsAny(key, " \t\r\n") {
			return fmt.Errorf("API key contains whitespace — paste only the key value")
		}
		if err := config.SaveAuthKey(p.Name, key); err != nil {
			return err
		}
		fmt.Printf("saved key for %s in %s (value hidden)\n", p.Name, config.AuthPath())
		return nil
	case "list":
		if err := config.AuthStoreError(); err != nil {
			fmt.Fprintln(os.Stderr, "warning:", err)
		}
		found := false
		for _, p := range llm.AllProviders() {
			if src := llm.KeySource(p); src != "" {
				fmt.Printf("%-12s via %s\n", p.Name, src)
				found = true
			}
		}
		if !found {
			fmt.Println("no provider keys configured — set an env var or: gif auth login -provider <name>")
		}
		return nil
	case "logout":
		fs := flag.NewFlagSet("auth logout", flag.ExitOnError)
		provider := fs.String("provider", "", "provider name")
		_ = fs.Parse(args[1:])
		p, ok := llm.Lookup(providerName(*provider))
		if !ok {
			return fmt.Errorf("unknown provider %q", *provider)
		}
		deleted, err := config.DeleteAuthKey(p.Name)
		if err != nil {
			return err
		}
		if deleted {
			fmt.Printf("removed stored key for %s (env vars, if any, are unaffected)\n", p.Name)
		} else {
			fmt.Printf("no stored key for %s\n", p.Name)
		}
		return nil
	default:
		return fmt.Errorf("unknown auth subcommand %q (login|list|logout)", args[0])
	}
}

func promptAPIKey(label string) (string, error) {
	fmt.Fprintf(os.Stderr, "API key for %s (input hidden): ", label)
	fi, _ := os.Stdin.Stat()
	if fi != nil && (fi.Mode()&os.ModeCharDevice) != 0 {
		b, err := term.ReadPassword(os.Stdin.Fd())
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	line, err := bufio.NewReader(os.Stdin).ReadString('\n')
	if err == io.EOF && strings.TrimSpace(line) != "" {
		err = nil
	}
	return strings.TrimSpace(line), err
}
