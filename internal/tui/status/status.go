// Package status provides a Bubble Tea split-pane dashboard for
// inspecting the drift between the declared config and the live system.
package status

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/list"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/0xGurg/bigkis/internal/plugin"
	"github.com/0xGurg/bigkis/internal/tui"
	"github.com/0xGurg/bigkis/internal/tui/components"
)

// ──────────────────────────────────────────────
// PluginStatus
// ──────────────────────────────────────────────

// PluginStatus holds the plan result for one plugin.
type PluginStatus struct {
	Name      string
	Available bool
	Error     string               // short error message when unavailable
	Report    plugin.Report        // drift operations (add/remove)
	Upgrades  plugin.UpgradeReport // pending upgrades (OpUpdate only)
}

// HasChanges returns true when the plugin is available and its report
// contains at least one pending operation.
func (ps PluginStatus) HasChanges() bool { return ps.Available && ps.Report.HasChanges() }

// HasUpgrades returns true when the plugin has pending upgrades.
func (ps PluginStatus) HasUpgrades() bool { return ps.Available && ps.Upgrades.HasUpgrades() }

// ──────────────────────────────────────────────
// Key bindings
// ──────────────────────────────────────────────

type statusKeyMap struct {
	tui.CommonKeymap
	Apply  key.Binding // a — suggest apply, exit
	Detail key.Binding // tab — focus detail
}

var defaultStatusKeyMap = statusKeyMap{
	CommonKeymap: tui.DefaultCommonKeymap,
	Apply: key.NewBinding(
		key.WithKeys("a"),
		key.WithHelp("a", "suggest apply"),
	),
	Detail: key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "detail"),
	),
}

// ──────────────────────────────────────────────
// List items
// ──────────────────────────────────────────────

type pluginItem struct {
	status PluginStatus
}

func (p pluginItem) FilterValue() string { return p.status.Name }
func (p pluginItem) Title() string {
	// Right-aligned name then badge
	switch {
	case !p.status.Available:
		return fmt.Sprintf("%-10s %s", p.status.Name, tui.Theme.Error.Render("unavailable"))
	case !p.status.HasChanges() && !p.status.HasUpgrades():
		return fmt.Sprintf("%-10s %s", p.status.Name, tui.Theme.Add.Render("in sync"))
	default:
		var parts []string
		if p.status.HasChanges() {
			parts = append(parts, fmt.Sprintf("%d changes", len(p.status.Report.Operations)))
		}
		if p.status.HasUpgrades() {
			parts = append(parts, fmt.Sprintf("%d upgrades", len(p.status.Upgrades.Operations)))
		}
		return fmt.Sprintf("%-10s %s", p.status.Name, tui.Theme.Warn.Render(strings.Join(parts, " · ")))
	}
}
func (p pluginItem) Description() string {
	if !p.status.Available {
		return p.status.Error
	}
	return ""
}

// ──────────────────────────────────────────────
// Model
// ──────────────────────────────────────────────

// StatusDashboard is the exported Bubble Tea model.
type StatusDashboard struct {
	*statusDashboardModel
}

type statusDashboardModel struct {
	keymap     statusKeyMap
	plugins    []PluginStatus
	list       list.Model
	viewport   viewport.Model
	configPath string

	done           bool
	cancelled      bool
	applyRequested bool
	detailFocused  bool

	width  int
	height int
}

// NewStatusDashboard creates a fully populated StatusDashboard model.
func NewStatusDashboard(configPath string, statuses []PluginStatus) *StatusDashboard {
	items := make([]list.Item, len(statuses))
	for i, s := range statuses {
		items[i] = pluginItem{status: s}
	}
	l := list.New(items, components.NewListDelegate(), 30, 20)
	l.SetShowTitle(false)
	l.SetShowStatusBar(true)
	l.SetShowHelp(false)
	l.SetShowFilter(false)
	l.SetShowPagination(true)
	l.Title = "Plugins"
	l.SetStatusBarItemName("plugin", "plugins")

	vp := viewport.New(50, 20)

	m := &statusDashboardModel{
		keymap:     defaultStatusKeyMap,
		plugins:    statuses,
		list:       l,
		viewport:   vp,
		configPath: configPath,
	}

	// Load first plugin's details
	if len(statuses) > 0 {
		m.updateViewport(0)
	}

	return &StatusDashboard{statusDashboardModel: m}
}

// ──────────────────────────────────────────────
// Exported accessors
// ──────────────────────────────────────────────

// Cancelled returns true if the user quit without requesting apply.
func (m *statusDashboardModel) Cancelled() bool { return m.cancelled }

