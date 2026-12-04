package status

import (
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/0xGurg/bigkis/internal/plugin"
)

// ──────────────────────────────────────────────
// Helper
// ──────────────────────────────────────────────

func newTestDashboard() *statusDashboardModel {
	plugins := []PluginStatus{
		{Name: "pacman", Available: true, Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "vim"},
			{Kind: plugin.OpRemove, Target: "nano"},
		}}},
		{Name: "aur", Available: true, Report: plugin.Report{}},
		{Name: "flatpak", Available: false, Error: "flatpak not found"},
	}
	d := NewStatusDashboard("/etc/bigkis/system.toml", plugins)
	return d.statusDashboardModel
}

func deliverStatusCmd(m *statusDashboardModel, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, child := range batch {
			deliverStatusCmd(m, child)
		}
		return
	}
	m.Update(msg)
}

// ──────────────────────────────────────────────
// Quit / Cancel / Apply
// ──────────────────────────────────────────────

func TestStatusDashboard_QuitReturnsCancelled(t *testing.T) {
	m := newTestDashboard()
	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd == nil {
		t.Fatal("expected Quit command")
	}
	mm := model.(*statusDashboardModel)
	if !mm.done {
		t.Error("expected done after pressing q")
	}
	if !mm.cancelled {
		t.Error("expected cancelled after pressing q")
	}
	if mm.applyRequested {
		t.Error("expected applyRequested=false after q")
	}
}

func TestStatusDashboard_ApplyRequested(t *testing.T) {
	m := newTestDashboard()
	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	if cmd == nil {
		t.Fatal("expected Quit command")
	}
	mm := model.(*statusDashboardModel)
	if !mm.done {
		t.Error("expected done after pressing a")
	}
	if mm.cancelled {
		t.Error("expected cancelled=false after a")
	}
	if !mm.applyRequested {
		t.Error("expected applyRequested=true after a")
	}
}

func TestStatusDashboard_CtrlCQuits(t *testing.T) {
	m := newTestDashboard()
	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil {
		t.Fatal("expected Quit command")
	}
	mm := model.(*statusDashboardModel)
	if !mm.done {
		t.Error("expected done after ctrl+c")
	}
	if !mm.cancelled {
		t.Error("expected cancelled after ctrl+c")
	}
}

func TestStatusDashboard_FilterOwnsScreenKeys(t *testing.T) {
	m := newTestDashboard()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	deliverStatusCmd(m, cmd)
	if !m.list.SettingFilter() {
		t.Fatal("expected filter mode after /")
	}
	for _, r := range []rune{'a', 'q'} {
		_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		deliverStatusCmd(m, cmd)
	}
	if m.done || m.applyRequested || m.Cancelled() {
		t.Fatalf("filter input triggered screen action: done=%v apply=%v cancelled=%v",
			m.done, m.applyRequested, m.Cancelled())
	}
}

func TestStatusDashboard_CtrlCInFilterCancels(t *testing.T) {
	m := newTestDashboard()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !m.list.SettingFilter() {
		t.Fatal("expected filter mode after /")
	}
	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	if cmd == nil || !model.(*statusDashboardModel).Cancelled() {
		t.Fatal("ctrl+c in filter mode should cancel the screen")
	}
}

func TestStatusDashboard_FilterNoMatchClearsDetail(t *testing.T) {
	m := newTestDashboard()
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	deliverStatusCmd(m, cmd)
	_, cmd = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	deliverStatusCmd(m, cmd)
	if m.selectedPluginName() != "" || strings.TrimSpace(m.viewport.View()) != "" {
		t.Fatalf("no-match filter should clear detail: selected=%q detail=%q",
			m.selectedPluginName(), m.viewport.View())
	}
}

