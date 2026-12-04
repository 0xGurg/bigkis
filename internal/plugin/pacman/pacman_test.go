package pacman

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/0xGurg/bigkis/internal/config"
	"github.com/0xGurg/bigkis/internal/explain"
	"github.com/0xGurg/bigkis/internal/plugin"
	"github.com/0xGurg/bigkis/internal/runner"
	"github.com/0xGurg/bigkis/internal/state"
	"github.com/0xGurg/bigkis/internal/ui"
)

func TestSplitLines(t *testing.T) {
	in := "git\nneovim\n\nwget\n"
	got := splitLines(in)
	want := []string{"git", "neovim", "wget"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSplitLines_Empty(t *testing.T) {
	if got := splitLines(""); len(got) != 0 {
		t.Errorf("expected empty, got %v", got)
	}
}

func TestSplitLines_TrimsWhitespace(t *testing.T) {
	in := "  git  \n  \nneovim\t\n"
	got := splitLines(in)
	if !reflect.DeepEqual(got, []string{"git", "neovim"}) {
		t.Errorf("got %v", got)
	}
}

func TestDedupAndFilter(t *testing.T) {
	got := dedupAndFilter(
		[]string{"git", "yay", "git", "neovim", "yay"},
		[]string{"yay"},
	)
	want := []string{"git", "neovim"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestDedupAndFilter_OrderPreserved(t *testing.T) {
	got := dedupAndFilter([]string{"c", "a", "b", "a"}, nil)
	want := []string{"c", "a", "b"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("order not preserved: %v", got)
	}
}

// silentUI returns a UI that discards output. Tests use this so they can
// assert on argv without log noise; warnings still go to /dev/null.
func silentUI() *ui.UI { return ui.New(io.Discard, &bytes.Buffer{}, false, true) }

// stubLookPath replaces runner.LookPath for the duration of t so HasCommand
// returns true for any binary name without consulting the real PATH.
func stubLookPath(t *testing.T) {
	t.Helper()
	prev := runner.LookPath
	runner.LookPath = func(name string) (string, error) { return "/usr/bin/" + name, nil }
	t.Cleanup(func() { runner.LookPath = prev })
}

func TestPlan_RemovalRequiresLastApplied(t *testing.T) {
	stubLookPath(t)
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 && args[0] == "-Qqen" {
			// Both packages are installed but bigkis has no prior state, so
			// no removals should be planned (first-run safety).
			return "git\nneovim\n", "", 0, nil
		}
		return "", "", 0, nil
	}

	p := New()
	p.SetRunner(f.Runner)
	cfg := &config.Config{Pacman: config.Pacman{Packages: []string{"git"}}}
	st := &state.State{}
	report, err := p.Plan(cfg, st)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(report.Operations) != 0 {
		t.Errorf("first-run with no lastApplied should not propose removals, got %+v", report.Operations)
	}
}

func TestPlan_AddAndRemoveAfterPriorState(t *testing.T) {
	stubLookPath(t)
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen":
				return "neovim\n", "", 0, nil
			case "-Qq":
				return "neovim\n", "", 0, nil
			}
		}
		return "", "", 0, nil
	}
	p := New()
	p.SetRunner(f.Runner)

	cfg := &config.Config{Pacman: config.Pacman{Packages: []string{"git"}}}
	st := &state.State{}
	if err := st.Set("pacman", []string{"neovim"}); err != nil {
		t.Fatalf("seed state: %v", err)
	}
	report, err := p.Plan(cfg, st)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	gotKinds := map[string]string{}
	for _, op := range report.Operations {
		k := "add"
		if op.Kind == plugin.OpRemove {
			k = "remove"
		}
		gotKinds[op.Target] = k
	}
	if gotKinds["git"] != "add" || gotKinds["neovim"] != "remove" {
		t.Errorf("unexpected ops: %+v", report.Operations)
	}
}

func TestApply_RejectsCallBeforePlan(t *testing.T) {
	p := New()
	err := p.Apply(&config.Config{}, &state.State{}, plugin.Report{}, runner.NewFake().Runner, silentUI())
	if err == nil || !strings.Contains(err.Error(), "before Plan") {
		t.Errorf("expected before-Plan error, got %v", err)
	}
}

