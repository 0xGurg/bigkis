package apply

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/0xGurg/bigkis/internal/plugin"
)

// ──────────────────────────────────────────────
// Test helpers
// ──────────────────────────────────────────────

func newTestReview() *applyReviewModel {
	plans := []PluginPlan{
		{Name: "pacman", InSync: false, Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "vim"},
			{Kind: plugin.OpRemove, Target: "nano"},
		}}},
		{Name: "aur", InSync: true, Report: plugin.Report{}},
	}
	r := NewApplyReview("/etc/bigkis/system.toml", plans, false, true, false)
	return r.applyReviewModel
}

func newTestReviewSelective() *applyReviewModel {
	plans := []PluginPlan{
		{Name: "pacman", InSync: false, Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "vim"},
			{Kind: plugin.OpRemove, Target: "nano"},
		}}},
		{Name: "aur", InSync: true, Report: plugin.Report{}},
	}
	r := NewApplyReview("/etc/bigkis/system.toml", plans, false, true, true)
	return r.applyReviewModel
}

func deliverApplyCmd(m *applyReviewModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, child := range batch {
			deliverApplyCmd(m, child)
		}
		return
	}
	m.Update(msg)
}

// ──────────────────────────────────────────────
// Existing tests (Phase 4)
// ──────────────────────────────────────────────

func TestApplyReview_QuitCancels(t *testing.T) {
	m := newTestReview()

	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd == nil {
		t.Fatal("expected Quit command")
	}
	mm := model.(*applyReviewModel)
	if !mm.done {
		t.Error("expected done after quit")
	}
	if !mm.cancelled {
		t.Error("expected cancelled after quit")
	}
	if mm.confirmed {
		t.Error("expected not confirmed after quit")
	}
}

func TestApplyReview_ConfirmProceeds(t *testing.T) {
	m := newTestReview()

	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	if cmd == nil {
		t.Fatal("expected Quit command after confirm")
	}
	mm := model.(*applyReviewModel)
	if !mm.done {
		t.Error("expected done after confirm")
	}
	if !mm.confirmed {
		t.Error("expected confirmed after y")
	}
	if mm.cancelled {
		t.Error("expected cancelled=false after confirm")
	}
}

func TestApplyReview_ViewShowsHeader(t *testing.T) {
	m := newTestReview()
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "Apply Review") {
		t.Errorf("View() should contain header 'Apply Review'; got:\n%s", v)
	}
}

func TestApplyReview_ViewShowsConfigPath(t *testing.T) {
	m := newTestReview()
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "/etc/bigkis/system.toml") {
		t.Errorf("View() should contain config path; got:\n%s", v)
	}
}

func TestApplyReview_ViewShowsChanges(t *testing.T) {
	m := newTestReview()
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "changes") {
		t.Errorf("View() should contain 'changes'; got:\n%s", v)
	}
}

func TestApplyReview_DetailFocusAndScroll(t *testing.T) {
	m := newTestReview()
	m.width, m.height = 100, 30
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if !m.detailFocused {
		t.Fatal("tab should focus read-only detail")
	}
	m.viewport.SetContent(strings.Repeat("detail\n", 50))
	before := m.viewport.YOffset
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.viewport.YOffset <= before {
		t.Fatal("focused detail should scroll with down")
	}
}

func TestApplyReview_FilterFromDetailFocus(t *testing.T) {
	m := newTestReview()
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !m.list.SettingFilter() {
		t.Fatal("slash should enter plugin filtering from detail focus")
	}
}

func TestApplyReview_HeightResizePreservesScroll(t *testing.T) {
	m := newTestReview()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.viewport.SetContent(strings.Repeat("detail\n", 80))
	m.viewport.GotoBottom()
	before := m.viewport.YOffset
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	if m.viewport.YOffset != before {
		t.Fatalf("height-only resize changed scroll: before=%d after=%d", before, m.viewport.YOffset)
	}
}

func TestApplyReview_EmptySelectivePlanRenders(t *testing.T) {
	m := NewApplyReview("/etc/bigkis/system.toml", nil, false, true, true).applyReviewModel
	m.width, m.height = 80, 24
	if got := m.View(); got == "" {
		t.Fatal("empty selective plan should render without panic")
	}
}

