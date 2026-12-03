// Package tui provides shared Bubble Tea components for bigkis interactive
// TUI screens (import picker, status dashboard, apply review, rollback browser).
package tui

import (
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// Narrow reports when two panes would be less useful than a readable stack.
// 68 columns leaves enough room for a useful list row and operation detail.
func Narrow(width int) bool { return width > 0 && width < 68 }

// Truncate keeps paths and package details from forcing a pane wider than the
// terminal. The ellipsis is deliberately plain and terminal-safe.
func Truncate(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(s, width, "...")
}

// Theme holds lipgloss styles for all TUI screens. Colors are aligned with
// the ANSI escape codes used in app/internal/ui/ui.go (ansiRed = 31,
// ansiGreen = 32, ansiYellow = 33, ansiBlue = 34, ansiCyan = 36,
// ansiGrey = 90) translated to lipgloss indexed-color values.
var Theme = struct {
	// Named colors (exposed so screens can build custom styles).
	Red, Green, Yellow, Blue, Cyan, Grey lipgloss.AdaptiveColor

	// Pre-built styles matching ui.UI methods.
	Add         lipgloss.Style
	Remove      lipgloss.Style
	Info        lipgloss.Style
	Step        lipgloss.Style
	Warn        lipgloss.Style
	Error       lipgloss.Style
	Dim         lipgloss.Style
	ActiveTab   lipgloss.Style
	InactiveTab lipgloss.Style
	Bar         lipgloss.Style
	Title       lipgloss.Style
	Highlight   lipgloss.Style
	Selected    lipgloss.Style

	Border        lipgloss.Style
	FocusedBorder lipgloss.Style
	PaneTitle     lipgloss.Style
	Chip          lipgloss.Style
}{
	// Muted semantic colors adapt to light terminals while retaining good
	// contrast in the dark terminal palette. Keeping these semantic (rather
	// than screen-specific) makes every TUI feel like the same product.
	Red:    lipgloss.AdaptiveColor{Light: "#a12622", Dark: "#f07167"},
	Green:  lipgloss.AdaptiveColor{Light: "#287a42", Dark: "#87c38f"},
	Yellow: lipgloss.AdaptiveColor{Light: "#8a5a00", Dark: "#e5bd72"},
	Blue:   lipgloss.AdaptiveColor{Light: "#245b8a", Dark: "#82b4d8"},
	Cyan:   lipgloss.AdaptiveColor{Light: "#176b70", Dark: "#82caca"},
	Grey:   lipgloss.AdaptiveColor{Light: "#687078", Dark: "#8b949e"},

	Add:    lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#287a42", Dark: "#87c38f"}),
	Remove: lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#a12622", Dark: "#f07167"}),
	Info:   lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#245b8a", Dark: "#82b4d8"}).Bold(true),
	Step:   lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#176b70", Dark: "#82caca"}),
	Warn:   lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#8a5a00", Dark: "#e5bd72"}).Bold(true),
	Error:  lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#a12622", Dark: "#f07167"}).Bold(true),
	Dim:    lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#687078", Dark: "#8b949e"}),

	ActiveTab:   lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#287a42", Dark: "#87c38f"}).Bold(true).Underline(true),
	InactiveTab: lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#687078", Dark: "#8b949e"}),
	Bar:         lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#687078", Dark: "#8b949e"}),
	Title:       lipgloss.NewStyle().Bold(true),
	Highlight:   lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#176b70", Dark: "#82caca"}).Bold(true),
	Selected:    lipgloss.NewStyle().Foreground(lipgloss.AdaptiveColor{Light: "#287a42", Dark: "#87c38f"}),

	// Subtle border for viewports and list frames.
	Border: lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.AdaptiveColor{Light: "#c5cbd0", Dark: "#3a424a"}),
	FocusedBorder: lipgloss.NewStyle().
		Border(lipgloss.NormalBorder()).
		BorderForeground(lipgloss.AdaptiveColor{Light: "#287a42", Dark: "#87c38f"}),
	PaneTitle: lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#243039", Dark: "#d8dee4"}),
	Chip: lipgloss.NewStyle().
		Foreground(lipgloss.AdaptiveColor{Light: "#245b8a", Dark: "#82b4d8"}).
		Background(lipgloss.AdaptiveColor{Light: "#e8f0f5", Dark: "#202b33"}).
		Padding(0, 1),
}