func TestApply_AddIssuesPacmanS(t *testing.T) {
	stubLookPath(t)
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen", "-Qq":
				return "", "", 0, nil
			}
		}
		return "", "", 0, nil
	}
	p := New()
	p.SetRunner(f.Runner)
	cfg := &config.Config{
		Pacman:   config.Pacman{Packages: []string{"git"}},
		Settings: config.Settings{PruneOrphans: config.PruneOrphansScoped},
	}
	report, err := p.Plan(cfg, &state.State{})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	// Apply uses a separate runner so the probe calls and apply calls don't
	// share Calls; that mirrors how main.go wires things.
	applyR := runner.NewFake()
	if err := p.Apply(cfg, &state.State{}, report, applyR.Runner, silentUI()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	if len(applyR.Calls) != 1 {
		t.Fatalf("expected 1 call (pacman -S), got %d: %+v", len(applyR.Calls), applyR.Calls)
	}
	got := applyR.Calls[0]
	if got.Name != "pacman" || !got.Sudo {
		t.Errorf("expected sudo pacman, got %+v", got)
	}
	wantArgs := []string{"-S", "--needed", "--noconfirm", "git"}
	if !reflect.DeepEqual(got.Args, wantArgs) {
		t.Errorf("argv = %v, want %v", got.Args, wantArgs)
	}
}

func TestApply_RemoveDemotesAndScopedPrunes(t *testing.T) {
	stubLookPath(t)
	planF := runner.NewFake()
	planF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 && args[0] == "-Qqen" {
			return "git\nneovim\n", "", 0, nil
		}
		return "", "", 0, nil
	}
	p := New()
	p.SetRunner(planF.Runner)

	cfg := &config.Config{
		Pacman:   config.Pacman{Packages: []string{"git"}},
		Settings: config.Settings{PruneOrphans: config.PruneOrphansScoped},
	}
	st := &state.State{}
	if err := st.Set("pacman", []string{"git", "neovim"}); err != nil {
		t.Fatalf("seed state: %v", err)
	}
	report, err := p.Plan(cfg, st)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	applyF := runner.NewFake()
	// Sequence: -Qdtq (preExisting), -D --asdeps, -Qdtq, -Rns ...
	calls := 0
	applyF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 && args[0] == "-Qdtq" {
			calls++
			switch calls {
			case 1:
				// Pre-existing orphan: leftover-orphan was already an orphan
				// before this apply, scoped prune must NOT remove it.
				return "leftover-orphan\n", "", 0, nil
			case 2:
				// After demote: previous + neovim now orphaned.
				return "leftover-orphan\nneovim\n", "", 0, nil
			default:
				// Loop termination: only the pre-existing orphan remains.
				return "leftover-orphan\n", "", 0, nil
			}
		}
		return "", "", 0, nil
	}

	if err := p.Apply(cfg, st, report, applyF.Runner, silentUI()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// Find the -Rns call and confirm it ONLY contains neovim, not the
	// pre-existing orphan.
	var rns *runner.FakeCall
	for i, c := range applyF.Calls {
		if len(c.Args) > 0 && c.Args[0] == "-Rns" {
			rns = &applyF.Calls[i]
			break
		}
	}
	if rns == nil {
		t.Fatalf("expected pacman -Rns call, got %+v", applyF.Calls)
	}
	wantArgs := []string{"-Rns", "--noconfirm", "neovim"}
	if !reflect.DeepEqual(rns.Args, wantArgs) {
		t.Errorf("scoped prune leaked: argv=%v, want %v", rns.Args, wantArgs)
	}
}

func TestPruneOrphans_NoOrphansExitOneIsNotAnError(t *testing.T) {
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		// Mimic pacman -Qdtq returning exit 1 with empty output.
		return "", "", 1, runner.NewExitError(1, "exit status 1")
	}
	if err := pruneOrphans(f.Runner, nil); err != nil {
		t.Errorf("RC=1 should be treated as 'no orphans', got error: %v", err)
	}
}

func TestPruneOrphans_OtherExitCodePropagates(t *testing.T) {
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		return "", "database lock", 2, runner.NewExitError(2, "exit status 2")
	}
	err := pruneOrphans(f.Runner, nil)
	if err == nil {
		t.Fatal("expected error for RC=2")
	}
	if errors.Is(err, nil) {
		t.Fatal("expected wrapped error")
	}
}