func TestApplyReview_SparseSelectivePanePads(t *testing.T) {
	m := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{Name: "pacman", InSync: true}}, false, false, true).applyReviewModel
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if got, want := len(strings.Split(m.selectiveRightView(), "\n")), m.opList.Height(); got != want {
		t.Fatalf("sparse right pane has %d lines, want %d", got, want)
	}
}

func TestApplyReview_EnterWorksFromLeftPane(t *testing.T) {
	m := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{Name: "pacman", Report: plugin.Report{Operations: []plugin.Operation{{Kind: plugin.OpAdd, Target: "vim"}}}}}, false, false, true).applyReviewModel
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	model, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !model.(*applyReviewModel).Confirmed() {
		t.Fatal("Enter should proceed from the left pane")
	}
}

func TestApplyReview_CompactWidthsStayBounded(t *testing.T) {
	for _, width := range []int{68, 70, 72} {
		m := newTestReview()
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		if lines := strings.Split(m.View(), "\n"); len(lines) > 24 {
			t.Fatalf("%dx24 rendered %d lines", width, len(lines))
		}
	}
}

func TestApplyReview_LongUpgradeLabelUsesPaneWidth(t *testing.T) {
	m := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{Name: "pacman", Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{{Kind: plugin.OpUpdate, Target: strings.Repeat("upgrade-", 20)}}}}}, false, true, true).applyReviewModel
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for _, line := range strings.Split(m.selectiveRightView(), "\n") {
		if lipgloss.Width(line) > m.opList.Width() {
			t.Fatalf("upgrade row width %d exceeds pane width %d", lipgloss.Width(line), m.opList.Width())
		}
	}
}

func TestApplyReview_EnterHintMatchesEmptyStates(t *testing.T) {
	upgrades := []plugin.Operation{{Kind: plugin.OpUpdate, Target: "linux"}}
	withUpgrades := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{Name: "pacman", Upgrades: plugin.UpgradeReport{Operations: upgrades}}}, false, true, true).applyReviewModel
	withUpgrades.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(withUpgrades.View(), "confirm upgrades") {
		t.Fatal("upgrade-only review should advertise confirm upgrades")
	}
	model, _ := withUpgrades.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !model.(*applyReviewModel).Confirmed() {
		t.Fatal("Enter should confirm pending upgrades")
	}

	empty := NewApplyReview("/etc/bigkis/system.toml", nil, false, false, true).applyReviewModel
	empty.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !strings.Contains(empty.View(), "no changes") {
		t.Fatal("empty review should advertise that there are no changes")
	}
	model, _ = empty.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if model.(*applyReviewModel).Confirmed() {
		t.Fatal("empty review must not confirm")
	}
}

func TestApplyReview_DryRunChipSurvivesZeroSelection(t *testing.T) {
	m := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{Name: "pacman", Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{{Kind: plugin.OpUpdate, Target: "linux"}}}}}, true, true, true).applyReviewModel
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	v := m.View()
	if !strings.Contains(v, "dry-run") || !strings.Contains(v, "0/0 selected") {
		t.Fatalf("dry-run indication was lost:\n%s", v)
	}
}

func TestApplyReview_HeightBounds(t *testing.T) {
	for _, size := range []struct{ width, height int }{{40, 15}, {60, 16}, {80, 12}, {120, 11}} {
		m := newTestReview()
		m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		if got := len(strings.Split(m.View(), "\n")); got > size.height {
			t.Fatalf("%dx%d rendered %d rows", size.width, size.height, got)
		}
	}
}

func TestApplyReview_SelectedCountAndDestructiveGroup(t *testing.T) {
	m := newTestReviewSelective()
	m.width, m.height = 100, 30
	v := m.View()
	if !strings.Contains(v, "2/2 selected") {
		t.Fatalf("review should show selection summary:\n%s", v)
	}
	plain := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{
		Name: "pacman", Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpRemove, Target: "nano"},
		}},
	}}, false, false, false).applyReviewModel
	plain.width, plain.height = 100, 30
	if !strings.Contains(plain.View(), "destructive") {
		t.Fatalf("review should label removals destructive:\n%s", plain.View())
	}
}

