package tui

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// PasteRoot is the workspace whose .gif/pastes directory receives pasted
// images (set from main); empty falls back to the OS temp dir.
var PasteRoot string

// clipRun runs an external clipboard tool; swapped out in tests.
var clipRun = func(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).Output()
}

var errNoClipImage = fmt.Errorf("no image on the clipboard")

func hasImageType(list string) string {
	for _, t := range []string{"image/png", "image/jpeg", "image/webp", "image/gif"} {
		if strings.Contains(list, t) {
			return t
		}
	}
	return ""
}

// ClipboardImage returns the raw bytes of an image on the OS clipboard
// (screenshots, "copy image" in a browser, …) without cgo:
// Linux wl-paste/xclip, macOS pngpaste or osascript, Windows PowerShell.
func ClipboardImage() ([]byte, error) {
	switch runtime.GOOS {
	case "darwin":
		if out, err := clipRun("pngpaste", "-"); err == nil && len(out) > 0 {
			return out, nil
		}
		out, err := clipRun("osascript", "-e", "the clipboard as «class PNGf»")
		if err != nil {
			return nil, errNoClipImage
		}
		return parseOsascriptData(string(out))
	case "windows":
		const ps = `Add-Type -AssemblyName System.Windows.Forms; Add-Type -AssemblyName System.Drawing; ` +
			`$i=[System.Windows.Forms.Clipboard]::GetImage(); if($i){$m=New-Object System.IO.MemoryStream; ` +
			`$i.Save($m,[System.Drawing.Imaging.ImageFormat]::Png); [Convert]::ToBase64String($m.ToArray())}`
		out, err := clipRun("powershell", "-NoProfile", "-STA", "-Command", ps)
		if err != nil || strings.TrimSpace(string(out)) == "" {
			return nil, errNoClipImage
		}
		return base64.StdEncoding.DecodeString(strings.TrimSpace(string(out)))
	default:
		if types, err := clipRun("wl-paste", "--list-types"); err == nil {
			if t := hasImageType(string(types)); t != "" {
				if out, err := clipRun("wl-paste", "--type", t); err == nil && len(out) > 0 {
					return out, nil
				}
			}
		}
		if types, err := clipRun("xclip", "-selection", "clipboard", "-t", "TARGETS", "-o"); err == nil {
			if t := hasImageType(string(types)); t != "" {
				if out, err := clipRun("xclip", "-selection", "clipboard", "-t", t, "-o"); err == nil && len(out) > 0 {
					return out, nil
				}
			}
		}
		return nil, errNoClipImage
	}
}

var osascriptRE = regexp.MustCompile(`(?s)«data \w{4}([0-9A-Fa-f]+)»`)

// parseOsascriptData decodes osascript's "«data PNGf89504E47…»" hex form.
func parseOsascriptData(s string) ([]byte, error) {
	m := osascriptRE.FindStringSubmatch(s)
	if m == nil {
		return nil, errNoClipImage
	}
	return hex.DecodeString(m[1])
}

func pasteDir() string {
	if PasteRoot != "" {
		return filepath.Join(PasteRoot, ".gif", "pastes")
	}
	return filepath.Join(os.TempDir(), "gif-pastes")
}

// SavePaste writes image bytes to the paste directory with a real extension
// (type sniffed from the bytes) and returns the path.
func SavePaste(data []byte) (string, error) {
	var ext string
	switch http.DetectContentType(data) {
	case "image/png":
		ext = ".png"
	case "image/jpeg":
		ext = ".jpg"
	case "image/gif":
		ext = ".gif"
	case "image/webp":
		ext = ".webp"
	default:
		return "", fmt.Errorf("clipboard data is not a supported image")
	}
	dir := pasteDir()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, "paste-"+time.Now().Format("20060102-150405.000")+ext)
	return p, os.WriteFile(p, data, 0o644)
}

var dataURIRE = regexp.MustCompile(`^data:image/(?:png|jpe?g|gif|webp);base64,([A-Za-z0-9+/=\s]+)$`)

// ImageFromText resolves pasted text into an image file: an existing path,
// a file:// URI (terminal drag-and-drop), or a data:image/…;base64 URI
// (saved into the paste directory). Returns "" when s is not an image.
func ImageFromText(s string) string {
	t := strings.TrimSpace(strings.Trim(strings.TrimSpace(s), `"'`))
	if m := dataURIRE.FindStringSubmatch(t); m != nil {
		data, err := base64.StdEncoding.DecodeString(strings.Join(strings.Fields(m[1]), ""))
		if err != nil {
			return ""
		}
		p, err := SavePaste(data)
		if err != nil {
			return ""
		}
		return p
	}
	if strings.HasPrefix(t, "file://") {
		if u, err := url.Parse(t); err == nil {
			p := u.Path
			if runtime.GOOS == "windows" {
				p = strings.TrimPrefix(p, "/")
			}
			t = p
		}
	}
	// Terminals escape spaces when dropping files.
	t = strings.ReplaceAll(t, `\ `, " ")
	return plainImagePath(t)
}

// pasteCmd is what Ctrl+V / /paste run: an image on the clipboard wins
// (saved to disk); otherwise the clipboard text is returned.
func pasteCmd() tea.Cmd {
	return func() tea.Msg {
		if data, err := ClipboardImage(); err == nil && len(data) > 0 {
			p, serr := SavePaste(data)
			return clipboardMsg{image: p, err: serr}
		}
		s, err := ClipboardText()
		return clipboardMsg{text: s, err: err}
	}
}

// ClipboardImagePath saves the clipboard image and returns its path (used by
// the /paste slash command).
func ClipboardImagePath() (string, error) {
	data, err := ClipboardImage()
	if err != nil {
		return "", err
	}
	return SavePaste(data)
}
