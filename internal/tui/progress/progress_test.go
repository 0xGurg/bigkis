package progress

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

func TestModel_PluginLifecycle(t *testing.T) {
	m := New([]Task{{Name: "pacman", Phase: "upgrade"}, {Name: "pacman", Phase: "apply", Operations: 2}}, false, nil)
	m.handle(Event{Kind: EventPluginStart, Plugin: "pacman", Phase: "upgrade"})
	m.handle(Event{Kind: EventPluginDone, Plugin: "pacman", Phase: "upgrade"})
	m.handle(Event{Kind: EventPluginStart, Plugin: "pacman", Phase: "apply", Text: "applying pacman"})
	m.handle(Event{Kind: EventPluginDone, Plugin: "pacman", Phase: "apply"})
	m.handle(Event{Kind: EventDone})
	if m.tasks[0].state != taskDone || m.tasks[1].state != taskDone {
		t.Fatalf("task states = %v, %v", m.tasks[0].state, m.tasks[1].state)
	}
	if m.Err() != nil {
		t.Fatalf("Err = %v", m.Err())
	}
}

func TestModel_FailedUpgradeIsNotFatal(t *testing.T) {
	boom := errors.New("upgrade boom")
	m := New([]Task{{Name: "aur", Phase: "upgrade"}}, false, nil)
	m.handle(Event{Kind: EventPluginDone, Plugin: "aur", Phase: "upgrade", Err: boom})
	m.handle(Event{Kind: EventDone})
	if m.Err() != nil {
		t.Fatalf("best-effort upgrade error leaked into Err: %v", m.Err())
	}
	m.width, m.height = 80, 24
	if !strings.Contains(m.View(), "failed task") {
		t.Fatalf("view should mention failed task:\n%s", m.View())
	}
}

func TestModel_VerboseOnlyShowsCommandOutput(t *testing.T) {
	quiet := New(nil, false, nil)
	quiet.handle(Event{Kind: EventOutput, Text: "secret command output"})
	quiet.width, quiet.height = 80, 24
	if strings.Contains(quiet.View(), "secret command output") {
		t.Fatal("non-verbose view leaked command output")
	}

	verbose := New(nil, true, nil)
	verbose.handle(Event{Kind: EventOutput, Text: "secret command output"})
	verbose.width, verbose.height = 80, 24
	if !strings.Contains(verbose.View(), "secret command output") {
		t.Fatal("verbose view missing command output")
	}
}

func TestModel_DoneRequiresKeyToQuit(t *testing.T) {
	m := New(nil, false, nil)
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}); cmd != nil {
		t.Fatal("running q should not quit")
	}
	m.handle(Event{Kind: EventDone})
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd == nil {
		t.Fatal("finished enter should quit")
	}
}