// ApplyRequested returns true if the user pressed 'a' to request apply.
func (m *statusDashboardModel) ApplyRequested() bool { return m.applyRequested }

// ──────────────────────────────────────────────
// tea.Model interface
// ──────────────────────────────────────────────

func (m *statusDashboardModel) Init() tea.Cmd { return nil }

func (m *statusDashboardModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, nil
	}

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		oldWidth := m.viewport.Width
		offset := m.viewport.YOffset
		m.width = msg.Width
		m.height = msg.Height
		m.resizePanes()
		if m.viewport.Width != oldWidth {
			idx := m.pluginIndex(m.selectedPluginName())
			if idx >= 0 {
				m.updateViewport(idx)
				m.viewport.SetYOffset(offset)
			}
		}
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.done = true
			m.cancelled = true
			return m, tea.Quit
		}
		if m.list.SettingFilter() || (m.list.IsFiltered() && msg.String() == "esc") {
			before := m.selectedPluginName()
			cmd := m.updateList(msg)
			m.syncDetail(before)
			return m, cmd
		}
		if key.Matches(msg, m.keymap.Detail) {
			m.detailFocused = !m.detailFocused
			return m, nil
		}
		if key.Matches(msg, m.list.KeyMap.Filter) {
			before := m.selectedPluginName()
			cmd := m.updateList(msg)
			m.syncDetail(before)
			return m, cmd
		}
		if key.Matches(msg, m.keymap.Back) {
			if m.detailFocused {
				m.detailFocused = false
				return m, nil
			}
			m.done = true
			m.cancelled = true
			return m, tea.Quit
		}
		if key.Matches(msg, m.keymap.Quit) {
			m.done = true
			m.cancelled = true
			return m, tea.Quit
		}
		if key.Matches(msg, m.keymap.Apply) {
			m.done = true
			m.applyRequested = true
			return m, tea.Quit
		}
		if m.detailFocused {
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}
		// Delegate to list (up/down navigation)
		before := m.selectedPluginName()
		cmd := m.updateList(msg)
		m.syncDetail(before)
		return m, cmd

	default:
		before := m.selectedPluginName()
		cmd := m.updateList(msg)
		m.syncDetail(before)
		return m, cmd
	}
}

func (m *statusDashboardModel) View() string {
	if m.done {
		return ""
	}

	// Status bar at top
	statusBar := m.statusBarView()

	// Stack panes when a split would make either side unreadable.
	listWidth := m.width * 30 / 100
	rightWidth := m.width - listWidth - 4

	listView := m.list.View()
	viewportView := m.viewport.View()
	pluginTitle := "Plugins"
	if m.list.SettingFilter() || m.list.FilterValue() != "" {
		pluginTitle += "  /" + tui.Truncate(m.list.FilterValue(), max(1, listWidth-12))
	}

	var content string
	if tui.Narrow(m.width) {
		content = m.paneStyle(!m.detailFocused, max(12, m.width-2)).Render(tui.Theme.PaneTitle.Render(pluginTitle)+"\n"+listView) + "\n" +
			m.paneStyle(m.detailFocused, max(12, m.width-2)).Render(tui.Theme.PaneTitle.Render(detailTitle(m.detailFocused))+"\n"+viewportView)
	} else {
		content = lipgloss.JoinHorizontal(lipgloss.Top,
			m.paneStyle(!m.detailFocused, listWidth).Render(tui.Theme.PaneTitle.Render(pluginTitle)+"\n"+listView),
			m.paneStyle(m.detailFocused, rightWidth).Render(tui.Theme.PaneTitle.Render(detailTitle(m.detailFocused))+"\n"+viewportView))
	}

	// Footer with key hints
	help := []components.HelpBinding{
		{Key: "↑↓", Desc: "navigate"}, {Key: "/", Desc: "filter"},
		{Key: "tab", Desc: "detail"}, {Key: "a", Desc: "suggest apply"}, {Key: "q", Desc: "quit"},
	}
	if m.width >= 68 && m.width <= 72 {
		help = []components.HelpBinding{
			{Key: "↑↓", Desc: "move"}, {Key: "/", Desc: "filter"},
			{Key: "tab", Desc: "detail"}, {Key: "a", Desc: "apply"}, {Key: "q", Desc: "quit"},
		}
	}
	footer := components.NewHelpBar(help...).ViewWidth(m.width)

	return fitStatusHeight(statusBar+"\n"+content+"\n"+footer, m.height)
}