func TestApply_AcceptsSubsetReport(t *testing.T) {
	stubLookPath(t)
	planF := runner.NewFake()
	planF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen", "-Qq":
				return "", "", 0, nil
			}
		}
		return "", "", 0, nil
	}
	p := New()
	p.SetRunner(planF.Runner)
	cfg := &config.Config{
		Pacman:   config.Pacman{Packages: []string{"git", "neovim"}},
		Settings: config.Settings{PruneOrphans: config.PruneOrphansNone},
	}
	report, err := p.Plan(cfg, &state.State{})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(report.Operations) < 2 {
		t.Fatalf("expected at least 2 ops, got %d", len(report.Operations))
	}
	// Trim to a subset (keep only the first op, discard the rest).
	report.Operations = report.Operations[:1]

	applyF := runner.NewFake()
	if err := p.Apply(cfg, &state.State{}, report, applyF.Runner, silentUI()); err != nil {
		t.Fatalf("Apply with subset report should succeed, got: %v", err)
	}
	if len(applyF.Calls) != 1 {
		t.Fatalf("subset apply should issue one call, got %+v", applyF.Calls)
	}
	want := []string{"-S", "--needed", "--noconfirm", "git"}
	if !reflect.DeepEqual(applyF.Calls[0].Args, want) {
		t.Fatalf("argv = %v, want %v", applyF.Calls[0].Args, want)
	}
}

func TestApply_DemotesBeforeInstalling(t *testing.T) {
	// When replacing "nvidia" with "nvidia-dkms", the demote+prune must
	// happen before the install so the conflicting package is gone.
	stubLookPath(t)
	planF := runner.NewFake()
	planF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen":
				return "nvidia\n", "", 0, nil
			case "-Qq":
				return "nvidia\n", "", 0, nil
			}
		}
		return "", "", 0, nil
	}
	p := New()
	p.SetRunner(planF.Runner)

	cfg := &config.Config{
		Pacman:   config.Pacman{Packages: []string{"nvidia-dkms"}},
		Settings: config.Settings{PruneOrphans: config.PruneOrphansScoped},
	}
	st := &state.State{}
	if err := st.Set("pacman", []string{"nvidia"}); err != nil {
		t.Fatalf("seed state: %v", err)
	}
	report, err := p.Plan(cfg, st)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	applyF := runner.NewFake()
	calls := 0
	applyF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 && args[0] == "-Qdtq" {
			calls++
			switch calls {
			case 1:
				return "nvidia\n", "", 0, nil // pre-existing orphan
			default:
				return "", "", 1, runner.NewExitError(1, "exit status 1")
			}
		}
		return "", "", 0, nil
	}

	if err := p.Apply(cfg, st, report, applyF.Runner, silentUI()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	// Find the -D --asdeps and -S calls and verify order.
	demoteIdx, installIdx := -1, -1
	for i, c := range applyF.Calls {
		if len(c.Args) > 0 && c.Args[0] == "-D" {
			demoteIdx = i
		}
		if len(c.Args) > 0 && c.Args[0] == "-S" {
			installIdx = i
		}
	}
	if demoteIdx == -1 {
		t.Fatal("expected pacman -D --asdeps call")
	}
	if installIdx == -1 {
		t.Fatal("expected pacman -S call")
	}
	if demoteIdx > installIdx {
		t.Errorf("demote (index %d) should come before install (index %d)", demoteIdx, installIdx)
	}
}

func TestUpgrade_RunsSyu(t *testing.T) {
	stubLookPath(t)
	p := New()
	f := runner.NewFake()
	if err := p.Upgrade(&config.Config{}, &state.State{}, f.Runner, silentUI()); err != nil {
		t.Fatalf("Upgrade: %v", err)
	}
	if len(f.Calls) != 1 {
		t.Fatalf("expected 1 call, got %+v", f.Calls)
	}
	c := f.Calls[0]
	if c.Name != "pacman" || !c.Sudo || c.User != "" {
		t.Errorf("unexpected call: %+v", c)
	}
	want := []string{"-Syu", "--noconfirm"}
	if !reflect.DeepEqual(c.Args, want) {
		t.Errorf("argv = %v, want %v", c.Args, want)
	}
}