func TestStatusDashboard_EscFilterThenScreen(t *testing.T) {
	m := newTestDashboard()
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

func TestStatusDashboard_EscAppliedFilterThenScreen(t *testing.T) {
	m := newTestDashboard()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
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

func TestStatusDashboard_NoMatchEnterRestoresSelection(t *testing.T) {
	m := newTestDashboard()
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	deliverStatusCmd(m, cmd)
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.selectedPluginName() != "pacman" || !strings.Contains(m.viewport.View(), "vim") {
		t.Fatalf("accepting no-match filter should restore default detail: selected=%q detail=%q",
			m.selectedPluginName(), m.viewport.View())
	}
}

// ──────────────────────────────────────────────
// View
// ──────────────────────────────────────────────

func TestStatusDashboard_ViewShowsConfigPath(t *testing.T) {
	m := newTestDashboard()
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "/etc/bigkis/system.toml") {
		t.Errorf("View() should contain config path; got:\n%s", v)
	}
}

func TestStatusDashboard_ViewShowsDriftCount(t *testing.T) {
	m := newTestDashboard()
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "2 changes") {
		t.Errorf("View() should contain drift count '2 changes'; got:\n%s", v)
	}
	if !strings.Contains(v, "1 plugin") {
		t.Errorf("View() should contain '1 plugin'; got:\n%s", v)
	}
}

func TestStatusDashboard_ViewShowsHeader(t *testing.T) {
	m := newTestDashboard()
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "Status Dashboard") {
		t.Errorf("View() should contain 'Status Dashboard'; got:\n%s", v)
	}
}

func TestStatusDashboard_ViewShowsHelpBar(t *testing.T) {
	m := newTestDashboard()
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "navigate") {
		t.Errorf("View() should contain navigation hint; got:\n%s", v)
	}
	if !strings.Contains(v, "suggest apply") {
		t.Errorf("View() should contain apply hint; got:\n%s", v)
	}
	if !strings.Contains(v, "quit") {
		t.Errorf("View() should contain quit hint; got:\n%s", v)
	}
}

func TestStatusDashboard_DetailFocusAndScroll(t *testing.T) {
	m := newTestDashboard()
	m.width, m.height = 100, 30
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	before := m.View()
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if !m.detailFocused {
		t.Fatal("tab should focus detail")
	}
	if before == m.View() {
		t.Fatal("tab should change the visible focus frame")
	}
	m.viewport.SetContent(strings.Repeat("detail\n", 50))
	beforeOffset := m.viewport.YOffset
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if m.viewport.YOffset <= beforeOffset {
		t.Fatal("focused detail should scroll with down")
	}
}

func TestStatusDashboard_FilterFromDetailFocus(t *testing.T) {
	m := newTestDashboard()
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !m.list.SettingFilter() {
		t.Fatal("slash should enter plugin filtering from detail focus")
	}
}

func TestStatusDashboard_HeightResizePreservesScroll(t *testing.T) {
	m := newTestDashboard()
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m.viewport.SetContent(strings.Repeat("detail\n", 80))
	m.viewport.GotoBottom()
	before := m.viewport.YOffset
	m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	if m.viewport.YOffset != before {
		t.Fatalf("height-only resize changed scroll: before=%d after=%d", before, m.viewport.YOffset)
	}
}

func TestStatusDashboard_CompactWidthsStayBounded(t *testing.T) {
	for _, width := range []int{68, 70, 72, 40} {
		m := newTestDashboard()
		m.Update(tea.WindowSizeMsg{Width: width, Height: 20})
		if lines := strings.Split(m.View(), "\n"); len(lines) > 20 {
			t.Fatalf("%dx20 rendered %d lines", width, len(lines))
		}
	}
}

func TestStatusDashboard_HeightBounds(t *testing.T) {
	for _, size := range []struct{ width, height int }{{40, 15}, {60, 16}, {80, 12}, {120, 11}} {
		m := newTestDashboard()
		m.Update(tea.WindowSizeMsg{Width: size.width, Height: size.height})
		if got := len(strings.Split(m.View(), "\n")); got > size.height {
			t.Fatalf("%dx%d rendered %d rows", size.width, size.height, got)
		}
	}
}