func fitStatusHeight(rendered string, height int) string {
	if height <= 0 {
		return rendered
	}
	lines := strings.Split(rendered, "\n")
	if len(lines) <= height {
		return rendered
	}
	switch height {
	case 1:
		return lines[0]
	case 2:
		return lines[0] + "\n" + lines[len(lines)-1]
	}
	out := append([]string{}, lines[:height-2]...)
	out = append(out, "…", lines[len(lines)-1])
	return strings.Join(out, "\n")
}

func detailTitle(focused bool) string {
	if focused {
		return "Detail [focus]"
	}
	return "Detail"
}

// ──────────────────────────────────────────────
// Status bar
// ──────────────────────────────────────────────

func (m *statusDashboardModel) statusBarView() string {
	var changes int
	changedPlugins := 0
	var totalUpgrades int
	unavailable := 0
	for _, ps := range m.plugins {
		if !ps.Available {
			unavailable++
			continue
		}
		if ps.HasChanges() {
			changedPlugins++
			changes += len(ps.Report.Operations)
		}
		totalUpgrades += len(ps.Upgrades.Operations)
	}

	configPart := fmt.Sprintf("config: %s", tui.Truncate(m.configPath, max(20, m.width-28)))
	driftPart := fmt.Sprintf("drift: %d changes across %d %s", changes, changedPlugins,
		plural(changedPlugins, "plugin", "plugins"))
	if changes == 0 && unavailable == 0 {
		driftPart = "drift: in sync"
	} else if changes == 0 && unavailable > 0 {
		driftPart = fmt.Sprintf("drift: %d unavailable", unavailable)
	}

	var parts []string
	parts = append(parts, tui.Theme.Title.Render("Status Dashboard"))
	parts = append(parts, tui.Theme.Dim.Render(configPart))
	parts = append(parts, tui.Theme.Chip.Render(driftPart))
	if totalUpgrades > 0 {
		parts = append(parts, tui.Theme.Chip.Render(fmt.Sprintf("%d upgrades available", totalUpgrades)))
	}
	if unavailable > 0 && changes > 0 {
		parts = append(parts, tui.Theme.Error.Render(fmt.Sprintf("%d unavailable", unavailable)))
	}

	chipWidth := max(1, m.width-lipgloss.Width(parts[0])-1)
	title := parts[0] + " " + tui.Truncate(strings.Join(parts[2:], " "), chipWidth)
	return title + "\n" + parts[1]
}

func plural(n int, singular, plural string) string {
	if n == 1 {
		return singular
	}
	return plural
}

// ──────────────────────────────────────────────
// Viewport content builder
// ──────────────────────────────────────────────

func (m *statusDashboardModel) updateViewport(idx int) {
	if idx < 0 || idx >= len(m.plugins) {
		return
	}

	ps := m.plugins[idx]
	var b strings.Builder

	// Header
	b.WriteString(tui.Theme.Title.Render(ps.Name))
	b.WriteString("\n")
	b.WriteString(strings.Repeat("─", 40))
	b.WriteString("\n\n")

	if !ps.Available {
		b.WriteString(tui.Theme.Error.Render("unavailable") + "\n\n")
		b.WriteString(tui.Theme.Dim.Render(tui.Truncate(ps.Error, max(20, m.viewport.Width-4))))
		m.viewport.SetContent(b.String())
		m.viewport.GotoTop()
		return
	}

	if !ps.HasChanges() && !ps.HasUpgrades() {
		b.WriteString(lipgloss.NewStyle().Width(max(20, m.viewport.Width-2)).Align(lipgloss.Center).
			Render(tui.Theme.Add.Render("✓  in sync") + "\n" + tui.Theme.Dim.Render("declaration matches the live system")))
		m.viewport.SetContent(b.String())
		m.viewport.GotoTop()
		return
	}

	var summary []string
	if ps.HasChanges() {
		summary = append(summary, fmt.Sprintf("%d changes", len(ps.Report.Operations)))
	}
	if ps.HasUpgrades() {
		summary = append(summary, fmt.Sprintf("%d upgrades", len(ps.Upgrades.Operations)))
	}
	if len(summary) > 0 && m.viewport.Width >= 45 {
		b.WriteString(tui.Theme.Chip.Render(strings.Join(summary, " · ")))
		b.WriteString("\n\n")
	}

	// Group by kind: adds, promotes, removes, then upgrades.
	var adds, promotes, removes, upgrades []plugin.Operation
	for _, op := range ps.Report.Operations {
		switch op.Kind {
		case plugin.OpAdd:
			adds = append(adds, op)
		case plugin.OpPromote:
			promotes = append(promotes, op)
		default:
			removes = append(removes, op)
		}
	}
	upgrades = append(upgrades, ps.Upgrades.Operations...)

	if len(adds) > 0 {
		b.WriteString(tui.Theme.Add.Render(fmt.Sprintf("Adds (%d)", len(adds))))
		b.WriteString("\n")
		for _, op := range adds {
			label := op.Target
			if op.Detail != "" {
				label = fmt.Sprintf("%s (%s)", op.Target, op.Detail)
			}
			b.WriteString(operationRow(op, label, m.viewport.Width))
		}
		b.WriteString("\n")
	}

	if len(promotes) > 0 {
		b.WriteString(tui.Theme.Info.Render(fmt.Sprintf("Promotes (%d)", len(promotes))))
		b.WriteString("\n")
		for _, op := range promotes {
			label := op.Target
			if op.Detail != "" {
				label = fmt.Sprintf("%s (%s)", op.Target, op.Detail)
			}
			b.WriteString(operationRow(op, label, m.viewport.Width))
		}
		b.WriteString("\n")
	}

	if len(removes) > 0 {
		b.WriteString(tui.Theme.Remove.Render(fmt.Sprintf("Removes (%d)", len(removes))))
		b.WriteString("\n")
		for _, op := range removes {
			label := op.Target
			if op.Detail != "" {
				label = fmt.Sprintf("%s (%s)", op.Target, op.Detail)
			}
			b.WriteString(operationRow(op, label, m.viewport.Width))
		}
		b.WriteString("\n")
	}

	if len(upgrades) > 0 {
		b.WriteString(tui.Theme.Warn.Render(fmt.Sprintf("Upgrades (%d)", len(upgrades))))
		b.WriteString("\n")
		for _, op := range upgrades {
			label := op.Target
			if op.Detail != "" {
				label = fmt.Sprintf("%s  %s", op.Target, op.Detail)
			}
			b.WriteString(operationRow(op, label, m.viewport.Width))
		}
	}

	m.viewport.SetContent(b.String())
	m.viewport.GotoTop()
}