func TestApplyReview_UpgradesRemainSeparateFromSelection(t *testing.T) {
	m := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{
		Name: "pacman",
		Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "vim"},
		}},
		Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{
			{Kind: plugin.OpUpdate, Target: "linux"},
		}},
	}}, false, true, true).applyReviewModel
	m.width, m.height = 80, 24
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.checkedOps[0] = map[string]bool{opKey(m.plans[0].Report.Operations[0]): false}
	m.focusRight = true
	if m.hasAnyChecked() || !strings.Contains(m.View(), "upgrades will run") {
		t.Fatalf("unchecked drift should be distinct from upgrades:\n%s", m.View())
	}
	model, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !model.(*applyReviewModel).Confirmed() {
		t.Fatal("upgrades should remain confirmable when drift is unchecked")
	}
}

func TestApplyReview_UpgradeOnlyHasNoSelectableCount(t *testing.T) {
	m := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{
		Name: "pacman", InSync: true,
		Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{
			{Kind: plugin.OpUpdate, Target: "linux"},
		}},
	}}, false, true, true).applyReviewModel
	m.width, m.height = 80, 24
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if m.hasAnyChecked() || !strings.Contains(m.View(), "0/0 selected") {
		t.Fatalf("upgrade-only plan should have no selectable changes:\n%s", m.View())
	}
}

func TestApplyReview_LongOperationsFitSmallTerminals(t *testing.T) {
	m := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{
		Name: "pacman", Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: strings.Repeat("very-long-package-name-", 6)},
			{Kind: plugin.OpRemove, Target: strings.Repeat("old-package-", 8)},
		}},
	}}, false, false, false).applyReviewModel
	for _, size := range []struct{ width, height int }{{40, 20}, {60, 24}} {
		m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		for _, line := range strings.Split(m.View(), "\n") {
			if lipgloss.Width(line) > size.width {
				t.Fatalf("%dx%d rendered %d columns: %q", size.width, size.height,
					lipgloss.Width(line), line)
			}
		}
	}
}

func TestApplyReview_ListNavigationUpdatesViewport(t *testing.T) {
	m := newTestReview()
	m.width = 100
	m.height = 30

	// Initially at index 0 (pacman with changes), viewport should show vim and nano
	v0 := m.viewport.View()
	if !strings.Contains(v0, "vim") || !strings.Contains(v0, "nano") {
		t.Errorf("initial viewport should show pacman details; got:\n%s", v0)
	}

	// Navigate down to index 1 (aur in sync)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'j'}})

	v1 := m.viewport.View()
	if !strings.Contains(v1, "in sync") {
		t.Errorf("viewport after navigation should show 'in sync' for aur; got:\n%s", v1)
	}
}

func TestPluginPlanItem_Title_Changes(t *testing.T) {
	item := pluginPlanItem{
		plan: PluginPlan{
			Name:   "pacman",
			InSync: false,
			Report: plugin.Report{Operations: []plugin.Operation{
				{Kind: plugin.OpAdd, Target: "vim"},
			}},
		},
	}
	title := item.Title()
	if !strings.Contains(title, "1 changes") {
		t.Errorf("Title for changed plugin should show '1 changes'; got %q", title)
	}
}

func TestPluginPlanItem_Title_InSync(t *testing.T) {
	item := pluginPlanItem{
		plan: PluginPlan{
			Name:   "aur",
			InSync: true,
			Report: plugin.Report{},
		},
	}
	title := item.Title()
	if !strings.Contains(title, "in sync") {
		t.Errorf("Title for in-sync plugin should contain 'in sync'; got %q", title)
	}
}

func TestApplyReview_EmptyPlans(t *testing.T) {
	plans := []PluginPlan{}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, false, true, false)
	mm := m.applyReviewModel

	if len(mm.plans) != 0 {
		t.Errorf("expected 0 plans, got %d", len(mm.plans))
	}
	// View should not crash
	mm.width = 100
	mm.height = 30
	mm.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	v := mm.View()
	if !strings.Contains(v, "Apply Review") {
		t.Errorf("empty View() should still show header; got:\n%s", v)
	}
}

