// Package apply provides a Bubble Tea split-pane apply-plan review screen.
// The left pane lists plugins; the right pane shows the add/remove details
// for the selected plugin. The user confirms (y) or cancels (q/ctrl+c).
//
// In selective mode (--select flag), the right pane becomes an interactive
// operation list with checkboxes. Space toggles a single operation, A toggles
// all, Tab switches focus between panes, and Enter proceeds with the checked
// subset. In non-selective mode, the right pane is a read-only viewport with
// a y/n confirmation prompt (Phase 4 behavior).
package apply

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
// Types
// ──────────────────────────────────────────────

// PluginPlan holds the plan result for one plugin in the apply review.
type PluginPlan struct {
	Name     string
	InSync   bool                 // true when the plugin has no changes
	Report   plugin.Report        // drift operations (add/remove/promote)
	Upgrades plugin.UpgradeReport // pending upgrades (OpUpdate only)
}

// checkedOp is a single operation with a checkbox state (Phase 5 selective).
// It implements components.CheckboxItem.
type checkedOp struct {
	op      plugin.Operation
	checked bool
}

func (c checkedOp) FilterValue() string {
	if c.op.Detail != "" {
		return fmt.Sprintf("%s (%s)", c.op.Target, c.op.Detail)
	}
	return c.op.Target
}
func (c checkedOp) Title() string {
	check := "[ ]"
	if c.checked {
		check = tui.Theme.Add.Render("[x]")
	}
	return fmt.Sprintf("%s %s %s", check, c.Prefix(), c.FilterValue())
}
func (c checkedOp) Description() string { return "" }
func (c checkedOp) IsChecked() bool     { return c.checked }
func (c checkedOp) Prefix() string {
	switch c.op.Kind {
	case plugin.OpRemove:
		return "-"
	case plugin.OpUpdate:
		return "↑"
	case plugin.OpPromote:
		return "="
	case plugin.OpDemote:
		return "~"
	default:
		return "+"
	}
}
func (c checkedOp) PrefixStyle() lipgloss.Style {
	switch c.op.Kind {
	case plugin.OpRemove:
		return tui.Theme.Remove
	case plugin.OpUpdate:
		return tui.Theme.Warn
	case plugin.OpPromote:
		return tui.Theme.Info
	case plugin.OpDemote:
		return tui.Theme.Dim
	default:
		return tui.Theme.Add
	}
}

// ──────────────────────────────────────────────
// Key bindings
// ──────────────────────────────────────────────

type applyReviewKeyMap struct {
	tui.CommonKeymap
	Confirm   key.Binding // y — confirm (Phase 4 read-only)
	Toggle    key.Binding // space — toggle current op (Phase 5)
	ToggleAll key.Binding // A — toggle all ops in current plugin (Phase 5)
	Proceed   key.Binding // enter — proceed with checked subset (Phase 5)
	TabFocus  key.Binding // tab — switch focus between panes (Phase 5)
	Detail    key.Binding // tab — focus detail in read-only mode
}

var defaultApplyReviewKeyMap = applyReviewKeyMap{
	CommonKeymap: tui.DefaultCommonKeymap,
	Confirm: key.NewBinding(
		key.WithKeys("y"),
		key.WithHelp("y", "confirm"),
	),
	Toggle: key.NewBinding(
		key.WithKeys(" "),
		key.WithHelp("space", "toggle"),
	),
	ToggleAll: key.NewBinding(
		key.WithKeys("A"),
		key.WithHelp("A", "all"),
	),
	Proceed: key.NewBinding(
		key.WithKeys("enter"),
		key.WithHelp("enter", "proceed"),
	),
	TabFocus: key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "switch"),
	),
	Detail: key.NewBinding(
		key.WithKeys("tab"),
		key.WithHelp("tab", "detail"),
	),
}

// ──────────────────────────────────────────────
// List items
// ──────────────────────────────────────────────

type pluginPlanItem struct {
	plan PluginPlan
}

