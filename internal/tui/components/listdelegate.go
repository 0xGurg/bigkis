package components

import (
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/lipgloss"

	"github.com/0xGurg/bigkis/internal/tui"
)

// NewListDelegate is the shared two-line list treatment. Bubble's stock
// delegate draws an inner left border, which becomes a distracting double
// rule inside framed panes.
func NewListDelegate() list.DefaultDelegate {
	d := list.NewDefaultDelegate()
	d.Styles.NormalTitle = lipgloss.NewStyle().Padding(0, 1)
	d.Styles.NormalDesc = tui.Theme.Dim.Padding(0, 1)
	d.Styles.SelectedTitle = tui.Theme.Selected.
		Background(lipgloss.AdaptiveColor{Light: "#e8f0e5", Dark: "#26352b"}).
		Padding(0, 1)
	d.Styles.SelectedDesc = tui.Theme.Dim.
		Background(lipgloss.AdaptiveColor{Light: "#e8f0e5", Dark: "#26352b"}).
		Padding(0, 1)
	d.Styles.DimmedTitle = tui.Theme.Dim.Padding(0, 1)
	d.Styles.DimmedDesc = tui.Theme.Dim.Padding(0, 1)
	return d
}