func TestApplyReview_WindowSizeMsg(t *testing.T) {
	m := newTestReview()

	model, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	mm := model.(*applyReviewModel)

	if mm.width != 120 {
		t.Errorf("width = %d, want 120", mm.width)
	}
	if mm.height != 40 {
		t.Errorf("height = %d, want 40", mm.height)
	}
	if mm.list.Width() <= 0 {
		t.Errorf("list width should be > 0 after resize")
	}
}

func TestApplyReview_CtrlCQuits(t *testing.T) {
	m := newTestReview()

	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil {
		t.Fatal("expected Quit command after ctrl+c")
	}
	mm := model.(*applyReviewModel)
	if !mm.done {
		t.Error("expected done after ctrl+c")
	}
	if !mm.cancelled {
		t.Error("expected cancelled after ctrl+c")
	}
}

func TestApplyReview_FilterOwnsConfirmKey(t *testing.T) {
	m := newTestReview()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	deliverApplyCmd(m, cmd)
	if !m.list.SettingFilter() {
		t.Fatal("expected filter mode after /")
	}
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}})
	deliverApplyCmd(m, cmd)
	if m.done || m.confirmed || m.cancelled {
		t.Fatalf("filter input triggered confirmation: done=%v confirmed=%v cancelled=%v",
			m.done, m.confirmed, m.cancelled)
	}
}

func TestApplyReview_CtrlCInFilterCancels(t *testing.T) {
	m := newTestReview()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !m.list.SettingFilter() {
		t.Fatal("expected filter mode after /")
	}
	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	mm := model.(*applyReviewModel)
	if cmd == nil || !mm.Cancelled() || mm.Confirmed() {
		t.Fatalf("ctrl+c in filter mode should cancel only: cmd=%v cancelled=%v confirmed=%v",
			cmd != nil, mm.Cancelled(), mm.Confirmed())
	}
}

func TestApplyReview_FilterNoMatchClearsPanes(t *testing.T) {
	m := newTestReviewSelective()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	deliverApplyCmd(m, cmd)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	deliverApplyCmd(m, cmd)
	if m.selectedPlanName() != "" || len(m.opItems) != 0 || strings.TrimSpace(m.viewport.View()) != "" {
		t.Fatalf("no-match filter should clear panes: selected=%q ops=%d detail=%q",
			m.selectedPlanName(), len(m.opItems), m.viewport.View())
	}
}

func TestApplyReview_EscFilterThenScreen(t *testing.T) {
	m := newTestReview()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.done || m.Cancelled() || m.list.SettingFilter() {
		t.Fatalf("first Esc should only clear filter: done=%v cancelled=%v filtering=%v",
			m.done, m.Cancelled(), m.list.SettingFilter())
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if cmd == nil || !m.Cancelled() {
		t.Fatal("second Esc should cancel the screen")
	}
}

func TestApplyReview_EscAppliedFilterThenScreen(t *testing.T) {
	m := newTestReview()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'p'}})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.list.IsFiltered() {
		t.Fatal("enter should apply the filter")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.done || m.Cancelled() || m.list.IsFiltered() {
		t.Fatalf("first Esc should clear applied filter: done=%v cancelled=%v filtered=%v",
			m.done, m.Cancelled(), m.list.IsFiltered())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !m.Cancelled() {
		t.Fatal("later Esc should cancel the screen")
	}
}

func TestApplyReview_NoMatchEnterRestoresPanes(t *testing.T) {
	m := newTestReviewSelective()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	deliverApplyCmd(m, cmd)
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.selectedPlanName() != "pacman" || len(m.opItems) == 0 ||
		!strings.Contains(m.viewport.View(), "vim") {
		t.Fatalf("accepting no-match filter should restore default panes: selected=%q ops=%d detail=%q",
			m.selectedPlanName(), len(m.opItems), m.viewport.View())
	}
}

func TestApplyReview_OperationListFilteringDisabled(t *testing.T) {
	m := newTestReviewSelective()
	if m.opList.FilteringEnabled() {
		t.Fatal("operation checkbox list must not own filtering")
	}
}

func TestApplyReview_AsyncFilterTogglesOnlyVisiblePlan(t *testing.T) {
	plans := []PluginPlan{
		{Name: "pacman", Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "vim"},
		}}},
		{Name: "aur", Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "yay"},
		}}},
	}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, false, false, true).applyReviewModel
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	deliverApplyCmd(m, cmd)
	for _, r := range "aur" {
		_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		deliverApplyCmd(m, cmd)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.selectedPlanName() != "aur" || len(m.opItems) != 1 ||
		m.opItems[0].op.Target != "yay" {
		t.Fatalf("async filter selected wrong plan: name=%q ops=%v", m.selectedPlanName(), m.opItems)
	}
	m.focusRight = true
	m.Update(tea.KeyMsg{Type: tea.KeySpace})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	filtered := m.FilteredPlans()
	if len(filtered) != 2 || len(filtered[0].Report.Operations) != 1 ||
		len(filtered[1].Report.Operations) != 0 {
		t.Fatalf("toggle changed wrong plan: %#v", filtered)
	}
}

