package tui

import "github.com/charmbracelet/lipgloss"

// Theme tokens. OpenTUI has no global theme object — every renderable takes
// its own colors — so GIF centralises the values here and passes them to each
// component. Diff and Select colors use OpenTUI's documented defaults.
// palette holds every color token the TUI renders with.
type palette struct {
	Text, Muted, Faint           lipgloss.Color
	Border, BorderFocus          lipgloss.Color
	Accent, Accent2              lipgloss.Color
	Success, Warn, Error, Info   lipgloss.Color
	SelBg, SelFg                 lipgloss.Color
	BarBg, BarFg                 lipgloss.Color
	AddBg, DelBg                 lipgloss.Color
	AddSign, DelSign, Hunk, Gutr lipgloss.Color
}

// theme is the active palette. Switch it with SetTheme, never by hand, so the
// cached styles below are rebuilt.
var theme = themes["gif"]

// themeOrder is the order shown in the theme picker.
var themeOrder = []string{"gif", "tokyonight", "nord", "dracula", "gruvbox", "catppuccin", "solarized"}

// themes are small original palettes in the spirit of well-known editor
// schemes; the names follow common editor-theme names.
var themes = map[string]palette{
	"gif": {
		Text: "#E6E6E6", Muted: "#8A8F98", Faint: "#5A5F68",
		Border: "#4C566A", BorderFocus: "#FAB283", Accent: "#FAB283", Accent2: "#5C9CF5",
		Success: "#22C55E", Warn: "#F5A742", Error: "#EF4444", Info: "#56B6C2",
		SelBg: "#334455", SelFg: "#FAB283", BarBg: "#1E222A", BarFg: "#C8CCD4",
		AddBg: "#1A4D1A", DelBg: "#4D1A1A", AddSign: "#22C55E", DelSign: "#EF4444",
		Hunk: "#5C9CF5", Gutr: "#888888",
	},
	"tokyonight": {
		Text: "#C0CAF5", Muted: "#7982B4", Faint: "#565F89",
		Border: "#3B4261", BorderFocus: "#7AA2F7", Accent: "#7AA2F7", Accent2: "#BB9AF7",
		Success: "#9ECE6A", Warn: "#E0AF68", Error: "#F7768E", Info: "#7DCFFF",
		SelBg: "#283457", SelFg: "#7AA2F7", BarBg: "#1A1B26", BarFg: "#A9B1D6",
		AddBg: "#20303B", DelBg: "#37222C", AddSign: "#9ECE6A", DelSign: "#F7768E",
		Hunk: "#7AA2F7", Gutr: "#565F89",
	},
	"nord": {
		Text: "#ECEFF4", Muted: "#9AA5B8", Faint: "#616E88",
		Border: "#4C566A", BorderFocus: "#88C0D0", Accent: "#88C0D0", Accent2: "#81A1C1",
		Success: "#A3BE8C", Warn: "#EBCB8B", Error: "#BF616A", Info: "#8FBCBB",
		SelBg: "#434C5E", SelFg: "#88C0D0", BarBg: "#2E3440", BarFg: "#D8DEE9",
		AddBg: "#2F4A3A", DelBg: "#4F3038", AddSign: "#A3BE8C", DelSign: "#BF616A",
		Hunk: "#81A1C1", Gutr: "#616E88",
	},
	"dracula": {
		Text: "#F8F8F2", Muted: "#A9AEC8", Faint: "#6272A4",
		Border: "#44475A", BorderFocus: "#BD93F9", Accent: "#BD93F9", Accent2: "#FF79C6",
		Success: "#50FA7B", Warn: "#F1FA8C", Error: "#FF5555", Info: "#8BE9FD",
		SelBg: "#44475A", SelFg: "#BD93F9", BarBg: "#21222C", BarFg: "#F8F8F2",
		AddBg: "#1F4A2C", DelBg: "#5A2230", AddSign: "#50FA7B", DelSign: "#FF5555",
		Hunk: "#8BE9FD", Gutr: "#6272A4",
	},
	"gruvbox": {
		Text: "#EBDBB2", Muted: "#A89984", Faint: "#7C6F64",
		Border: "#504945", BorderFocus: "#FE8019", Accent: "#FE8019", Accent2: "#83A598",
		Success: "#B8BB26", Warn: "#FABD2F", Error: "#FB4934", Info: "#8EC07C",
		SelBg: "#3C3836", SelFg: "#FE8019", BarBg: "#282828", BarFg: "#D5C4A1",
		AddBg: "#3A4A1F", DelBg: "#5A2A25", AddSign: "#B8BB26", DelSign: "#FB4934",
		Hunk: "#83A598", Gutr: "#7C6F64",
	},
	"catppuccin": {
		Text: "#CDD6F4", Muted: "#9399B2", Faint: "#6C7086",
		Border: "#45475A", BorderFocus: "#CBA6F7", Accent: "#CBA6F7", Accent2: "#89B4FA",
		Success: "#A6E3A1", Warn: "#F9E2AF", Error: "#F38BA8", Info: "#94E2D5",
		SelBg: "#45475A", SelFg: "#CBA6F7", BarBg: "#181825", BarFg: "#BAC2DE",
		AddBg: "#2A4A35", DelBg: "#52283A", AddSign: "#A6E3A1", DelSign: "#F38BA8",
		Hunk: "#89B4FA", Gutr: "#6C7086",
	},
	"solarized": {
		Text: "#EEE8D5", Muted: "#93A1A1", Faint: "#657B83",
		Border: "#586E75", BorderFocus: "#B58900", Accent: "#B58900", Accent2: "#268BD2",
		Success: "#859900", Warn: "#CB4B16", Error: "#DC322F", Info: "#2AA198",
		SelBg: "#073642", SelFg: "#B58900", BarBg: "#002B36", BarFg: "#93A1A1",
		AddBg: "#1F3F1F", DelBg: "#4A1F1F", AddSign: "#859900", DelSign: "#DC322F",
		Hunk: "#268BD2", Gutr: "#657B83",
	},
}

// SetTheme switches the active palette and rebuilds every cached style.
// It reports false for an unknown name and leaves the theme unchanged.
func SetTheme(name string) bool {
	if name == "opencode" { // legacy saved preference
		name = "gif"
	}
	p, ok := themes[name]
	if !ok {
		return false
	}
	theme = p
	activeTheme = name
	rebuildStyles()
	return true
}

var activeTheme = "gif"

func fg(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

var (
	headerStyle, footerStyle, doneStyle, errStyle    lipgloss.Style
	statusBarStyle, keyStyle, sideHead, userMsgStyle lipgloss.Style
)

func init() { rebuildStyles() }

func rebuildStyles() {
	headerStyle = lipgloss.NewStyle().Bold(true).Foreground(theme.Accent)
	footerStyle = fg(theme.Muted)
	doneStyle = lipgloss.NewStyle().Bold(true).Foreground(theme.Success)
	errStyle = lipgloss.NewStyle().Bold(true).Foreground(theme.Error)
	statusBarStyle = lipgloss.NewStyle().Background(theme.BarBg).Foreground(theme.BarFg)
	keyStyle = lipgloss.NewStyle().Background(theme.BarBg).Foreground(theme.Accent).Bold(true)
	sideHead = lipgloss.NewStyle().Bold(true).Foreground(theme.Accent)
	userMsgStyle = lipgloss.NewStyle().Background(theme.SelBg).Foreground(theme.Text).Padding(0, 1)
}