func TestPlan_TracksDependencyOnlyPackagesAsPromotions(t *testing.T) {
	stubLookPath(t)
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen":
				return "", "", 0, nil
			case "-Qq":
				return "qt6-svg\n", "", 0, nil
			}
		}
		return "", "", 0, nil
	}

	p := New()
	p.SetRunner(f.Runner)
	cfg := &config.Config{Pacman: config.Pacman{Packages: []string{"qt6-svg"}}}
	report, err := p.Plan(cfg, &state.State{})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(report.Operations) != 1 || report.Operations[0].Kind != plugin.OpPromote || report.Operations[0].Target != "qt6-svg" {
		t.Fatalf("expected promote qt6-svg, got %+v", report.Operations)
	}
	if len(p.cachedDiff.Add) != 0 {
		t.Fatalf("expected no install adds, got %v", p.cachedDiff.Add)
	}
	if !reflect.DeepEqual(p.cachedDiff.Promote, []string{"qt6-svg"}) {
		t.Fatalf("promote = %v", p.cachedDiff.Promote)
	}
}

func TestApply_PromotesDependencyOnlyPackages(t *testing.T) {
	stubLookPath(t)
	planF := runner.NewFake()
	planF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen":
				return "", "", 0, nil
			case "-Qq":
				return "qt6-svg\n", "", 0, nil
			}
		}
		return "", "", 0, nil
	}

	p := New()
	p.SetRunner(planF.Runner)
	cfg := &config.Config{
		Pacman:   config.Pacman{Packages: []string{"qt6-svg"}},
		Settings: config.Settings{PruneOrphans: config.PruneOrphansNone},
	}
	report, err := p.Plan(cfg, &state.State{})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	applyF := runner.NewFake()
	if err := p.Apply(cfg, &state.State{}, report, applyF.Runner, silentUI()); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	if len(applyF.Calls) != 1 {
		t.Fatalf("expected one promotion call, got %+v", applyF.Calls)
	}
	want := []string{"-D", "--asexplicit", "qt6-svg"}
	if !reflect.DeepEqual(applyF.Calls[0].Args, want) {
		t.Fatalf("argv = %v, want %v", applyF.Calls[0].Args, want)
	}
}