func (p pluginPlanItem) FilterValue() string { return p.plan.Name }
func (p pluginPlanItem) Title() string {
	if p.plan.InSync && !p.plan.Upgrades.HasUpgrades() {
		return fmt.Sprintf("%-10s %s", p.plan.Name, tui.Theme.Add.Render("in sync"))
	}
	var parts []string
	if !p.plan.InSync {
		parts = append(parts, fmt.Sprintf("%d changes", len(p.plan.Report.Operations)))
	}
	if p.plan.Upgrades.HasUpgrades() {
		parts = append(parts, fmt.Sprintf("%d upgrades", len(p.plan.Upgrades.Operations)))
	}
	return fmt.Sprintf("%-10s %s", p.plan.Name, tui.Theme.Warn.Render(strings.Join(parts, " · ")))
}
func (p pluginPlanItem) Description() string { return "" }

// ──────────────────────────────────────────────
// Checkbox delegate (Phase 5) — uses shared components.CheckboxDelegate
// ──────────────────────────────────────────────

// ──────────────────────────────────────────────
// Model
// ──────────────────────────────────────────────

// ApplyReview is the exported Bubble Tea model.
type ApplyReview struct {
	*applyReviewModel
}

type applyReviewModel struct {
	keymap      applyReviewKeyMap
	plans       []PluginPlan
	list        list.Model
	viewport    viewport.Model
	configPath  string
	dryRun      bool
	willUpgrade bool

	done      bool
	cancelled bool
	confirmed bool

	width         int
	height        int
	detailFocused bool

	// Phase 5: selective apply
	selective     bool                        // true when --select is passed
	opItems       []checkedOp                 // current plugin's operations with checkboxes
	opList        list.Model                  // interactive operation list (replaces viewport when selective)
	opDelegate    components.CheckboxDelegate // shared delegate for opList
	checkedOps    map[int]map[string]bool     // per-plugin checked state by "kind:target"
	focusRight    bool                        // false = left pane (plugin list), true = right pane (op list)
	filteredPlans []PluginPlan                // filtered plans with only checked ops
	statusMessage string                      // transient feedback shown for one frame
}

// ──────────────────────────────────────────────
// Constructor
// ──────────────────────────────────────────────

