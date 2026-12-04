// Package progress provides the execution screen shown while an apply plan is
// being carried out.
package progress

import (
	"fmt"
	"strings"
	"sync"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/0xGurg/bigkis/internal/tui"
	"github.com/0xGurg/bigkis/internal/tui/components"
)

// EventKind identifies a progress event emitted by an executor.
type EventKind int

const (
	EventStep EventKind = iota
	EventPluginStart
	EventPluginDone
	EventOutput
	EventDone
)

// Task phase identifiers shared with the apply orchestrator.
const (
	PhaseUpgrade = "upgrade"
	PhaseApply   = "apply"
	PhaseSync    = "sync"
)

// Event is a progress update from an executor.
type Event struct {
	Kind   EventKind
	Plugin string
	Phase  string
	Text   string
	Err    error
}

// Task describes one plugin in the apply plan.
type Task struct {
	Name       string
	Phase      string // "upgrade", "apply", or "sync"
	Operations int
}

// Executor performs the work and reports progress through emit.
type Executor func(emit func(Event)) error

type taskState int

const (
	taskPending taskState = iota
	taskRunning
	taskDone
	taskFailed
)

type task struct {
	Task
	state taskState
	err   error
}

// Model is the execution/progress screen.
type Model struct {
	tasks  []task
	exec   Executor
	events chan Event

	viewport      viewport.Model
	log           []string
	follow        bool
	step          string
	currentPlugin string
	showLog       bool
	width         int
	height        int
	finished      bool
	cancelNotice  bool
	err           error
	closed        bool
	mu            sync.RWMutex
}

const maxLogLines = 2000

// New creates a progress model. The executor is started by Init, rather than
// by this constructor, so the model can be safely handed to tea.NewProgram.
func New(tasks []Task, verbose bool, exec Executor) *Model {
	copied := make([]task, len(tasks))
	for i, t := range tasks {
		copied[i] = task{Task: t}
	}
	return &Model{
		tasks:    copied,
		exec:     exec,
		events:   make(chan Event, 1024),
		viewport: viewport.New(1, 1),
		follow:   true,
		showLog:  verbose,
	}
}

// Err returns the executor's error after execution has finished.
func (m *Model) Err() error {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.err
}

// Finished reports whether the executor delivered its final result. Callers
// must treat an unfinished program exit as a failure, never as success.
func (m *Model) Finished() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.finished
}

func (m *Model) Init() tea.Cmd {
	if m.exec != nil {
		go func() {
			var err error
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("apply panic: %v", r)
				}
				m.emit(Event{Kind: EventDone, Err: err})
			}()
			err = m.exec(m.emit)
		}()
	} else {
		m.emit(Event{Kind: EventDone})
	}
	return waitForEvent(m.events)
}

func (m *Model) emit(event Event) {
	m.events <- event
}

type eventMsg struct{ event Event }

func waitForEvent(events <-chan Event) tea.Cmd {
	return func() tea.Msg {
		return eventMsg{event: <-events}
	}
}

func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.resizeViewport()
		return m, nil
	case eventMsg:
		m.handle(msg.event)
		if !m.finished {
			return m, waitForEvent(m.events)
		}
		return m, nil
	case tea.KeyMsg:
		if m.finished {
			if msg.String() == "q" || msg.String() == "enter" || msg.String() == "ctrl+c" {
				m.closed = true
				return m, tea.Quit
			}
			return m, nil
		}
		if msg.String() == "q" || msg.String() == "ctrl+c" {
			m.cancelNotice = true
			return m, nil
		}
		if msg.String() == "v" {
			m.showLog = !m.showLog
			m.refreshLog()
			return m, nil
		}
		if m.showLog {
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			m.follow = m.viewport.AtBottom()
			return m, cmd
		}
	}
	return m, nil
}

