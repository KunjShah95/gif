package config

import (
	"os"
	"testing"
)

func TestAuthStoreRoundtrip(t *testing.T) {
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	if err := SaveAuthKey("deepseek", "sk-test-value"); err != nil {
		t.Fatal(err)
	}
	if got := AuthKey("deepseek"); got != "sk-test-value" {
		t.Fatalf("AuthKey=%q", got)
	}
	if got := AuthProviders(); len(got) != 1 || got[0] != "deepseek" {
		t.Fatalf("AuthProviders=%v", got)
	}
	deleted, err := DeleteAuthKey("deepseek")
	if err != nil || !deleted {
		t.Fatalf("delete: %v err=%v", deleted, err)
	}
	if got := AuthKey("deepseek"); got != "" {
		t.Fatalf("after delete AuthKey=%q", got)
	}
}

func TestCorruptStoreNotOverwritten(t *testing.T) {
	t.Setenv("GIF_CONFIG_DIR", t.TempDir())
	if err := SaveAuthKey("a", "k1"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(AuthPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveAuthKey("b", "k2"); err == nil {
		t.Fatal("expected error on corrupt store")
	}
	data, _ := os.ReadFile(AuthPath())
	if string(data) != "{not json" {
		t.Fatalf("corrupt file overwritten: %q", data)
	}
	if AuthStoreError() == nil {
		t.Fatal("AuthStoreError should report corruption")
	}
}

func TestCleanKey(t *testing.T) {
	for in, want := range map[string]string{
		"  sk-1\n": "sk-1", "\"sk-2\"": "sk-2", "Bearer sk-3": "sk-3", "'bearer  sk-4'": "sk-4",
		string(rune(0xFEFF)) + "sk-5": "sk-5", string(rune(0xFEFF)) + "Bearer sk-6\r\n": "sk-6", "sk" + string(rune(0x200B)) + "-7": "sk-7",
	} {
		if got := CleanKey(in); got != want {
			t.Errorf("CleanKey(%q)=%q want %q", in, got, want)
		}
	}
}
