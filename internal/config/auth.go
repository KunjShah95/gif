package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"
)

// Auth store: API keys saved by `gif auth login` (or the TUI /connect), kept
// OUT of the workspace (user config dir, mode 0600 where the OS supports it).
// Provider-specific env vars take precedence over the store; see
// llm.KeySource for the full order.

// Dir returns the GIF user-config directory (GIF_CONFIG_DIR override, else
// <UserConfigDir>/gif). Tests point GIF_CONFIG_DIR at a temp dir.
func Dir() string {
	if v := os.Getenv("GIF_CONFIG_DIR"); v != "" {
		return v
	}
	d, err := os.UserConfigDir()
	if err != nil || d == "" {
		home, _ := os.UserHomeDir()
		return filepath.Join(home, ".config", "gif")
	}
	return filepath.Join(d, "gif")
}

// AuthPath is the auth.json file location.
func AuthPath() string { return filepath.Join(Dir(), "auth.json") }

// loadAuthStrict reads the store. A missing file is an empty store; an
// unreadable or corrupt file is an error so callers never overwrite it.
func loadAuthStrict() (map[string]string, error) {
	data, err := os.ReadFile(AuthPath())
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("read %s: %w", AuthPath(), err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return map[string]string{}, nil
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil || m == nil {
		return nil, fmt.Errorf("%s is not valid JSON (fix or delete it; existing keys were NOT overwritten)", AuthPath())
	}
	return m, nil
}

// LoadAuth reads the whole auth store (missing or corrupt file = empty;
// writers use loadAuthStrict so corruption is never silently overwritten).
func LoadAuth() map[string]string {
	m, err := loadAuthStrict()
	if err != nil {
		return map[string]string{}
	}
	return m
}

// AuthStoreError reports why the store can't be read (nil when fine).
func AuthStoreError() error {
	_, err := loadAuthStrict()
	return err
}

// writeAuth replaces auth.json atomically (temp file + rename).
func writeAuth(m map[string]string) error {
	if err := os.MkdirAll(Dir(), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(Dir(), "auth-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	_ = tmp.Chmod(0o600)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	restrictPath(name) // Windows ACL; no-op elsewhere (0600 already applied)
	if err := os.Rename(name, AuthPath()); err != nil {
		os.Remove(name)
		return err
	}
	return nil
}

// CleanKey trims whitespace, surrounding quotes and a pasted "Bearer " prefix.
func CleanKey(k string) string {
	// Drop BOM (PowerShell pipes and some editors prepend U+FEFF), zero-width
	// characters and control characters that sneak in with pasted keys.
	k = strings.Map(func(r rune) rune {
		if r == 0xFEFF || (r >= 0x200B && r <= 0x200D) || r == 0x2060 || unicode.IsControl(r) {
			return -1
		}
		return r
	}, k)
	k = strings.TrimSpace(k)
	k = strings.Trim(k, "\"'`")
	k = strings.TrimSpace(k)
	if len(k) > 7 && strings.EqualFold(k[:7], "bearer ") {
		k = strings.TrimSpace(k[7:])
	}
	return k
}

// AuthKey returns the stored key for a canonical provider name, or "".
func AuthKey(provider string) string { return CleanKey(LoadAuth()[provider]) }

// AuthProviders lists providers with a stored key (sorted).
func AuthProviders() []string {
	m := LoadAuth()
	var out []string
	for k, v := range m {
		if v != "" {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

var authMu sync.Mutex

// SaveAuthKey stores (or replaces) a provider key. It refuses to touch a
// corrupt store so other keys are never lost.
func SaveAuthKey(provider, key string) error {
	authMu.Lock()
	defer authMu.Unlock()
	m, err := loadAuthStrict()
	if err != nil {
		return err
	}
	m[provider] = CleanKey(key)
	return writeAuth(m)
}

// DeleteAuthKey removes a provider key; reports whether one existed.
func DeleteAuthKey(provider string) (bool, error) {
	authMu.Lock()
	defer authMu.Unlock()
	m, err := loadAuthStrict()
	if err != nil {
		return false, err
	}
	if _, ok := m[provider]; !ok {
		return false, nil
	}
	delete(m, provider)
	if err := writeAuth(m); err != nil {
		return false, err
	}
	return true, nil
}