func TestApplyReview_Accessors(t *testing.T) {
	m := newTestReview()

	// Default state
	if m.Cancelled() {
		t.Error("expected Cancelled()=false initially")
	}
	if m.Confirmed() {
		t.Error("expected Confirmed()=false initially")
	}

	// Quit
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if !m.Cancelled() {
		t.Error("expected Cancelled()=true after q")
	}
}

func TestApplyReview_DoneReturnsEmptyView(t *testing.T) {
	m := newTestReview()
	m.done = true
	if v := m.View(); v != "" {
		t.Errorf("View() after done should be empty; got %q", v)
	}
}

func TestApplyReview_InitReturnsNil(t *testing.T) {
	m := newTestReview()
	cmd := m.Init()
	if cmd != nil {
		t.Errorf("Init() should return nil, got %v", cmd)
	}
}

func TestApplyReview_DoneUpdateNoops(t *testing.T) {
	m := newTestReview()
	m.done = true

	// Send a quit key — should be ignored because done is already true
	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd != nil {
		t.Errorf("expected nil cmd when already done, got %v", cmd)
	}
	mm := model.(*applyReviewModel)
	if !mm.done {
		t.Error("expected done to remain true")
	}
}

func TestApplyReview_keyMatchQuit(t *testing.T) {
	m := newTestReview()

	if !key.Matches(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}, m.keymap.Quit) {
		t.Error("q should match Quit binding")
	}
	if !key.Matches(tea.KeyMsg{Type: tea.KeyCtrlC}, m.keymap.Quit) {
		t.Error("ctrl+c should match Quit binding")
	}
}

func TestApplyReview_keyMatchConfirm(t *testing.T) {
	m := newTestReview()

	if !key.Matches(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'y'}}, m.keymap.Confirm) {
		t.Error("y should match Confirm binding")
	}
}

func TestApplyReview_ViewShowsHelpBar(t *testing.T) {
	m := newTestReview()
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "y") {
		t.Errorf("View() should contain 'y' hint; got:\n%s", v)
	}
	if !strings.Contains(v, "q") {
		t.Errorf("View() should contain 'q' hint; got:\n%s", v)
	}
	if !strings.Contains(v, "tab") || strings.Contains(v, "[N]") {
		t.Errorf("View() should advertise detail and no inert N hint; got:\n%s", v)
	}
}

func TestApplyReview_LongInformationalUpgradesFitSmallTerminals(t *testing.T) {
	ops := make([]plugin.Operation, 30)
	for i := range ops {
		ops[i] = plugin.Operation{Kind: plugin.OpUpdate, Target: fmt.Sprintf("upgrade-%02d", i)}
	}
	m := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{
		Name: "pacman", InSync: true,
		Upgrades: plugin.UpgradeReport{Operations: ops},
	}}, false, true, true).applyReviewModel
	for _, size := range []struct{ width, height int }{{80, 24}, {40, 20}} {
		m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		lines := strings.Split(m.View(), "\n")
		if len(lines) > size.height {
			t.Fatalf("%dx%d rendered %d lines", size.width, size.height, len(lines))
		}
		if !strings.Contains(m.selectiveRightView(), "upgrades (30)") ||
			!strings.Contains(m.selectiveRightView(), "more") {
			if !strings.Contains(m.View(), "upgrades (30)") || !strings.Contains(m.View(), "hidden") {
				t.Fatalf("upgrade heading/overflow missing at %dx%d:\n%s", size.width, size.height, m.View())
			}
		}
		for _, line := range lines {
			if lipgloss.Width(line) > size.width {
				t.Fatalf("%dx%d rendered %d columns: %q", size.width, size.height,
					lipgloss.Width(line), line)
			}
		}
	}
}

