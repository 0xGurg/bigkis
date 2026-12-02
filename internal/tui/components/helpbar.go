package components

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/0xGurg/bigkis/internal/tui"
)

// HelpBinding describes a single key binding for the help bar.
type HelpBinding struct {
	Key  string // e.g. "space", "enter", "q"
	Desc string // e.g. "toggle", "confirm", "quit"
}

// HelpBar is a reusable model component that renders a compact, dynamic
// footer of key-binding hints. It is a pure view helper — it has no Update
// logic of its own.
type HelpBar struct {
	Bindings []HelpBinding
}

// NewHelpBar creates a HelpBar with the given bindings.
func NewHelpBar(bindings ...HelpBinding) HelpBar {
	return HelpBar{Bindings: bindings}
}

// SetBindings replaces the current bindings at runtime (e.g. when switching
// between modes in a screen).
func (h *HelpBar) SetBindings(bindings ...HelpBinding) {
	h.Bindings = bindings
}

// View renders the help bar as a single line of key/description pairs.
//
// Example output:  a  all   n  none   space  toggle   q  quit
func (h HelpBar) View() string {
	return h.ViewWidth(0)
}

// ViewWidth renders a compact footer constrained to width columns. Keycaps
// intentionally use brackets rather than bordered boxes: several bindings
// must remain usable at 80 columns.
func (h HelpBar) ViewWidth(width int) string {
	if len(h.Bindings) == 0 {
		return ""
	}

	keyStyle := lipgloss.NewStyle().
		Foreground(tui.Theme.Cyan).Bold(true)
	descStyle := tui.Theme.Dim
	sep := "   "

	parts := make([]string, 0, len(h.Bindings))
	for _, b := range h.Bindings {
		part := fmt.Sprintf("%s %s",
			keyStyle.Render("["+b.Key+"]"),
			descStyle.Render(b.Desc),
		)
		parts = append(parts, part)
	}

	if width > 0 {
		var lines []string
		line := ""
		for _, part := range parts {
			next := part
			if line != "" {
				next = line + sep + part
			}
			if line != "" && lipgloss.Width(next) > width {
				lines = append(lines, line)
				line = part
			} else {
				line = next
			}
		}
		if line != "" {
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n")
	}
	return lipgloss.NewStyle().Render(strings.Join(parts, sep))
}
