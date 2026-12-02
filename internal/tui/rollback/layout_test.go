package rollback

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	rollbackdata "github.com/0xGurg/bigkis/internal/rollback"
)

func TestViewFitsSmallTerminals(t *testing.T) {
	for _, size := range []struct{ w, h int }{{80, 24}, {60, 24}, {40, 20}} {
		m := newTestBrowser([]rollbackdata.Script{{ID: "20260517T120000Z", Path: "/tmp/rollback.sh"}})
		m.viewport.SetContent("#!/bin/sh\necho rollback")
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