func TestApplyReview_UpgradeSummaryReservesFullOperationPane(t *testing.T) {
	drift := make([]plugin.Operation, 30)
	upgrades := make([]plugin.Operation, 30)
	for i := range drift {
		drift[i] = plugin.Operation{Kind: plugin.OpAdd, Target: fmt.Sprintf("declared-%02d", i)}
		upgrades[i] = plugin.Operation{Kind: plugin.OpUpdate, Target: fmt.Sprintf("upgrade-%02d", i)}
	}
	m := NewApplyReview("/etc/bigkis/system.toml", []PluginPlan{{
		Name: "pacman", Report: plugin.Report{Operations: drift},
		Upgrades: plugin.UpgradeReport{Operations: upgrades},
	}}, false, true, true).applyReviewModel
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	lines := strings.Split(m.View(), "\n")
	if len(lines) > 24 {
		t.Fatalf("full operation pane rendered %d lines", len(lines))
	}
	if !strings.Contains(m.rightPaneTitle(), "30 upgrades") || !strings.Contains(m.rightPaneTitle(), "hidden") {
		t.Fatalf("upgrade summary/overflow missing:\n%s", m.View())
	}
}

func TestPluginPlanItem_FilterValue(t *testing.T) {
	item := pluginPlanItem{
		plan: PluginPlan{Name: "pacman"},
	}
	if item.FilterValue() != "pacman" {
		t.Errorf("FilterValue() = %q, want %q", item.FilterValue(), "pacman")
	}
}

func TestPluginPlanItem_Description(t *testing.T) {
	item := pluginPlanItem{
		plan: PluginPlan{Name: "pacman"},
	}
	if item.Description() != "" {
		t.Errorf("Description() should be empty, got %q", item.Description())
	}
}

func TestApplyReview_DryRunSummary(t *testing.T) {
	plans := []PluginPlan{
		{Name: "pacman", InSync: false, Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "vim"},
		}}},
	}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, true, false, false)
	mm := m.applyReviewModel
	mm.width = 100
	mm.height = 30

	v := mm.View()
	if !strings.Contains(v, "dry-run") {
		t.Errorf("dry-run View() should contain 'dry-run'; got:\n%s", v)
	}
}

func TestApplyReview_WillUpgradeSummary(t *testing.T) {
	plans := []PluginPlan{
		{Name: "pacman", InSync: false, Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "vim"},
		}}},
	}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, false, true, false)
	mm := m.applyReviewModel
	mm.width = 100
	mm.height = 30

	v := mm.View()
	if !strings.Contains(v, "will upgrade") {
		t.Errorf("View() should contain 'will upgrade'; got:\n%s", v)
	}
}

func TestApplyReview_NoChangesSummary(t *testing.T) {
	plans := []PluginPlan{
		{Name: "pacman", InSync: true, Report: plugin.Report{}},
	}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, false, false, false)
	mm := m.applyReviewModel
	mm.width = 100
	mm.height = 30

	v := mm.View()
	if !strings.Contains(v, "system matches declaration") {
		t.Errorf("no-changes View() should contain 'system matches declaration'; got:\n%s", v)
	}
}

func TestApplyReview_UpdateViewport_OutOfRange(t *testing.T) {
	m := newTestReview()
	// Index -1 and out-of-range should not panic
	m.updateViewport(-1)
	m.updateViewport(99)
	// Still navigable
	if m.list.Index() != 0 {
		t.Errorf("list index should be 0 after out-of-range calls, got %d", m.list.Index())
	}
}

// ──────────────────────────────────────────────
// Phase 5 selective tests
// ──────────────────────────────────────────────