func TestDependencyInstalledDeclarationConvergesAcrossApplies(t *testing.T) {
	fakeBin := t.TempDir()
	explicitMarker := filepath.Join(fakeBin, "qt6-explicit")
	t.Setenv("QT6_EXPLICIT_MARKER", explicitMarker)
	fakePacman := filepath.Join(fakeBin, "pacman")
	if err := os.WriteFile(fakePacman, []byte(`#!/bin/sh
case "$1 $2" in
  '-Qi qt6-svg')
    printf 'Name : qt6-svg\nVersion : 6.8.0-1\n'
    if [ -f "$QT6_EXPLICIT_MARKER" ]; then
      printf 'Install Reason : Explicitly installed\n'
    else
      printf 'Install Reason : Installed as a dependency for another package\n'
    fi
    ;;
  '-Qm qt6-svg') exit 1 ;;
  *) exit 2 ;;
esac
`), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fakeBin)

	gitInstalled := false
	qt6Explicit := false
	probe := runner.NewFake()
	probe.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen":
				var explicit string
				if qt6Explicit {
					explicit = "qt6-svg\n"
				}
				if gitInstalled {
					explicit += "git\n"
				}
				return explicit, "", 0, nil
			case "-Qq":
				installed := "qt6-svg\n"
				if gitInstalled {
					installed += "git\n"
				}
				return installed, "", 0, nil
			}
		}
		return "", "", 0, nil
	}

	p := New()
	p.SetRunner(probe.Runner)
	cfg := &config.Config{
		Pacman: config.Pacman{Packages: []string{"qt6-svg", "git"}},
	}
	st := &state.State{}
	if got := explain.Inspect("qt6-svg", cfg, st).StatusLine; !strings.Contains(got, "dependency") {
		t.Fatalf("explain before first apply = %q, want dependency drift", got)
	}

	for apply := 1; apply <= 2; apply++ {
		report, err := p.Plan(cfg, st)
		if err != nil {
			t.Fatalf("Plan before apply #%d: %v", apply, err)
		}
		if apply == 1 {
			if got := p.cachedDiff.Promote; !reflect.DeepEqual(got, []string{"qt6-svg"}) {
				t.Fatalf("dependency-installed packages before first apply = %v, want [qt6-svg]", got)
			}
			got := map[plugin.OpKind]string{}
			for _, op := range report.Operations {
				got[op.Kind] = op.Target
			}
			if got[plugin.OpPromote] != "qt6-svg" || got[plugin.OpAdd] != "git" {
				t.Fatalf("first plan = %+v, want promote qt6-svg and add git", report.Operations)
			}
		} else {
			if got := p.cachedDiff.Promote; len(got) != 0 {
				t.Fatalf("dependency-installed after first apply = %v, want none", got)
			}
			if len(report.Operations) != 0 {
				t.Fatalf("status after first apply reported drift: %+v", report.Operations)
			}
		}

		applyRunner := runner.NewFake()
		applyRunner.Respond = func(name string, args []string) (string, string, int, error) {
			if name == "pacman" && len(args) == 3 && args[0] == "-D" && args[1] == "--asexplicit" && args[2] == "qt6-svg" {
				qt6Explicit = true
				_ = os.WriteFile(explicitMarker, []byte("explicit\n"), 0o644)
			}
			if name == "pacman" && len(args) == 4 && args[0] == "-S" && args[3] == "git" {
				gitInstalled = true
			}
			return "", "", 0, nil
		}
		if err := p.Apply(cfg, st, report, applyRunner.Runner, silentUI()); err != nil {
			t.Fatalf("Apply #%d: %v", apply, err)
		}
		if apply == 1 {
			want := [][]string{
				{"-D", "--asexplicit", "qt6-svg"},
				{"-S", "--needed", "--noconfirm", "git"},
			}
			if len(applyRunner.Calls) != len(want) {
				t.Fatalf("first apply calls = %+v, want %v", applyRunner.Calls, want)
			}
			for i := range want {
				if !reflect.DeepEqual(applyRunner.Calls[i].Args, want[i]) {
					t.Fatalf("call %d = %v, want %v", i, applyRunner.Calls[i].Args, want[i])
				}
			}
		} else if len(applyRunner.Calls) != 0 {
			t.Fatalf("second apply issued pacman commands: %+v", applyRunner.Calls)
		}
		if err := p.PersistState(cfg, st); err != nil {
			t.Fatalf("PersistState #%d: %v", apply, err)
		}
		var persisted []string
		if found, err := st.Get("pacman", &persisted); err != nil || !found {
			t.Fatalf("state after apply #%d: found=%t err=%v", apply, found, err)
		}
		if !reflect.DeepEqual(persisted, []string{"qt6-svg", "git"}) {
			t.Fatalf("persisted packages after apply #%d = %v", apply, persisted)
		}
		if apply == 1 {
			explained := explain.Inspect("qt6-svg", cfg, st)
			if explained.StatusLine != "in sync" {
				t.Fatalf("explain after first apply = %q, want in sync", explained.StatusLine)
			}
		}
	}

	report, err := p.Plan(cfg, st)
	if err != nil {
		t.Fatalf("status after two applies: %v", err)
	}
	if len(report.Operations) != 0 {
		t.Fatalf("status after two applies reported drift: %+v", report.Operations)
	}
	explained := explain.Inspect("qt6-svg", cfg, st)
	if explained.StatusLine != "in sync" {
		t.Fatalf("explain after two applies = %q, want in sync", explained.StatusLine)
	}
}

func TestPlan_InstalledProbeFailureReturnsError(t *testing.T) {
	stubLookPath(t)
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen":
				return "", "", 0, nil
			case "-Qq":
				return "", "database unavailable", 1, errors.New("exit status 1")
			}
		}
		return "", "", 0, nil
	}

	p := New()
	p.SetRunner(f.Runner)
	_, err := p.Plan(&config.Config{Pacman: config.Pacman{Packages: []string{"qt6-svg"}}}, &state.State{})
	if err == nil || !strings.Contains(err.Error(), "probe installed pacman packages") {
		t.Fatalf("Plan error = %v, want installed-probe context", err)
	}
}