func TestStatusDashboard_UnavailableSummary(t *testing.T) {
	m := NewStatusDashboard("/etc/bigkis/system.toml", []PluginStatus{
		{Name: "pacman", Available: false, Error: "not found"},
	}).statusDashboardModel
	m.width, m.height = 100, 30
	view := m.View()
	if !strings.Contains(view, "unavailable") || strings.Contains(view, "drift: in sync") ||
		strings.Count(view, "1 unavailable") > 1 {
		t.Fatalf("unavailable-only status should be concise and accurate:\n%s", view)
	}
}

func TestStatusDashboard_SelectedSummary(t *testing.T) {
	m := newTestDashboard()
	m.width, m.height = 100, 30
	if !strings.Contains(m.viewport.View(), "2 changes") {
		t.Fatalf("selected detail should summarize operations:\n%s", m.viewport.View())
	}
}

// ──────────────────────────────────────────────
// Navigation
// ──────────────────────────────────────────────

func TestStatusDashboard_ListNavigationChangesViewport(t *testing.T) {
	m := newTestDashboard()

	// Initial viewport should show pacman (index 0)
	if !strings.Contains(m.viewport.View(), "vim") {
		t.Errorf("initial viewport should contain 'vim'; got:\n%s", m.viewport.View())
	}
	if !strings.Contains(m.viewport.View(), "nano") {
		t.Errorf("initial viewport should contain 'nano'; got:\n%s", m.viewport.View())
	}

	// Navigate down to aur (index 1) — in sync
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if !strings.Contains(m.viewport.View(), "in sync") {
		t.Errorf("viewport after selecting aur should show 'in sync'; got:\n%s", m.viewport.View())
	}

	// Navigate down to flatpak (index 2) — unavailable
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	if !strings.Contains(m.viewport.View(), "unavailable") {
		t.Errorf("viewport after selecting flatpak should show 'unavailable'; got:\n%s", m.viewport.View())
	}
}

// ──────────────────────────────────────────────
// pluginItem title
// ──────────────────────────────────────────────

func TestPluginItem_Title_InSync(t *testing.T) {
	item := pluginItem{status: PluginStatus{Name: "aur", Available: true, Report: plugin.Report{}}}
	title := item.Title()
	if !strings.Contains(title, "in sync") {
		t.Errorf("Title for in-sync plugin should contain 'in sync'; got %q", title)
	}
}

func TestPluginItem_Title_Changes(t *testing.T) {
	item := pluginItem{status: PluginStatus{Name: "pacman", Available: true, Report: plugin.Report{
		Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "vim"},
		},
	}}}
	title := item.Title()
	if !strings.Contains(title, "1 changes") {
		t.Errorf("Title for plugin with changes should contain '1 changes'; got %q", title)
	}
}

func TestPluginItem_Title_Unavailable(t *testing.T) {
	item := pluginItem{status: PluginStatus{Name: "flatpak", Available: false, Error: "not found"}}
	title := item.Title()
	if !strings.Contains(title, "unavailable") {
		t.Errorf("Title for unavailable plugin should contain 'unavailable'; got %q", title)
	}
}

func TestPluginItem_Description_Unavailable(t *testing.T) {
	item := pluginItem{status: PluginStatus{Name: "flatpak", Available: false, Error: "flatpak not found"}}
	if desc := item.Description(); desc != "flatpak not found" {
		t.Errorf("Description for unavailable plugin should be the error; got %q", desc)
	}
}

func TestPluginItem_Description_Available(t *testing.T) {
	item := pluginItem{status: PluginStatus{Name: "pacman", Available: true}}
	if desc := item.Description(); desc != "" {
		t.Errorf("Description for available plugin should be empty; got %q", desc)
	}
}

func TestPluginItem_FilterValue(t *testing.T) {
	item := pluginItem{status: PluginStatus{Name: "pacman"}}
	if item.FilterValue() != "pacman" {
		t.Errorf("FilterValue should be 'pacman'; got %q", item.FilterValue())
	}
}

// ──────────────────────────────────────────────
// Empty / edge cases
// ──────────────────────────────────────────────