func (m *Model) handle(event Event) {
	switch event.Kind {
	case EventStep:
		m.step = event.Text
		if event.Plugin != "" {
			m.currentPlugin = event.Plugin
		}
		m.addLog(event.Text)
	case EventPluginStart:
		if event.Plugin != "" {
			m.currentPlugin = event.Plugin
		}
		m.step = event.Text
		if i := m.taskIndex(event.Plugin, event.Phase); i >= 0 {
			m.tasks[i].state = taskRunning
		}
		m.addLog(event.Text)
	case EventPluginDone:
		if event.Plugin != "" {
			m.currentPlugin = event.Plugin
		}
		if i := m.taskIndex(event.Plugin, event.Phase); i >= 0 {
			m.tasks[i].err = event.Err
			if event.Err != nil {
				m.tasks[i].state = taskFailed
			} else {
				m.tasks[i].state = taskDone
			}
		}
		if event.Err != nil {
			m.step = event.Err.Error()
		}
	case EventOutput:
		m.addLog(event.Text)
	case EventDone:
		m.mu.Lock()
		// Plugin errors are shown on their rows. Err() reports only the
		// executor's overall result, so best-effort upgrade failures don't
		// turn a successful apply into exit code 1.
		m.err = event.Err
		m.finished = true
		m.mu.Unlock()
		if event.Err != nil {
			m.step = event.Err.Error()
			// A plugin may not have emitted its own completion event.
			for i := range m.tasks {
				if m.tasks[i].state == taskRunning {
					m.tasks[i].state = taskFailed
					m.tasks[i].err = event.Err
				}
			}
		}
	}
	m.refreshLog()
}

func (m *Model) addLog(line string) {
	if line != "" {
		m.log = append(m.log, line)
		if len(m.log) > maxLogLines {
			m.log = m.log[len(m.log)-maxLogLines:]
		}
	}
}

func (m *Model) refreshLog() {
	if !m.showLog {
		return
	}
	m.viewport.SetContent(strings.Join(m.log, "\n"))
	if m.follow {
		m.viewport.GotoBottom()
	}
}

func (m *Model) taskIndex(name, phase string) int {
	for i := range m.tasks {
		if m.tasks[i].Name != name {
			continue
		}
		if phase == "" || m.tasks[i].Phase == phase {
			return i
		}
	}
	// A named task with a mismatched phase must not retarget another phase.
	return -1
}

func (m *Model) resizeViewport() {
	w := max(1, m.width-4)
	h := max(1, m.height/3-2)
	m.viewport.Width, m.viewport.Height = w, h
	if m.follow {
		m.viewport.GotoBottom()
	}
}

// View renders both the concise default screen and the optional log pane.
func (m *Model) View() string {
	width := m.width
	if width <= 0 {
		width = 80
	}
	height := m.height
	if height <= 0 {
		height = 24
	}

	plugins := m.plugins()
	header := tui.Theme.Title.Render("Applying changes") + "  " +
		tui.Theme.Chip.Render(fmt.Sprintf("%d tasks · %d plugins", len(m.tasks), len(plugins)))
	summary := tui.Theme.Dim.Render(m.summary())
	rows := m.taskRows(width)
	body := header + "\n" + summary
	if !m.finished {
		if current := m.currentLine(); current != "" {
			body += "\n" + current
		}
	}
	if len(rows) > 0 {
		body += "\n" + strings.Join(rows, "\n")
	}
	if m.showLog {
		m.viewport.Width = max(1, width-4)
		logHeight := max(3, height-lipgloss.Height(body)-5)
		if logHeight > 1 {
			m.viewport.Height = logHeight
		}
		logTitle := tui.Theme.PaneTitle.Render("log")
		logPane := tui.Theme.Border.Width(max(1, width-2)).Render(logTitle + "\n" + m.viewport.View())
		body += "\n" + logPane
	}

	if m.finished {
		if m.err != nil {
			body += "\n" + tui.Theme.Error.Render("Completed with errors: "+tui.Truncate(m.err.Error(), max(1, width-24)))
		} else if failed := m.failed(); failed > 0 {
			body += "\n" + tui.Theme.Warn.Render(fmt.Sprintf("Completed with %d failed task(s)", failed))
		} else {
			body += "\n" + tui.Theme.Add.Render("Completed successfully")
		}
	} else if m.cancelNotice {
		body += "\n" + tui.Theme.Dim.Render("finishing current step — cannot cancel mid-transaction")
	}

	bindings := []components.HelpBinding{}
	if m.finished {
		bindings = append(bindings, components.HelpBinding{Key: "enter", Desc: "close"}, components.HelpBinding{Key: "q", Desc: "close"})
	} else {
		if m.showLog {
			bindings = append(bindings, components.HelpBinding{Key: "↑↓", Desc: "scroll"})
		}
		logAction := "show log"
		if m.showLog {
			logAction = "hide log"
		}
		bindings = append(bindings, components.HelpBinding{Key: "v", Desc: logAction})
	}
	footer := components.NewHelpBar(bindings...).ViewWidth(width)
	if footer != "" {
		body += "\n" + footer
	}
	return truncateLines(body, width, height)
}