func TestApplyReview_SelectiveToggle(t *testing.T) {
	m := newTestReviewSelective()
	m.width = 100
	m.height = 30
	m.focusRight = true

	// Initially all checked
	if !m.opItems[0].checked {
		t.Error("expected op 0 checked initially")
	}

	// Press space to toggle first op
	m.Update(tea.KeyMsg{Type: tea.KeySpace})
	if m.opItems[0].checked {
		t.Error("expected op 0 unchecked after space")
	}
}

func TestApplyReview_SelectiveToggleAll(t *testing.T) {
	m := newTestReviewSelective()
	m.width = 100
	m.height = 30
	m.focusRight = true

	// All initially checked
	for _, item := range m.opItems {
		if !item.checked {
			t.Fatal("expected all checked initially")
		}
	}

	// Press A to toggle all (uncheck all)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'A'}})
	for _, item := range m.opItems {
		if item.checked {
			t.Error("expected all unchecked after toggle all")
		}
	}
}

func TestApplyReview_SelectiveProceed(t *testing.T) {
	m := newTestReviewSelective()
	m.width = 100
	m.height = 30
	m.focusRight = true

	// Press enter to proceed with all checked
	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mm := model.(*applyReviewModel)
	if cmd == nil {
		t.Fatal("expected Quit command after proceed")
	}
	if !mm.done {
		t.Error("expected done after proceed")
	}
	if !mm.confirmed {
		t.Error("expected confirmed after proceed")
	}
}

func TestApplyReview_SelectiveTabSwitchesFocus(t *testing.T) {
	m := newTestReviewSelective()
	m.width = 100
	m.height = 30

	if m.focusRight {
		t.Error("expected focusRight=false initially")
	}

	// Tab to focus right pane
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if !m.focusRight {
		t.Error("expected focusRight=true after tab")
	}

	// Tab again to focus left pane
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.focusRight {
		t.Error("expected focusRight=false after second tab")
	}
}

func TestApplyReview_SelectiveViewShowsCheckboxes(t *testing.T) {
	m := newTestReviewSelective()
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "[x]") {
		t.Errorf("View() should show [x] checkboxes; got:\n%s", v)
	}
	if !strings.Contains(v, "[space]") {
		t.Errorf("View() should show [space] hint; got:\n%s", v)
	}
}

func TestApplyReview_NonSelectiveUsesViewport(t *testing.T) {
	m := newTestReview()
	m.width = 100
	m.height = 30

	// Should show viewport content (vim and nano from pacman)
	v := m.View()
	if !strings.Contains(v, "vim") {
		t.Errorf("View() should show vim in viewport; got:\n%s", v)
	}
}

func TestApplyReview_ShowsPromotions(t *testing.T) {
	plans := []PluginPlan{
		{
			Name:   "pacman",
			InSync: false,
			Report: plugin.Report{Operations: []plugin.Operation{
				{Kind: plugin.OpPromote, Target: "qt6-svg"},
			}},
		},
	}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, false, false, false).applyReviewModel
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "promotes") {
		t.Errorf("View() should show a promotes group; got:\n%s", v)
	}
	if !strings.Contains(v, "qt6-svg") {
		t.Errorf("View() should show promoted package name; got:\n%s", v)
	}
}

func TestApplyReview_SelectivePromotionsAreSelectable(t *testing.T) {
	plans := []PluginPlan{
		{
			Name:   "pacman",
			InSync: false,
			Report: plugin.Report{Operations: []plugin.Operation{
				{Kind: plugin.OpPromote, Target: "qt6-svg"},
			}},
		},
	}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, false, false, true).applyReviewModel
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "qt6-svg") {
		t.Errorf("View() should show promoted package name; got:\n%s", v)
	}
	if !strings.Contains(v, "[x] =") {
		t.Errorf("promotion should be selectable with = prefix; got:\n%s", v)
	}
}

// ──────────────────────────────────────────────
// Upgrade display tests
// ──────────────────────────────────────────────

