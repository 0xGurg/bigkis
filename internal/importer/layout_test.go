package importer

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestViewFitsSmallTerminals(t *testing.T) {
	m := newImportPickerWithData([]string{"pacman", "aur"}, Options{},
		[]string{"very-long-package-name-that-needs-truncation"}, []string{"aur-package"}, nil, nil, nil)
	for _, size := range []struct{ w, h int }{{80, 24}, {60, 24}, {40, 20}} {
		m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		lines := strings.Split(m.View(), "\n")
		if len(lines) > size.h {
			t.Fatalf("%dx%d rendered %d lines", size.w, size.h, len(lines))
		}
		for _, line := range lines {
			if got := lipgloss.Width(line); got > size.w {
				t.Fatalf("%dx%d rendered %d columns: %q", size.w, size.h, got, line)
			}
		}
	}
}
