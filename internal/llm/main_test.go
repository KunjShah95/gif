package llm

import (
	"os"
	"testing"
)

// TestMain points the user-config dir at a temp dir so a developer's real
// auth.json or models.dev cache can never change what the tests observe.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "gif-llm-test-")
	if err != nil {
		panic(err)
	}
	os.Setenv("GIF_CONFIG_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}