// NewApplyReview creates an apply-plan review TUI with the given config path,
// plugin plans, dry-run flag, whether upgrades will be run, and whether
// selective mode (interactive checkboxes) should be enabled.
//
// When selective is false, the right pane is a read-only viewport with a
// y/n confirm prompt (Phase 4 behavior). When selective is true, the right
// pane is an interactive operation list with checkboxes.
func NewApplyReview(configPath string, plans []PluginPlan, dryRun bool, willUpgrade bool, selective bool) *ApplyReview {
	items := make([]list.Item, len(plans))
	for i, p := range plans {
		items[i] = pluginPlanItem{plan: p}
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

	m := &applyReviewModel{
		keymap:      defaultApplyReviewKeyMap,
		plans:       plans,
		list:        l,
		viewport:    vp,
		configPath:  configPath,
		dryRun:      dryRun,
		willUpgrade: willUpgrade,
		selective:   selective,
	}

	if selective {
		m.checkedOps = make(map[int]map[string]bool)
		m.opDelegate = components.CheckboxDelegate{
			SelectedStyle:   tui.Theme.Selected.Background(lipgloss.AdaptiveColor{Light: "#e8f0e5", Dark: "#26352b"}).Padding(0, 1),
			UnselectedStyle: lipgloss.NewStyle(),
			CheckedStyle:    tui.Theme.Add,
		}

		m.opList = list.New([]list.Item{}, m.opDelegate, 50, 20)
		m.opList.SetShowTitle(false)
		m.opList.SetShowStatusBar(false)
		m.opList.SetShowHelp(false)
		m.opList.SetShowFilter(false)
		m.opList.SetFilteringEnabled(false)
		m.opList.SetShowPagination(false)

		// Build from first plugin
		if len(plans) > 0 {
			m.rebuildOpItemsForPlugin(0)
		}
	}

	// Load first plugin's details
	if len(plans) > 0 {
		m.updateViewport(0)
	}

	return &ApplyReview{applyReviewModel: m}
}

// ──────────────────────────────────────────────
// Accessors
// ──────────────────────────────────────────────

// Cancelled returns true if the user quit without confirming.
func (m *applyReviewModel) Cancelled() bool { return m.cancelled }

// Confirmed returns true if the user confirmed (y or enter with selection).
func (m *applyReviewModel) Confirmed() bool { return m.confirmed }

// FilteredPlans returns the filtered subset of plans with only checked operations.
// Valid only after Confirmed() is true in selective mode.
func (m *applyReviewModel) FilteredPlans() []PluginPlan { return m.filteredPlans }

// ──────────────────────────────────────────────
// tea.Model interface
// ──────────────────────────────────────────────

func (m *applyReviewModel) Init() tea.Cmd { return nil }

func (m *applyReviewModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.done {
		return m, nil
	}

	m.statusMessage = ""

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		oldWidth := m.viewport.Width
		offset := m.viewport.YOffset
		m.width = msg.Width
		m.height = msg.Height
		m.resizePanes()
		if !m.selective && m.viewport.Width != oldWidth {
			m.updateViewport(m.planIndex(m.selectedPlanName()))
			m.viewport.SetYOffset(offset)
		}
		return m, nil

	case tea.KeyMsg:
		if msg.String() == "ctrl+c" {
			m.done = true
			m.cancelled = true
			return m, tea.Quit
		}
		if m.list.SettingFilter() || (m.list.IsFiltered() && msg.String() == "esc") {
			before := m.selectedPlanName()
			cmd := m.updateList(msg)
			m.syncSelectedPlan(before)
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
		// Quit — always available
		if key.Matches(msg, m.keymap.Quit) {
			m.done = true
			m.cancelled = true
			return m, tea.Quit
		}
		if key.Matches(msg, m.list.KeyMap.Filter) {
			before := m.selectedPlanName()
			cmd := m.updateList(msg)
			m.syncSelectedPlan(before)
			return m, cmd
		}

		if m.selective {
			return m.updateSelective(msg)
		}

		// Non-selective (Phase 4) path
		if key.Matches(msg, m.keymap.Confirm) {
			m.done = true
			m.confirmed = true
			return m, tea.Quit
		}
		if key.Matches(msg, m.keymap.Detail) {
			m.detailFocused = !m.detailFocused
			return m, nil
		}
		if m.detailFocused {
			var cmd tea.Cmd
			m.viewport, cmd = m.viewport.Update(msg)
			return m, cmd
		}

		// Delegate navigation to list
		before := m.selectedPlanName()
		cmd := m.updateList(msg)
		m.syncSelectedPlan(before)
		return m, cmd

	default:
		if m.selective && m.focusRight {
			var cmd tea.Cmd
			m.opList, cmd = m.opList.Update(msg)
			return m, cmd
		}
		before := m.selectedPlanName()
		cmd := m.updateList(msg)
		m.syncSelectedPlan(before)
		return m, cmd
	}
}

// updateSelective handles key messages in selective mode.
func (m *applyReviewModel) updateSelective(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	// Tab switches focus
	if key.Matches(msg, m.keymap.TabFocus) {
		m.focusRight = !m.focusRight
		return m, nil
	}

	if m.focusRight {
		// ── Right pane (op list) focused ──
		switch {
		case key.Matches(msg, m.keymap.Toggle):
			// Space: toggle current op
			idx := m.opList.Index()
			if idx < 0 || idx >= len(m.opItems) {
				return m, nil
			}
			pluginIdx := m.planIndex(m.selectedPlanName())
			if pluginIdx < 0 {
				return m, nil
			}
			m.opItems[idx].checked = !m.opItems[idx].checked
			// Persist to checkedOps
			op := m.opItems[idx].op
			key := opKey(op)
			if m.checkedOps[pluginIdx] == nil {
				m.checkedOps[pluginIdx] = make(map[string]bool)
			}
			m.checkedOps[pluginIdx][key] = m.opItems[idx].checked
			m.refreshOpList()
			return m, nil

		case key.Matches(msg, m.keymap.ToggleAll):
			// A: toggle all ops in current plugin
			allChecked := m.currentPluginOpsChecked()
			pluginIdx := m.planIndex(m.selectedPlanName())
			if pluginIdx < 0 {
				return m, nil
			}
			for i := range m.opItems {
				m.opItems[i].checked = !allChecked
			}
			if m.checkedOps[pluginIdx] == nil {
				m.checkedOps[pluginIdx] = make(map[string]bool)
			}
			for _, item := range m.opItems {
				key := opKey(item.op)
				m.checkedOps[pluginIdx][key] = item.checked
			}
			m.refreshOpList()
			return m, nil

		case key.Matches(msg, m.keymap.Proceed):
			return m.proceedSelective()

		default:
			// Delegate navigation to op list
			var cmd tea.Cmd
			m.opList, cmd = m.opList.Update(msg)
			return m, cmd
		}
	}

	// ── Left pane (plugin list) focused ──
	// Ignore right-pane-only keys
	if key.Matches(msg, m.keymap.Proceed) {
		return m.proceedSelective()
	}
	if key.Matches(msg, m.keymap.Toggle) || key.Matches(msg, m.keymap.ToggleAll) {
		return m, nil
	}
	oldName := m.selectedPlanName()
	cmd := m.updateList(msg)
	if oldName != m.selectedPlanName() {
		m.syncSelectedPlan(oldName)
	}
	return m, cmd
}

func (m *applyReviewModel) proceedSelective() (tea.Model, tea.Cmd) {
	if !m.hasAnyChecked() && !m.hasUpgrades() {
		if _, total := m.selectionCounts(); total == 0 {
			m.statusMessage = "no selectable changes — press q to quit"
		} else {
			m.statusMessage = "nothing selected — select a change first"
		}
		return m, nil
	}
	m.buildFilteredPlans()
	m.done = true
	m.confirmed = true
	return m, tea.Quit
}

func (m *applyReviewModel) View() string {
	if m.done {
		return ""
	}

	// Header
	header := m.headerView()

	// Stack panes at narrow widths; a cramped split is harder to scan than a
	// short vertical review.
	listWidth := m.width * 30 / 100
	rightWidth := m.width - listWidth - 4

	listView := m.list.View()
	pluginTitle := "Plugins"
	if m.list.SettingFilter() || m.list.FilterValue() != "" {
		pluginTitle += "  /" + tui.Truncate(m.list.FilterValue(), max(1, listWidth-12))
	}

	var rightView string
	if m.selective {
		rightView = m.selectiveRightView()
	} else {
		rightView = m.viewport.View()
	}

	var content string
	rightFocused := (m.selective && m.focusRight) || (!m.selective && m.detailFocused)
	leftFrame, rightFrame := tui.Theme.Border, tui.Theme.Border
	if !rightFocused {
		leftFrame = tui.Theme.FocusedBorder
	} else {
		rightFrame = tui.Theme.FocusedBorder
	}
	if tui.Narrow(m.width) {
		content = leftFrame.Width(max(12, m.width-2)).Render(tui.Theme.PaneTitle.Render(m.paneTitle(pluginTitle, !rightFocused))+"\n"+listView) + "\n" +
			rightFrame.Width(max(12, m.width-2)).Render(tui.Theme.PaneTitle.Render(m.paneTitle(m.rightPaneTitle(), rightFocused))+"\n"+rightView)
	} else {
		content = lipgloss.JoinHorizontal(lipgloss.Top,
			leftFrame.Width(listWidth).Render(tui.Theme.PaneTitle.Render(m.paneTitle(pluginTitle, !rightFocused))+"\n"+listView),
			rightFrame.Width(rightWidth).Render(tui.Theme.PaneTitle.Render(m.paneTitle(m.rightPaneTitle(), rightFocused))+"\n"+rightView))
	}

	// Footer
	var footer string
	if m.selective {
		selected, total := m.selectionCounts()
		enter := "proceed"
		if selected == 0 && total == 0 && !m.hasUpgrades() {
			enter = "no changes"
		} else if selected == 0 && total > 0 && !m.hasUpgrades() {
			enter = "select first"
		} else if selected == 0 && m.hasUpgrades() {
			enter = "confirm upgrades"
		}
		help := []components.HelpBinding{
			{Key: "space", Desc: "toggle"},
			{Key: "A", Desc: "all"},
			{Key: "tab", Desc: "switch"},
			{Key: "enter", Desc: enter},
			{Key: "q", Desc: "abort"},
		}
		if tui.Narrow(m.width) {
			help = []components.HelpBinding{
				{Key: "space", Desc: "toggle"},
				{Key: "tab", Desc: "switch"},
				{Key: "enter", Desc: enter},
				{Key: "q", Desc: "abort"},
			}
		}
		if m.width >= 68 && m.width <= 72 {
			help = []components.HelpBinding{
				{Key: "space", Desc: "toggle"}, {Key: "tab", Desc: "focus"},
				{Key: "enter", Desc: enter}, {Key: "q", Desc: "quit"},
			}
		}
		footer = components.NewHelpBar(help...).ViewWidth(m.width)
	} else {
		help := []components.HelpBinding{
			components.HelpBinding{Key: "y", Desc: "confirm"},
			components.HelpBinding{Key: "q", Desc: "abort"},
			components.HelpBinding{Key: "tab", Desc: "detail"},
			components.HelpBinding{Key: "↑↓", Desc: "navigate"},
		}
		if m.width >= 68 && m.width <= 72 {
			help = []components.HelpBinding{
				{Key: "y", Desc: "yes"}, {Key: "q", Desc: "quit"},
				{Key: "tab", Desc: "detail"}, {Key: "↑↓", Desc: "move"},
			}
		}
		footer = components.NewHelpBar(help...).ViewWidth(m.width)
	}

	status := ""
	if m.selective && m.statusMessage == "" {
		selected, _ := m.selectionCounts()
		if selected == 0 && m.hasUpgrades() {
			status = "\n" + tui.Theme.Dim.Render(tui.Truncate("upgrades will run (0 selected)", max(1, m.width-4)))
		}
	}
	if m.statusMessage != "" {
		status = "\n" + tui.Theme.Warn.Render(m.statusMessage)
	}

	return fitHeight(header+"\n"+content+"\n\n"+footer+status, m.height)
}

func fitHeight(rendered string, height int) string {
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

// ──────────────────────────────────────────────
// Internal helpers
// ──────────────────────────────────────────────

func (m *applyReviewModel) headerView() string {
	// Count totals
	var totalChanges int
	changedPlugins := 0
	var totalUpgrades int
	for _, p := range m.plans {
		if !p.InSync {
			changedPlugins++
			totalChanges += len(p.Report.Operations)
		}
		totalUpgrades += len(p.Upgrades.Operations)
	}

	title := tui.Theme.Title.Render("Apply Review")
	configInfo := tui.Theme.Dim.Render(fmt.Sprintf("config: %s", tui.Truncate(m.configPath, max(20, m.width-24))))

	var summary string
	if m.dryRun {
		summary = tui.Theme.Chip.Render("dry-run — no changes will be applied")
	} else {
		var parts []string
		if m.willUpgrade {
			parts = append(parts, "will upgrade")
		}
		if totalUpgrades > 0 {
			parts = append(parts, fmt.Sprintf("%d upgrades available", totalUpgrades))
		}
		if totalChanges > 0 {
			pluginWord := "plugins"
			if changedPlugins == 1 {
				pluginWord = "plugin"
			}
			parts = append(parts, fmt.Sprintf("%d changes across %d %s", totalChanges, changedPlugins, pluginWord))
		}
		if len(parts) > 0 {
			summary = tui.Theme.Chip.Render(strings.Join(parts, " · "))
		} else {
			summary = tui.Theme.Chip.Render("system matches declaration")
		}
	}
	if m.selective {
		selected, total := m.selectionCounts()
		if selected == 0 && m.hasUpgrades() {
			summary = tui.Theme.Chip.Render(fmt.Sprintf("%d/%d selected", selected, total)) +
				" " + summary + " " + tui.Theme.Warn.Render("upgrades will run")
		} else {
			summary = tui.Theme.Chip.Render(fmt.Sprintf("%d/%d selected", selected, total)) +
				" " + summary + " " + tui.Theme.Chip.Render("SELECTIVE")
		}
	}

	return fmt.Sprintf("%s\n%s\n%s", title, configInfo, tui.Truncate(summary, max(1, m.width)))
}

func (m *applyReviewModel) rightPaneTitle() string {
	if m.selective {
		if n := m.selectedUpgradeCount(); n > 0 {
			viewLines := lipgloss.Height(strings.TrimRight(m.opList.View(), " \n"))
			hidden := max(0, n-max(0, m.opList.Height()-viewLines-1))
			return fmt.Sprintf("Operations · %d upgrades (run separately; %d hidden)", n, hidden)
		}
		return "Operations"
	}
	return "Plan detail"
}

func (m *applyReviewModel) paneTitle(title string, focused bool) string {
	if focused {
		return title + " [focus]"
	}
	return title
}

func (m *applyReviewModel) updateViewport(idx int) {
	if idx < 0 || idx >= len(m.plans) {
		return
	}

	p := m.plans[idx]
	var b strings.Builder

	// Plugin name header
	b.WriteString(tui.Theme.Title.Render(p.Name))
	b.WriteString("\n")
	b.WriteString(strings.Repeat("─", 40))
	b.WriteString("\n\n")

	if p.InSync && !p.Upgrades.HasUpgrades() {
		b.WriteString(tui.Theme.Add.Render("in sync — no changes"))
		m.viewport.SetContent(b.String())
		m.viewport.GotoTop()
		return
	}

	// Group by kind: adds, promotes, removes, then upgrades.
	var adds, promotes, removes, upgrades []plugin.Operation
	for _, op := range p.Report.Operations {
		switch op.Kind {
		case plugin.OpAdd:
			adds = append(adds, op)
		case plugin.OpPromote:
			promotes = append(promotes, op)
		default:
			removes = append(removes, op)
		}
	}
	upgrades = append(upgrades, p.Upgrades.Operations...)

	if len(adds) > 0 {
		b.WriteString(tui.Theme.Add.Render(fmt.Sprintf("+ adds (%d)", len(adds))))
		b.WriteString("\n")
		for _, op := range adds {
			label := op.Target
			if op.Detail != "" {
				label = fmt.Sprintf("%s (%s)", op.Target, op.Detail)
			}
			b.WriteString("  ")
			b.WriteString(label)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	if len(promotes) > 0 {
		b.WriteString(tui.Theme.Info.Render(fmt.Sprintf("= promotes (%d)", len(promotes))))
		b.WriteString("\n")
		for _, op := range promotes {
			label := op.Target
			if op.Detail != "" {
				label = fmt.Sprintf("%s (%s)", op.Target, op.Detail)
			}
			b.WriteString("  ")
			b.WriteString(label)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	if len(removes) > 0 {
		b.WriteString(tui.Theme.Remove.Render(fmt.Sprintf("- removes (%d, destructive)", len(removes))))
		b.WriteString("\n")
		for _, op := range removes {
			label := op.Target
			if op.Detail != "" {
				label = fmt.Sprintf("%s (%s)", op.Target, op.Detail)
			}
			b.WriteString("  ")
			b.WriteString(label)
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}

	if len(upgrades) > 0 {
		b.WriteString(tui.Theme.Warn.Render(fmt.Sprintf("↑ upgrades (%d)", len(upgrades))))
		b.WriteString("\n")
		for _, op := range upgrades {
			label := op.Target
			if op.Detail != "" {
				label = fmt.Sprintf("%s  %s", op.Target, op.Detail)
			}
			b.WriteString("  ")
			b.WriteString(label)
			b.WriteString("\n")
		}
	}

	m.viewport.SetContent(b.String())
	m.viewport.GotoTop()
}

func (m *applyReviewModel) selectiveRightView() string {
	view := strings.TrimRight(m.opList.View(), " \n")
	height := max(1, m.opList.Height())
	idx := m.selectedPlanIndex()
	if idx < 0 && m.list.FilterValue() == "" && len(m.plans) > 0 {
		idx = 0
	}
	if idx < 0 || idx >= len(m.plans) || len(m.plans[idx].Upgrades.Operations) == 0 {
		lines := strings.Split(view, "\n")
		for len(lines) < height {
			lines = append(lines, "")
		}
		return strings.Join(lines, "\n")
	}
	operations := m.plans[idx].Upgrades.Operations
	lines := strings.Split(view, "\n")
	if len(lines) >= height {
		return view
	}
	remaining := height - len(lines) - 1
	shown := min(len(operations), max(0, remaining))
	hidden := len(operations) - shown
	summary := fmt.Sprintf("upgrades (%d): %d shown, %d hidden",
		len(operations), shown, hidden)
	availableWidth := max(1, m.opList.Width())
	lines = append(lines, tui.Truncate(summary, availableWidth))
	for _, op := range operations[:shown] {
		label := op.Target
		if op.Detail != "" {
			label += "  " + op.Detail
		}
		lines = append(lines, tui.Truncate("  ↑ "+label, availableWidth))
	}
	return strings.Join(lines, "\n")
}

func (m *applyReviewModel) selectedPlanIndex() int {
	if name := m.selectedPlanName(); name != "" {
		return m.planIndex(name)
	}
	if m.list.SettingFilter() || m.list.FilterValue() != "" {
		return -1
	}
	idx := m.list.GlobalIndex()
	if idx >= 0 && idx < len(m.plans) {
		return idx
	}
	if len(m.plans) > 0 {
		return 0
	}
	return -1
}

func (m *applyReviewModel) selectedUpgradeCount() int {
	idx := m.selectedPlanIndex()
	if idx < 0 || idx >= len(m.plans) {
		return 0
	}
	return len(m.plans[idx].Upgrades.Operations)
}

func (m *applyReviewModel) updateList(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	m.list, cmd = m.list.Update(msg)
	return cmd
}

func (m *applyReviewModel) selectedPlanName() string {
	item, ok := m.list.SelectedItem().(pluginPlanItem)
	if ok {
		return item.plan.Name
	}
	idx := m.list.GlobalIndex()
	if idx >= 0 && idx < len(m.plans) {
		if len(m.list.VisibleItems()) == 0 {
			return ""
		}
		return m.plans[idx].Name
	}
	if !m.list.IsFiltered() && !m.list.SettingFilter() && len(m.plans) > 0 {
		return m.plans[0].Name
	}
	return ""
}

func (m *applyReviewModel) planIndex(name string) int {
	for i, p := range m.plans {
		if p.Name == name {
			return i
		}
	}
	return -1
}

func (m *applyReviewModel) syncSelectedPlan(previous string) {
	name := m.selectedPlanName()
	if name == previous && name != "" {
		return
	}
	idx := m.planIndex(name)
	if idx < 0 {
		if m.selective {
			m.opItems = nil
			m.opList.SetItems(nil)
		}
		m.viewport.SetContent("")
		m.viewport.GotoTop()
		return
	}
	if m.selective {
		m.rebuildOpItemsForPlugin(idx)
	}
	m.updateViewport(idx)
}

func (m *applyReviewModel) resizePanes() {
	if tui.Narrow(m.width) {
		w := max(12, m.width-4)
		available := max(3, m.height-19)
		h := available / 2
		m.list.SetWidth(w)
		m.list.SetHeight(h)
		if m.selective {
			m.opList.SetWidth(w)
			m.opList.SetHeight(max(1, available-h))
		} else {
			m.viewport.Width = w
			m.viewport.Height = max(3, available-h)
		}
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
	listHeight := max(3, m.height-9)
	m.list.SetWidth(listWidth)
	m.list.SetHeight(listHeight)
	if m.selective {
		m.opList.SetWidth(rightWidth)
		m.opList.SetHeight(listHeight)
	} else {
		m.viewport.Width = rightWidth
		m.viewport.Height = listHeight
	}
}

// opKey creates a deterministic composite key for an operation within a plugin.
// Format: "kind:target" — unique within a single plugin since Target is a
// package name and Kind is the op category.
func opKey(op plugin.Operation) string {
	return fmt.Sprintf("%d:%s", op.Kind, op.Target)
}

// ──────────────────────────────────────────────
// Selective mode helpers (Phase 5)
// ──────────────────────────────────────────────

// rebuildOpItemsForPlugin populates m.opItems from the given plugin index
// and refreshes the opList. Checked state is restored from m.checkedOps.
func (m *applyReviewModel) rebuildOpItemsForPlugin(pluginIdx int) {
	if pluginIdx < 0 || pluginIdx >= len(m.plans) {
		return
	}
	p := m.plans[pluginIdx]
	if p.InSync && !p.Upgrades.HasUpgrades() {
		m.opItems = []checkedOp{}
		m.opList.SetItems([]list.Item{})
		return
	}

	// Upgrades are run separately and remain informational in selective mode.
	allOps := p.Report.Operations

	m.opItems = make([]checkedOp, len(allOps))
	for i, op := range allOps {
		key := opKey(op)
		checked := true // default: checked
		if m.checkedOps[pluginIdx] != nil {
			if val, ok := m.checkedOps[pluginIdx][key]; ok {
				checked = val
			}
		}
		m.opItems[i] = checkedOp{op: op, checked: checked}
	}
	m.refreshOpList()
}

// refreshOpList syncs m.opItems into the list.Model.
func (m *applyReviewModel) refreshOpList() {
	items := make([]list.Item, len(m.opItems))
	for i, co := range m.opItems {
		items[i] = co
	}
	m.opList.SetItems(items)
}

// currentPluginOpsChecked returns true when every op in m.opItems is checked.
func (m *applyReviewModel) currentPluginOpsChecked() bool {
	for _, item := range m.opItems {
		if !item.checked {
			return false
		}
	}
	return true
}

func (m *applyReviewModel) selectionCounts() (selected, total int) {
	for pi, p := range m.plans {
		for _, op := range p.Report.Operations {
			total++
			checked := true
			if values := m.checkedOps[pi]; values != nil {
				if value, ok := values[opKey(op)]; ok {
					checked = value
				}
			}
			if checked {
				selected++
			}
		}
	}
	return selected, total
}

func (m *applyReviewModel) hasUpgrades() bool {
	for _, p := range m.plans {
		if len(p.Upgrades.Operations) > 0 {
			return true
		}
	}
	return false
}

// hasAnyChecked returns true when at least one operation is checked across all plugins.
// It mirrors the default-checked semantics of buildFilteredPlans: an operation is
// considered checked if it is not yet present in checkedOps (default) or is explicitly true.
func (m *applyReviewModel) hasAnyChecked() bool {
	for pi, p := range m.plans {
		// Check drift ops
		for _, op := range p.Report.Operations {
			key := opKey(op)
			if m.checkedOps[pi] != nil {
				if checked, ok := m.checkedOps[pi][key]; ok {
					if checked {
						return true
					}
					continue
				}
			}
			// Not stored in map yet — default to checked
			return true
		}
	}
	return false
}

// buildFilteredPlans constructs m.filteredPlans from m.plans using the
// per-operation checked state stored in m.checkedOps. In-sync plugins
// are passed through unchanged. Out-of-sync plugins only include their
// checked drift operations. Upgrade operations are informational only and
// are not included in the filtered Report (they don't flow into Apply).
func (m *applyReviewModel) buildFilteredPlans() {
	m.filteredPlans = make([]PluginPlan, 0, len(m.plans))
	for pi, p := range m.plans {
		if p.InSync {
			m.filteredPlans = append(m.filteredPlans, p)
			continue
		}

		var checkedOps []plugin.Operation
		for _, op := range p.Report.Operations {
			key := opKey(op)
			if m.checkedOps[pi] != nil {
				if checked, ok := m.checkedOps[pi][key]; ok {
					if checked {
						checkedOps = append(checkedOps, op)
					}
					continue
				}
			}
			// Not stored in map yet — default to checked
			checkedOps = append(checkedOps, op)
		}

		fp := PluginPlan{
			Name:     p.Name,
			InSync:   len(checkedOps) == 0,
			Report:   plugin.Report{Operations: checkedOps},
			Upgrades: p.Upgrades,
		}
		m.filteredPlans = append(m.filteredPlans, fp)
	}
}
