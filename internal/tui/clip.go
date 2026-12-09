package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// IsImageFile reports whether s (trimmed, unquoted) is an existing image file.
func IsImageFile(s string) bool {
	return ImagePathOf(s) != ""
}

// ImagePathOf returns the cleaned path if s names an existing image file.
func ImagePathOf(s string) string {
	if strings.HasPrefix(strings.TrimSpace(s), "file://") || strings.HasPrefix(strings.TrimSpace(s), "data:image/") {
		return ImageFromText(s)
	}
	return plainImagePath(s)
}

// plainImagePath is ImagePathOf for a literal filesystem path.
func plainImagePath(s string) string {
	p := strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"'`))
	p = strings.ReplaceAll(p, `\ `, " ")
	if p == "" || strings.ContainsAny(p, "\n\r") {
		return ""
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
	default:
		return ""
	}
	info, err := os.Stat(p)
	if err != nil || info.IsDir() {
		return ""
	}
	return p
}

// ClipboardText reads clipboard text with the platform tool (no cgo):
// Windows PowerShell Get-Clipboard, macOS pbpaste, Linux wl-paste/xclip/xsel.
// Used for Ctrl+V image-path attach: copy an image file in your file
// manager is OS-specific, but copying a *path* works everywhere.
func ClipboardText() (string, error) {
	run := func(name string, args ...string) (string, error) {
		out, err := exec.Command(name, args...).Output()
		return string(out), err
	}
	switch runtime.GOOS {
	case "windows":
		return run("powershell", "-NoProfile", "-Command", "Get-Clipboard -Raw")
	case "darwin":
		return run("pbpaste")
	default:
		if s, err := run("wl-paste", "--no-newline"); err == nil {
			return s, nil
		}
		if s, err := run("xclip", "-selection", "clipboard", "-o"); err == nil {
			return s, nil
		}
		return run("xsel", "--clipboard", "--output")
	}
}

// CopyToClipboard writes text to the OS clipboard (UTF-8 safe on Windows
// via PowerShell reading stdin; pbcopy on macOS; wl-copy/xclip on Linux).
func CopyToClipboard(text string) error {
	run := func(name string, args ...string) error {
		cmd := exec.Command(name, args...)
		cmd.Stdin = strings.NewReader(text)
		return cmd.Run()
	}
	switch runtime.GOOS {
	case "windows":
		return run("powershell", "-NoProfile", "-Command",
			"[Console]::InputEncoding=[Text.Encoding]::UTF8; Set-Clipboard -Value ([Console]::In.ReadToEnd())")
	case "darwin":
		return run("pbcopy")
	default:
		if err := run("wl-copy"); err == nil {
			return nil
		}
		if err := run("xclip", "-selection", "clipboard"); err == nil {
			return nil
		}
		return run("xsel", "--clipboard", "--input")
	}
}
