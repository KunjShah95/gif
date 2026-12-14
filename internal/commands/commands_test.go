package commands

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	name, args, ok := Parse("  /Model llama3.1 ")
	if !ok || name != "model" || args != "llama3.1" {
		t.Fatalf("got %q %q %v", name, args, ok)
	}
	if _, _, ok := Parse("hello"); ok {
		t.Fatal("plain text must not parse as command")
	}
}

func TestExecuteModelProviderStatus(t *testing.T) {
	st := &State{Provider: "openai"}
	res, err := Execute(context.Background(), st, Callbacks{}, "/provider deepseek")
	if err != nil || st.Provider != "deepseek" || !strings.Contains(res.Output, "deepseek") {
		t.Fatalf("provider: %+v err=%v state=%+v", res, err, st)
	}
	res, _ = Execute(context.Background(), st, Callbacks{}, "/model deepseek-chat")
	if st.Model != "deepseek-chat" {
		t.Fatalf("model not set: %+v", res)
	}
	res, _ = Execute(context.Background(), st, Callbacks{}, "/status")
	if !strings.Contains(res.Output, "deepseek-chat") {
		t.Fatalf("status: %s", res.Output)
	}
	res, _ = Execute(context.Background(), st, Callbacks{}, "/bogus")
	if !strings.Contains(res.Output, "unknown command") {
		t.Fatalf("unknown: %s", res.Output)
	}
	res, _ = Execute(context.Background(), st, Callbacks{}, "/exit")
	if !res.Quit {
		t.Fatal("/exit must quit")
	}
}

func TestAttachAndRun(t *testing.T) {
	dir := t.TempDir()
	img := filepath.Join(dir, "shot.png")
	_ = os.WriteFile(img, []byte("x"), 0o644)
	st := &State{}
	res, _ := Execute(context.Background(), st, Callbacks{}, "/attach "+img)
	if len(st.Images) != 1 || !strings.Contains(res.Output, "attached") {
		t.Fatalf("attach: %+v state=%+v", res, st)
	}
	res, _ = Execute(context.Background(), st, Callbacks{}, "/run fix the bug")
	if res.Action != "run" || st.Task != "fix the bug" {
		t.Fatalf("run: %+v state=%+v", res, st)
	}
}

func TestPasteImagesUnimage(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.png"), filepath.Join(dir, "b.png")
	_ = os.WriteFile(a, []byte("x"), 0o644)
	_ = os.WriteFile(b, []byte("y"), 0o644)
	st := &State{}
	cb := Callbacks{Paste: func() (string, error) { return a, nil }}
	if r, _ := Execute(context.Background(), st, cb, "/paste"); !strings.Contains(r.Output, "pasted") || len(st.Images) != 1 {
		t.Fatalf("%q %v", r.Output, st.Images)
	}
	st.Images = append(st.Images, b)
	if r, _ := Execute(context.Background(), st, Callbacks{}, "/images"); !strings.Contains(r.Output, "1.") || !strings.Contains(r.Output, "2.") {
		t.Fatalf("%q", r.Output)
	}
	if _, _ = Execute(context.Background(), st, Callbacks{}, "/unimage 1"); len(st.Images) != 1 || st.Images[0] != b {
		t.Fatalf("unimage 1: %v", st.Images)
	}
	if r, _ := Execute(context.Background(), st, Callbacks{}, "/unimage 9"); !strings.Contains(r.Output, "usage") {
		t.Fatalf("%q", r.Output)
	}
	_, _ = Execute(context.Background(), st, Callbacks{}, "/unimage all")
	if len(st.Images) != 0 {
		t.Fatal("all not removed")
	}
	if r, _ := Execute(context.Background(), &State{}, Callbacks{}, "/paste"); !strings.Contains(r.Output, "TUI") {
		t.Fatalf("paste without TUI: %q", r.Output)
	}
}

func TestModeCommand(t *testing.T) {
	st := &State{}
	res, _ := Execute(context.Background(), st, Callbacks{}, "/mode")
	if !strings.Contains(res.Output, "agent mode: build") || !strings.Contains(res.Output, "readonly") {
		t.Fatalf("default /mode: %q", res.Output)
	}
	res, _ = Execute(context.Background(), st, Callbacks{}, "/mode readonly")
	if st.Mode != "readonly" || !strings.Contains(res.Output, "agent mode set: readonly") {
		t.Fatalf("/mode readonly: %q state=%+v", res.Output, st)
	}
	res, _ = Execute(context.Background(), st, Callbacks{}, "/mode bogus")
	if !strings.Contains(res.Output, "unknown mode") || st.Mode != "readonly" {
		t.Fatalf("/mode bogus must not change state: %q state=%+v", res.Output, st)
	}
	res, _ = Execute(context.Background(), st, Callbacks{}, "/status")
	if !strings.Contains(res.Output, "mode=readonly") {
		t.Fatalf("/status should show mode: %q", res.Output)
	}
}

func TestUpdateCommand(t *testing.T) {
	st := &State{}
	if r, _ := Execute(context.Background(), st, Callbacks{}, "/update"); !strings.Contains(r.Output, "not available") {
		t.Fatalf("no callback: %q", r.Output)
	}
	cb := Callbacks{Update: func() (string, error) { return "updated to gif 0.13.0", nil }}
	if r, _ := Execute(context.Background(), st, cb, "/update"); r.Output != "updated to gif 0.13.0" {
		t.Fatalf("update: %q", r.Output)
	}
	cb.Update = func() (string, error) { return "", errors.New("network down") }
	if r, _ := Execute(context.Background(), st, cb, "/update"); !strings.Contains(r.Output, "network down") {
		t.Fatalf("update error: %q", r.Output)
	}
}