func TestStatusDashboard_EmptyPlugins(t *testing.T) {
	d := NewStatusDashboard("/etc/bigkis/system.toml", nil)
	m := d.statusDashboardModel

	if len(m.plugins) != 0 {
		t.Errorf("expected 0 plugins, got %d", len(m.plugins))
	}
	if m.list.Index() != 0 {
		t.Errorf("empty list index should be 0, got %d", m.list.Index())
	}

	// View should not panic
	m.width = 100
	m.height = 30
	v := m.View()
	if v == "" {
		t.Error("View() should not be empty even with no plugins")
	}
}

func TestStatusDashboard_EmptyPluginsNavigate(t *testing.T) {
	// Navigation on empty list should not panic
	m := newTestDashboard()
	m.plugins = nil

	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m.Update(tea.KeyMsg{Type: tea.KeyUp})
}

func TestStatusDashboard_DoneReturnsEmptyView(t *testing.T) {
	m := newTestDashboard()
	m.done = true
	if v := m.View(); v != "" {
		t.Errorf("View() after done should be empty; got %q", v)
	}
}

func TestStatusDashboard_DoneUpdateNoops(t *testing.T) {
	m := newTestDashboard()
	m.done = true

	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}})
	if cmd != nil {
		t.Errorf("expected nil cmd when already done, got %v", cmd)
	}
	mm := model.(*statusDashboardModel)
	if !mm.done {
		t.Error("expected done to remain true")
	}
}

// ──────────────────────────────────────────────
// Window resize
// ──────────────────────────────────────────────

func TestStatusDashboard_WindowSizeMsg(t *testing.T) {
	m := newTestDashboard()

	model, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	mm := model.(*statusDashboardModel)

	if mm.width != 120 {
		t.Errorf("width = %d, want 120", mm.width)
	}
	if mm.height != 40 {
		t.Errorf("height = %d, want 40", mm.height)
	}
	// List should have been resized
	if mm.list.Width() <= 0 {
		t.Errorf("list width should be > 0 after resize")
	}
}

// ──────────────────────────────────────────────
// Model interface
// ──────────────────────────────────────────────

func TestStatusDashboard_InitReturnsNil(t *testing.T) {
	m := newTestDashboard()
	cmd := m.Init()
	if cmd != nil {
		t.Errorf("Init() should return nil, got %v", cmd)
	}
}

func TestStatusDashboard_ImplementsModel(t *testing.T) {
	// Compile-time check that the model satisfies tea.Model.
	var _ tea.Model = (*statusDashboardModel)(nil)
}

// ──────────────────────────────────────────────
// Key matching
// ──────────────────────────────────────────────

func TestStatusDashboard_keyMatchQuit(t *testing.T) {
	m := newTestDashboard()

	if !key.Matches(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'q'}}, m.keymap.Quit) {
		t.Error("q should match Quit binding")
	}
	if !key.Matches(tea.KeyMsg{Type: tea.KeyCtrlC}, m.keymap.Quit) {
		t.Error("ctrl+c should match Quit binding")
	}
}

func TestStatusDashboard_keyMatchApply(t *testing.T) {
	m := newTestDashboard()

	if !key.Matches(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}}, m.keymap.Apply) {
		t.Error("a should match Apply binding")
	}
}

// ──────────────────────────────────────────────
// Upgrades
// ──────────────────────────────────────────────

func TestStatusDashboard_UpgradeCountInPluginList(t *testing.T) {
	plugins := []PluginStatus{
		{Name: "pacman", Available: true, Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpAdd, Target: "vim"},
		}}, Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{
			{Kind: plugin.OpUpdate, Target: "firefox", Detail: "1.0 → 2.0"},
			{Kind: plugin.OpUpdate, Target: "chrome", Detail: "3.0 → 4.0"},
		}}},
		{Name: "aur", Available: true, Report: plugin.Report{}},
		{Name: "flatpak", Available: false, Error: "flatpak not found"},
	}
	d := NewStatusDashboard("/etc/bigkis/system.toml", plugins)
	m := d.statusDashboardModel
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "2 upgrades") {
		t.Errorf("View() should contain '2 upgrades' in plugin list; got:\n%s", v)
	}
}