func (m *statusDashboardModel) selectedPluginName() string {
	item, ok := m.list.SelectedItem().(pluginItem)
	if !ok {
		return ""
	}
	return item.status.Name
}

func (m *statusDashboardModel) paneStyle(focused bool, width int) lipgloss.Style {
	if focused {
		return tui.Theme.FocusedBorder.Width(width)
	}
	return tui.Theme.Border.Width(width)
}

func (m *statusDashboardModel) pluginIndex(name string) int {
	for i, ps := range m.plugins {
		if ps.Name == name {
			return i
		}
	}
	return -1
}

func (m *statusDashboardModel) syncDetail(previous string) {
	name := m.selectedPluginName()
	if name == previous && name != "" {
		return
	}
	idx := m.pluginIndex(name)
	if idx < 0 {
		m.viewport.SetContent("")
		m.viewport.GotoTop()
		return
	}
	m.updateViewport(idx)
}

func operationRow(op plugin.Operation, label string, width int) string {
	style := tui.Theme.Add
	prefix := "+"
	switch op.Kind {
	case plugin.OpRemove:
		style, prefix = tui.Theme.Remove, "-"
	case plugin.OpUpdate:
		style, prefix = tui.Theme.Warn, "↑"
	case plugin.OpPromote:
		style, prefix = tui.Theme.Info, "="
	case plugin.OpDemote:
		style, prefix = tui.Theme.Dim, "~"
	}
	return fmt.Sprintf("  %s  %s\n", style.Render(prefix), tui.Truncate(label, max(1, width-8)))
}

// ──────────────────────────────────────────────
// Internal helpers
// ──────────────────────────────────────────────

func (m *statusDashboardModel) updateList(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return cmd
}

func (m *statusDashboardModel) resizePanes() {
	if tui.Narrow(m.width) {
		w := max(12, m.width-4)
		available := max(4, m.height-15)
		h := available / 2
		m.list.SetWidth(w)
		m.list.SetHeight(h)
		m.viewport.Width = w
		m.viewport.Height = max(3, available-h)
		return
	}
	listWidth := m.width * 30 / 100
	if listWidth < 10 {
		listWidth = 10
	}
	rightWidth := m.width - listWidth - 4
	if rightWidth < 10 {
		rightWidth = 10
	}
	listHeight := max(3, m.height-7)
	if listHeight < 5 {
		listHeight = 5
	}
	m.list.SetWidth(listWidth)
	m.list.SetHeight(listHeight)
	m.viewport.Width = rightWidth
	m.viewport.Height = listHeight
}