func TestPendingUpgrades_ParsesOutput(t *testing.T) {
	stubLookPath(t)
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) >= 1 && args[0] == "-Qu" {
			return "neovim 0.9.5-1 -> 0.10.0-1\ngit 2.44.0-1 -> 2.45.0-1\n", "", 0, nil
		}
		return "", "", 0, nil
	}
	p := New()
	rep, err := p.PendingUpgrades(&config.Config{}, f.Runner)
	if err != nil {
		t.Fatalf("PendingUpgrades: %v", err)
	}
	if rep.Plugin != "pacman" {
		t.Errorf("Plugin = %q, want pacman", rep.Plugin)
	}
	if len(rep.Operations) != 2 {
		t.Fatalf("got %d ops, want 2", len(rep.Operations))
	}
	if rep.Operations[0].Kind != plugin.OpUpdate {
		t.Error("op should be OpUpdate")
	}
	if rep.Operations[0].Target != "neovim" {
		t.Errorf("Target = %q", rep.Operations[0].Target)
	}
	if !strings.Contains(rep.Operations[0].Detail, "0.9.5-1 -> 0.10.0-1") {
		t.Error("missing version detail")
	}
	if rep.Operations[1].Target != "git" {
		t.Errorf("Target = %q", rep.Operations[1].Target)
	}
	if !rep.HasUpgrades() {
		t.Error("HasUpgrades should be true")
	}
}

func TestPendingUpgrades_StaleDbReturnsEmptyReport(t *testing.T) {
	stubLookPath(t)
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) >= 1 && args[0] == "-Qu" {
			// Exit 1 with empty stdout = stale DB
			return "", "", 1, runner.NewExitError(1, "exit status 1")
		}
		return "", "", 0, nil
	}
	p := New()
	rep, err := p.PendingUpgrades(&config.Config{}, f.Runner)
	if err != nil {
		t.Fatalf("stale DB should not be an error: %v", err)
	}
	if len(rep.Operations) != 0 {
		t.Errorf("expected 0 ops for stale DB, got %d", len(rep.Operations))
	}
	if rep.HasUpgrades() {
		t.Error("HasUpgrades should be false for stale DB")
	}
}

func TestPendingUpgrades_NoUpgradesReturnsEmptyReport(t *testing.T) {
	stubLookPath(t)
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) >= 1 && args[0] == "-Qu" {
			return "", "", 0, nil
		}
		return "", "", 0, nil
	}
	p := New()
	rep, err := p.PendingUpgrades(&config.Config{}, f.Runner)
	if err != nil {
		t.Fatalf("PendingUpgrades: %v", err)
	}
	if len(rep.Operations) != 0 {
		t.Errorf("expected 0 ops, got %d", len(rep.Operations))
	}
	if rep.HasUpgrades() {
		t.Error("HasUpgrades should be false")
	}
}

func TestPendingUpgrades_CommandFailsReturnsError(t *testing.T) {
	stubLookPath(t)
	f := runner.NewFake()
	f.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) >= 1 && args[0] == "-Qu" {
			return "some error output", "", 127, runner.NewExitError(127, "command failed")
		}
		return "", "", 0, nil
	}
	p := New()
	_, err := p.PendingUpgrades(&config.Config{}, f.Runner)
	if err == nil {
		t.Fatal("expected error for exit 127")
	}
}

func TestApply_SubsetRemovalDoesNotPruneDeclaredDependency(t *testing.T) {
	stubLookPath(t)
	planF := runner.NewFake()
	planF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen":
				return "neovim\n", "", 0, nil
			case "-Qq":
				return "neovim\nqt6-svg\n", "", 0, nil
			}
		}
		return "", "", 0, nil
	}
	p := New()
	p.SetRunner(planF.Runner)
	cfg := &config.Config{
		Pacman:   config.Pacman{Packages: []string{"qt6-svg"}},
		Settings: config.Settings{PruneOrphans: config.PruneOrphansScoped},
	}
	st := &state.State{}
	if err := st.Set("pacman", []string{"neovim", "qt6-svg"}); err != nil {
		t.Fatal(err)
	}
	report, err := p.Plan(cfg, st)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	// User unchecks the promote and keeps only the removal.
	report.Operations = []plugin.Operation{{Kind: plugin.OpRemove, Target: "neovim"}}

	applyF := runner.NewFake()
	pruneCalls := 0
	applyF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 && args[0] == "-Qdtq" {
			pruneCalls++
			switch pruneCalls {
			case 1:
				return "", "", 0, nil
			case 2:
				return "neovim\nqt6-svg\n", "", 0, nil
			default:
				return "qt6-svg\n", "", 0, nil
			}
		}
		return "", "", 0, nil
	}
	if err := p.Apply(cfg, st, report, applyF.Runner, silentUI()); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	var rns *runner.FakeCall
	for i, c := range applyF.Calls {
		if len(c.Args) > 0 && c.Args[0] == "-Rns" {
			rns = &applyF.Calls[i]
		}
	}
	if rns == nil {
		t.Fatalf("expected a prune, got %+v", applyF.Calls)
	}
	if !reflect.DeepEqual(rns.Args, []string{"-Rns", "--noconfirm", "neovim"}) {
		t.Fatalf("prune argv = %v, want only neovim", rns.Args)
	}
}