func TestStatusDashboard_UpgradeEntriesInViewport(t *testing.T) {
	plugins := []PluginStatus{
		{Name: "pacman", Available: true, Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{
			{Kind: plugin.OpUpdate, Target: "firefox", Detail: "1.0 → 2.0"},
		}}},
		{Name: "aur", Available: true, Report: plugin.Report{}},
	}
	d := NewStatusDashboard("/etc/bigkis/system.toml", plugins)
	m := d.statusDashboardModel

	vpContent := m.viewport.View()
	if !strings.Contains(vpContent, "Upgrades (1)") {
		t.Errorf("viewport should contain 'Upgrades (1)'; got:\n%s", vpContent)
	}
	if !strings.Contains(vpContent, "firefox") {
		t.Errorf("viewport should contain 'firefox'; got:\n%s", vpContent)
	}
}

func TestStatusDashboard_UpgradeCountInStatusBar(t *testing.T) {
	plugins := []PluginStatus{
		{Name: "pacman", Available: true, Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{
			{Kind: plugin.OpUpdate, Target: "firefox"},
		}}},
		{Name: "aur", Available: true, Upgrades: plugin.UpgradeReport{Operations: []plugin.Operation{
			{Kind: plugin.OpUpdate, Target: "chrome"},
		}}},
	}
	d := NewStatusDashboard("/etc/bigkis/system.toml", plugins)
	m := d.statusDashboardModel
	m.width = 100
	m.height = 30

	v := m.View()
	if !strings.Contains(v, "2 upgrades available") {
		t.Errorf("View() should contain '2 upgrades available'; got:\n%s", v)
	}
}

func TestPluginStatus_HasChanges(t *testing.T) {
	// Available + ops -> true
	ps := PluginStatus{Name: "p", Available: true, Report: plugin.Report{Operations: []plugin.Operation{
		{Kind: plugin.OpAdd, Target: "x"},
	}}}
	if !ps.HasChanges() {
		t.Error("HasChanges should be true for available plugin with operations")
	}

	// Available + no ops -> false
	ps2 := PluginStatus{Name: "p", Available: true, Report: plugin.Report{}}
	if ps2.HasChanges() {
		t.Error("HasChanges should be false for available plugin with no operations")
	}

	// Unavailable -> false even with ops
	ps3 := PluginStatus{Name: "p", Available: false, Report: plugin.Report{Operations: []plugin.Operation{
		{Kind: plugin.OpAdd, Target: "x"},
	}}}
	if ps3.HasChanges() {
		t.Error("HasChanges should be false for unavailable plugin")
	}
}

func TestStatusDashboard_PromoteEntriesInViewport(t *testing.T) {
	plugins := []PluginStatus{
		{Name: "pacman", Available: true, Report: plugin.Report{Operations: []plugin.Operation{
			{Kind: plugin.OpPromote, Target: "go"},
		}}},
	}
	d := NewStatusDashboard("/etc/bigkis/system.toml", plugins)
	m := d.statusDashboardModel
	m.width = 100
	m.height = 30
	v := m.viewport.View()
	if !strings.Contains(v, "Promotes (1)") || !strings.Contains(v, "go") {
		t.Fatalf("viewport should show promotion; got:\n%s", v)
	}
}

func TestStatusDashboard_EscDetailFocusReturnsToList(t *testing.T) {
	m := newTestDashboard()
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if !m.detailFocused {
		t.Fatal("tab should focus detail")
	}
	model, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	mm := model.(*statusDashboardModel)
	if cmd != nil || mm.detailFocused || mm.Cancelled() {
		t.Fatalf("Esc on focused detail should only blur: cmd=%v focused=%v cancelled=%v",
			cmd != nil, mm.detailFocused, mm.Cancelled())
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if !m.Cancelled() {
		t.Fatal("Esc after blur should cancel")
	}
}

func TestStatusDashboard_FitHeightTiny(t *testing.T) {
	for _, height := range []int{1, 2, 3} {
		got := fitStatusHeight("a\nb\nc\nd\ne", height)
		if lines := strings.Split(got, "\n"); len(lines) > height {
			t.Fatalf("height %d produced %d lines: %q", height, len(lines), got)
		}
	}
}