func TestModel_ViewFitsTerminals(t *testing.T) {
	for _, size := range []struct{ w, h int }{{80, 24}, {60, 24}, {40, 20}} {
		m := New([]Task{
			{Name: "pacman", Phase: "upgrade"},
			{Name: "pacman", Phase: "apply", Operations: 3},
			{Name: "aur", Phase: "apply", Operations: 2},
		}, true, nil)
		m.width, m.height = size.w, size.h
		m.handle(Event{Kind: EventStep, Text: "installing packages"})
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

func TestDuplicatePluginNamesMatchPhase(t *testing.T) {
	m := New([]Task{
		{Name: "pacman", Phase: "upgrade", Operations: 1},
		{Name: "pacman", Phase: "apply", Operations: 2},
	}, false, nil)

	m.handle(Event{Kind: EventPluginStart, Plugin: "pacman", Phase: "apply", Text: "applying"})
	if m.tasks[0].state != taskPending {
		t.Fatal("upgrade task changed while applying pacman")
	}
	if m.tasks[1].state != taskRunning {
		t.Fatal("apply task did not start")
	}

	m.handle(Event{Kind: EventPluginDone, Plugin: "pacman", Phase: "apply"})
	if m.tasks[0].state != taskPending {
		t.Fatal("upgrade task changed when apply completed")
	}
	if m.tasks[1].state != taskDone {
		t.Fatal("apply task did not complete")
	}
}

func TestCancelNoticeIsTransient(t *testing.T) {
	m := New(nil, false, nil)
	m.width, m.height = 80, 24
	m.handle(Event{Kind: EventStep, Text: "running transaction"})
	if strings.Contains(m.View(), "cannot cancel") {
		t.Fatal("cancel notice shown before cancellation key")
	}

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	view := m.View()
	if !strings.Contains(view, "running transaction") || !strings.Contains(view, "cannot cancel") {
		t.Fatal("cancel notice did not appear without replacing current step")
	}
}

func TestPluginRowsStayCompactAcrossTaskPhases(t *testing.T) {
	tasks := make([]Task, 0, 14)
	for i := 1; i <= 7; i++ {
		name := "plugin-" + string(rune('0'+i))
		tasks = append(tasks,
			Task{Name: name, Phase: "upgrade", Operations: 1},
			Task{Name: name, Phase: "apply", Operations: 2},
		)
	}
	m := New(tasks, false, nil)
	m.handle(Event{Kind: EventPluginStart, Plugin: "plugin-4", Phase: "apply", Text: "applying plugin-4"})

	for _, size := range [][2]int{{80, 24}, {60, 24}, {40, 20}} {
		m.width, m.height = size[0], size[1]
		view := m.View()
		if got := len(m.taskRows(size[0])); got != 7 {
			t.Fatalf("width %d: got %d plugin rows, want 7", size[0], got)
		}
		if !strings.Contains(view, "plugin-4") {
			t.Fatalf("width %d: running plugin is not visible", size[0])
		}
		if got := lipgloss.Height(view); got > size[1] {
			t.Fatalf("size %dx%d: rendered height %d exceeds terminal", size[0], size[1], got)
		}
	}
}

func TestModel_VerboseScrollStopsFollowing(t *testing.T) {
	m := New(nil, true, nil)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for i := 0; i < 80; i++ {
		m.handle(Event{Kind: EventOutput, Text: "line"})
	}
	if !m.follow {
		t.Fatal("expected follow at bottom")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
	if m.follow {
		t.Fatal("scroll up should stop following")
	}
	before := m.viewport.YOffset
	m.handle(Event{Kind: EventOutput, Text: "new line"})
	if m.viewport.YOffset != before {
		t.Fatalf("scroll position jumped: %d -> %d", before, m.viewport.YOffset)
	}
}

func TestModel_LogIsBounded(t *testing.T) {
	m := New(nil, true, nil)
	for i := 0; i < maxLogLines+50; i++ {
		m.handle(Event{Kind: EventOutput, Text: "line"})
	}
	if len(m.log) != maxLogLines {
		t.Fatalf("log length = %d, want %d", len(m.log), maxLogLines)
	}
}

func TestModel_FinishedOnlyAfterDone(t *testing.T) {
	m := New(nil, false, nil)
	if m.Finished() {
		t.Fatal("new model should not be finished")
	}
	m.handle(Event{Kind: EventDone})
	if !m.Finished() {
		t.Fatal("EventDone should finish the model")
	}
}

func TestModel_HeaderSummaryAndCurrentContext(t *testing.T) {
	m := New([]Task{
		{Name: "aur", Phase: PhaseUpgrade},
		{Name: "aur", Phase: PhaseApply, Operations: 2},
		{Name: "pacman", Phase: PhaseApply},
	}, false, nil)
	m.width, m.height = 80, 24
	m.handle(Event{Kind: EventPluginStart, Plugin: "aur", Phase: PhaseApply, Text: "resolving dependencies"})
	m.handle(Event{Kind: EventPluginDone, Plugin: "aur", Phase: PhaseApply})

	view := m.View()
	for _, want := range []string{
		"3 tasks",
		"2 plugins",
		"pending 2",
		"running 0",
		"done 0",
		"failed 0",
		"current: aur — resolving dependencies",
	} {
		if !strings.Contains(view, want) {
			t.Fatalf("view missing %q:\n%s", want, view)
		}
	}
}

func TestModel_CurrentContextClearsStaleStepOnPluginStart(t *testing.T) {
	m := New([]Task{
		{Name: "plugin-a", Phase: PhaseApply},
		{Name: "plugin-b", Phase: PhaseApply},
	}, false, nil)
	m.width, m.height = 80, 20
	m.handle(Event{Kind: EventPluginStart, Plugin: "plugin-a", Phase: PhaseApply, Text: "fetching metadata"})
	m.handle(Event{Kind: EventPluginStart, Plugin: "plugin-b", Phase: PhaseApply})

	view := m.View()
	if !strings.Contains(view, "current: plugin-b") {
		t.Fatalf("view should show the second plugin as current:\n%s", view)
	}
	if strings.Contains(view, "fetching metadata") {
		t.Fatalf("view retained the previous plugin's step:\n%s", view)
	}
}

func TestModel_LogToggleDoesNotChangeProgress(t *testing.T) {
	m := New([]Task{{Name: "aur", Phase: PhaseApply}}, false, nil)
	m.width, m.height = 80, 24
	m.handle(Event{Kind: EventPluginStart, Plugin: "aur", Phase: PhaseApply, Text: "starting"})
	m.handle(Event{Kind: EventOutput, Text: "command output"})
	before := m.tasks[0].state

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	if !m.showLog || !strings.Contains(m.View(), "command output") {
		t.Fatalf("v should open the log pane:\n%s", m.View())
	}
	if m.tasks[0].state != before || m.Finished() {
		t.Fatal("opening the log changed executor progress")
	}

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'v'}})
	if m.showLog || strings.Contains(m.View(), "command output") {
		t.Fatalf("v should close the log pane:\n%s", m.View())
	}
	if m.tasks[0].state != before {
		t.Fatal("closing the log changed executor progress")
	}
}