func TestApply_RemovesPlannedLeftoverThatIsNotOrphan(t *testing.T) {
	stubLookPath(t)
	planF := runner.NewFake()
	planF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen", "-Qq":
				return "neovim\nnpm\n", "", 0, nil
			}
		}
		return "", "", 0, nil
	}
	p := New()
	p.SetRunner(planF.Runner)
	cfg := &config.Config{
		Pacman:   config.Pacman{Packages: []string{"neovim"}},
		Settings: config.Settings{PruneOrphans: config.PruneOrphansScoped},
	}
	st := &state.State{}
	if err := st.Set("pacman", []string{"neovim", "npm"}); err != nil {
		t.Fatal(err)
	}
	report, err := p.Plan(cfg, st)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	applyF := runner.NewFake()
	applyF.Respond = func(name string, args []string) (string, string, int, error) {
		if name != "pacman" {
			return "", "", 0, nil
		}
		switch {
		case len(args) == 1 && args[0] == "-Qdtq":
			// npm is not an orphan: optional dependents keep it out of -Qdt.
			return "", "", 1, runner.NewExitError(1, "exit status 1")
		case len(args) == 1 && args[0] == "-Qq":
			return "neovim\nnpm\n", "", 0, nil
		case len(args) == 2 && args[0] == "-Qi":
			return "Name            : npm\nRequired By     : None\n", "", 0, nil
		}
		return "", "", 0, nil
	}
	if err := p.Apply(cfg, st, report, applyF.Runner, silentUI()); err != nil {
		t.Fatalf("Apply: %v", err)
	}

	var rns *runner.FakeCall
	for i, c := range applyF.Calls {
		if len(c.Args) > 0 && c.Args[0] == "-Rns" {
			rns = &applyF.Calls[i]
		}
	}
	if rns == nil {
		t.Fatalf("expected npm to be removed, got %+v", applyF.Calls)
	}
	if !reflect.DeepEqual(rns.Args, []string{"-Rns", "--noconfirm", "npm"}) {
		t.Fatalf("remove argv = %v, want npm", rns.Args)
	}
}

func TestApply_LeavesHardRequiredLeftover(t *testing.T) {
	stubLookPath(t)
	planF := runner.NewFake()
	planF.Respond = func(name string, args []string) (string, string, int, error) {
		if name == "pacman" && len(args) == 1 {
			switch args[0] {
			case "-Qqen", "-Qq":
				return "neovim\nnpm\n", "", 0, nil
			}
		}
		return "", "", 0, nil
	}
	p := New()
	p.SetRunner(planF.Runner)
	cfg := &config.Config{
		Pacman:   config.Pacman{Packages: []string{"neovim"}},
		Settings: config.Settings{PruneOrphans: config.PruneOrphansScoped},
	}
	st := &state.State{}
	if err := st.Set("pacman", []string{"neovim", "npm"}); err != nil {
		t.Fatal(err)
	}
	report, err := p.Plan(cfg, st)
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}

	applyF := runner.NewFake()
	applyF.Respond = func(name string, args []string) (string, string, int, error) {
		if name != "pacman" {
			return "", "", 0, nil
		}
		switch {
		case len(args) == 1 && args[0] == "-Qdtq":
			return "", "", 1, runner.NewExitError(1, "exit status 1")
		case len(args) == 1 && args[0] == "-Qq":
			return "neovim\nnpm\n", "", 0, nil
		case len(args) == 2 && args[0] == "-Qi":
			return "Name            : npm\nRequired By     : neovim\n", "", 0, nil
		}
		return "", "", 0, nil
	}
	if err := p.Apply(cfg, st, report, applyF.Runner, silentUI()); err != nil {
		t.Fatalf("Apply: %v", err)
	}
	for _, c := range applyF.Calls {
		if len(c.Args) > 0 && c.Args[0] == "-Rns" {
			t.Fatalf("hard-required package must not be removed: %+v", c)
		}
	}
}