func TestApplyReview_UpgradeCountInPluginList(t *testing.T) {
	plans := []PluginPlan{
		{
			Name:   "pacman",
			InSync: true,
			Report: plugin.Report{},
			Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{
				{Kind: plugin.OpUpdate, Target: "firefox", Detail: "100.0 -> 101.0"},
			}},
		},
	}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, false, true, false)
	mm := m.applyReviewModel
	mm.width = 100
	mm.height = 30

	v := mm.View()
	if !strings.Contains(v, "1 upgrades") {
		t.Errorf("View() should contain '1 upgrades' in list item; got:\n%s", v)
	}
}

func TestApplyReview_UpgradeEntriesInViewport(t *testing.T) {
	plans := []PluginPlan{
		{
			Name:   "pacman",
			InSync: true,
			Report: plugin.Report{},
			Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{
				{Kind: plugin.OpUpdate, Target: "firefox", Detail: "100.0 -> 101.0"},
			}},
		},
	}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, false, true, false)
	mm := m.applyReviewModel
	mm.width = 100
	mm.height = 30

	vp := mm.viewport.View()
	if !strings.Contains(vp, "↑ upgrades") {
		t.Errorf("viewport should contain '↑ upgrades'; got:\n%s", vp)
	}
	if !strings.Contains(vp, "firefox") {
		t.Errorf("viewport should contain upgrade package name; got:\n%s", vp)
	}
}

func TestApplyReview_UpgradesInSelectiveMode(t *testing.T) {
	plans := []PluginPlan{
		{
			Name:   "pacman",
			InSync: true,
			Report: plugin.Report{},
			Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{
				{Kind: plugin.OpUpdate, Target: "firefox", Detail: "100.0 -> 101.0"},
			}},
		},
	}
	m := NewApplyReview("/etc/bigkis/system.toml", plans, false, true, true)
	mm := m.applyReviewModel
	mm.width = 100
	mm.height = 30

	if len(mm.opItems) != 0 {
		t.Error("upgrade operations should not be selectable")
	}

	// Verify upgrades remain visible and described as a separate execution step.
	v := mm.View()
	if !strings.Contains(v, "run separately") || !strings.Contains(v, "firefox") {
		t.Errorf("selective view should explain separate upgrades; got:\n%s", v)
	}
}

func TestApplyReview_FilteredPlansSubset(t *testing.T) {
	m := newTestReviewSelective()
	m.width = 100
	m.height = 30
	m.focusRight = true

	// Toggle off vim (first op)
	m.Update(tea.KeyMsg{Type: tea.KeySpace})

	// Proceed
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})

	fps := m.FilteredPlans()
	if len(fps) != 2 {
		t.Fatalf("expected 2 filtered plans, got %d", len(fps))
	}

	// pacman should have only nano (vim was unchecked)
	if fps[0].Name != "pacman" {
		t.Fatalf("first plan should be pacman, got %s", fps[0].Name)
	}
	if len(fps[0].Report.Operations) != 1 {
		t.Fatalf("expected 1 operation, got %d", len(fps[0].Report.Operations))
	}
	if fps[0].Report.Operations[0].Target != "nano" {
		t.Errorf("expected nano operation, got %s", fps[0].Report.Operations[0].Target)
	}

	// aur should still be in sync
	if !fps[1].InSync {
		t.Error("expected aur to be in sync")
	}
}

func TestApplyReview_EmptySelectionExplainsNothingToSelect(t *testing.T) {
	m := NewApplyReview("/etc/bigkis/system.toml", nil, false, false, true).applyReviewModel
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	mm := model.(*applyReviewModel)
	if cmd != nil || mm.Confirmed() || mm.Cancelled() {
		t.Fatalf("empty review Enter should be a no-op: cmd=%v confirmed=%v cancelled=%v",
			cmd != nil, mm.Confirmed(), mm.Cancelled())
	}
	if !strings.Contains(mm.View(), "no selectable changes") {
		t.Fatalf("empty review should explain there is nothing to select:\n%s", mm.View())
	}
}

func TestApplyReview_FitHeightTiny(t *testing.T) {
	for _, height := range []int{1, 2, 3} {
		got := fitHeight("a\nb\nc\nd\ne", height)
		if lines := strings.Split(got, "\n"); len(lines) > height {
			t.Fatalf("height %d produced %d lines: %q", height, len(lines), got)
		}
	}
}