func TestModel_FinishedStatesAreTruthful(t *testing.T) {
	m := New([]Task{{Name: "aur", Phase: PhaseApply}}, false, nil)
	m.width, m.height = 60, 12
	m.handle(Event{Kind: EventPluginStart, Plugin: "aur", Phase: PhaseApply, Text: "running"})
	if strings.Contains(m.View(), "Completed successfully") {
		t.Fatal("running model reported success before EventDone")
	}
	m.handle(Event{Kind: EventPluginDone, Plugin: "aur", Phase: PhaseApply})
	m.handle(Event{Kind: EventDone})
	if !m.Finished() || !strings.Contains(m.View(), "Completed successfully") {
		t.Fatalf("finished model did not report success:\n%s", m.View())
	}
	if strings.Contains(m.View(), "current:") {
		t.Fatalf("finished model should hide current context:\n%s", m.View())
	}
}

func TestModel_NarrowViewKeepsContextAndSummaryReadable(t *testing.T) {
	m := New([]Task{{Name: "very-long-plugin-name", Phase: PhaseApply}}, false, nil)
	m.width, m.height = 32, 8
	m.handle(Event{Kind: EventPluginStart, Plugin: "very-long-plugin-name", Phase: PhaseApply, Text: "installing"})
	view := m.View()
	for _, line := range strings.Split(view, "\n") {
		if got := lipgloss.Width(line); got > m.width {
			t.Fatalf("narrow line is %d columns: %q", got, line)
		}
	}
	if !strings.Contains(view, "pending 0") || !strings.Contains(view, "current:") {
		t.Fatalf("narrow view lost summary/context:\n%s", view)
	}
}

func TestModel_MismatchedPhaseDoesNotRetarget(t *testing.T) {
	m := New([]Task{{Name: "pacman", Phase: "upgrade"}, {Name: "pacman", Phase: "apply"}}, false, nil)
	m.handle(Event{Kind: EventPluginStart, Plugin: "pacman", Phase: "sync"})
	if m.tasks[0].state != taskPending || m.tasks[1].state != taskPending {
		t.Fatalf("mismatched phase retargeted a task: %v %v", m.tasks[0].state, m.tasks[1].state)
	}
}

func TestModel_ExecutorPanicIsReported(t *testing.T) {
	m := New(nil, false, func(func(Event)) error { panic("boom") })
	msg := m.Init()()
	em, ok := msg.(eventMsg)
	if !ok {
		t.Fatalf("unexpected msg %T", msg)
	}
	m.handle(em.event)
	if !m.Finished() {
		t.Fatal("panic should finish the model")
	}
	if m.Err() == nil || !strings.Contains(m.Err().Error(), "apply panic") {
		t.Fatalf("Err = %v", m.Err())
	}
}