func truncateLines(content string, width, height int) string {
	lines := strings.Split(content, "\n")
	if height > 0 && len(lines) > height {
		lines = lines[:height]
	}
	for i, line := range lines {
		lines[i] = tui.Truncate(line, width)
	}
	return strings.Join(lines, "\n")
}

func (m *Model) summary() string {
	pending, running, done, failed := 0, 0, 0, 0
	for _, p := range m.plugins() {
		switch p.state {
		case taskRunning:
			running++
		case taskDone:
			done++
		case taskFailed:
			failed++
		default:
			pending++
		}
	}
	return fmt.Sprintf("plugins: pending %d  ·  running %d  ·  done %d  ·  failed %d",
		pending, running, done, failed)
}

func (m *Model) currentLine() string {
	if m.currentPlugin == "" && m.step == "" {
		return ""
	}
	width := m.width
	if width <= 0 {
		width = 80
	}
	label := "current"
	if m.currentPlugin != "" {
		label += ": " + m.currentPlugin
	}
	if m.step != "" {
		label += " — " + m.step
	}
	return tui.Theme.Step.Render(tui.Truncate(label, width))
}

func (m *Model) failed() int {
	n := 0
	for _, p := range m.plugins() {
		if p.state == taskFailed {
			n++
		}
	}
	return n
}

type pluginProgress struct {
	name    string
	phases  []string
	ops     int
	state   taskState
	running bool
	failed  bool
	allDone bool
}

// plugins folds the execution tasks into one progress row per plugin while
// retaining the first-seen order from the plan.
func (m *Model) plugins() []pluginProgress {
	groups := make([]pluginProgress, 0)
	indices := make(map[string]int)
	for _, t := range m.tasks {
		index, ok := indices[t.Name]
		if !ok {
			index = len(groups)
			indices[t.Name] = index
			groups = append(groups, pluginProgress{name: t.Name, allDone: true})
		}
		p := &groups[index]
		p.ops += t.Operations
		if t.Phase != "" && !contains(p.phases, t.Phase) {
			p.phases = append(p.phases, t.Phase)
		}
		if t.state == taskRunning {
			p.running = true
		}
		if t.state == taskFailed {
			p.failed = true
		}
		if t.state != taskDone {
			p.allDone = false
		}
	}
	for i := range groups {
		switch {
		case groups[i].running:
			groups[i].state = taskRunning
		case groups[i].failed:
			groups[i].state = taskFailed
		case groups[i].allDone:
			groups[i].state = taskDone
		default:
			groups[i].state = taskPending
		}
	}
	return groups
}

func contains(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

func (m *Model) taskRows(width int) []string {
	plugins := m.plugins()
	rows := make([]string, 0, len(plugins))
	nameWidth := max(6, min(18, (width-16)/2))
	phaseWidth := max(7, width-nameWidth-10)
	for _, p := range plugins {
		mark := "○"
		style := tui.Theme.Dim
		switch p.state {
		case taskRunning:
			mark, style = "●", tui.Theme.Step
		case taskDone:
			mark, style = "✓", tui.Theme.Add
		case taskFailed:
			mark, style = "✗", tui.Theme.Error
		}
		phase := "apply"
		if len(p.phases) > 0 {
			phase = strings.Join(p.phases, "→")
		}
		ops := ""
		if p.ops == 1 {
			ops = "1 op"
		} else if p.ops > 1 {
			ops = fmt.Sprintf("%d ops", p.ops)
		}
		line := fmt.Sprintf("%s %s  %s %s",
			style.Render(mark),
			tui.Truncate(p.name, nameWidth),
			tui.Truncate(phase, phaseWidth),
			ops,
		)
		rows = append(rows, tui.Truncate(line, width))
	}
	return rows
}
