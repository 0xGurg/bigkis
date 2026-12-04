// Package pacman manages native Arch Linux packages.
package pacman

import (
	"fmt"
	"strings"

	"github.com/0xGurg/bigkis/internal/config"
	"github.com/0xGurg/bigkis/internal/plan"
	"github.com/0xGurg/bigkis/internal/plugin"
	"github.com/0xGurg/bigkis/internal/runner"
	"github.com/0xGurg/bigkis/internal/state"
	"github.com/0xGurg/bigkis/internal/ui"
)

type Pacman struct {
	cachedDiff *plan.Diff
	// runner is consulted by Plan for probes; if nil, Plan creates a fresh
	// runner.New(false). Tests use SetRunner to inject a Fake.
	runner *runner.Runner
}

func New() *Pacman { return &Pacman{} }

// SetRunner injects a runner used by Plan for probes. Intended for tests.
func (p *Pacman) SetRunner(r *runner.Runner) { p.runner = r }

func (p *Pacman) Name() string { return config.PluginPacman }

func (p *Pacman) Available(cfg *config.Config) error {
	if !runner.HasCommand("pacman") {
		return fmt.Errorf("pacman not found on PATH")
	}
	return nil
}

// Probe returns the explicitly-installed native packages.
func (p *Pacman) Probe(r *runner.Runner) ([]string, error) {
	out, err := r.Capture("pacman", "-Qqen")
	if err != nil {
		return nil, err
	}
	return splitLines(out), nil
}

func (p *Pacman) Plan(cfg *config.Config, st *state.State) (plugin.Report, error) {
	r := p.runner
	if r == nil {
		r = runner.New(false)
	}
	actual, err := p.Probe(r)
	if err != nil {
		return plugin.Report{}, fmt.Errorf("probe pacman: %w", err)
	}
	var last []string
	if _, err := st.Get(p.Name(), &last); err != nil {
		return plugin.Report{}, err
	}
	d := plan.Compute(cfg.Pacman.Packages, actual, last, cfg.Pacman.Ignored)
	installed, err := probeInstalled(r)
	if err != nil {
		return plugin.Report{}, fmt.Errorf("probe installed pacman packages: %w", err)
	}
	install, promote := splitInstallAndDependencyInstalled(d.Add, installed)
	d.Add = install
	d.Promote = promote
	p.cachedDiff = &d

	rep := plugin.Report{Plugin: p.Name()}
	for _, name := range install {
		rep.Operations = append(rep.Operations, plugin.Operation{Kind: plugin.OpAdd, Target: name})
	}
	for _, name := range promote {
		rep.Operations = append(rep.Operations, plugin.Operation{Kind: plugin.OpPromote, Target: name})
	}
	for _, name := range d.Remove {
		rep.Operations = append(rep.Operations, plugin.Operation{Kind: plugin.OpRemove, Target: name})
	}
	return rep, nil
}

func (p *Pacman) Upgrade(cfg *config.Config, st *state.State, r *runner.Runner, u *ui.UI) error {
	_ = cfg
	_ = st
	u.Step("pacman: upgrading native packages (sync + update)")
	if _, err := r.Run(runner.Spec{Name: "pacman", Args: []string{"-Syu", "--noconfirm"}, Sudo: true}); err != nil {
		return fmt.Errorf("pacman -Syu: %w", err)
	}
	return nil
}

// PendingUpgrades probes which native packages have newer versions available
// using pacman -Qu. Output format: "package oldver -> newver". pacman -Qu
// exits 0 with empty output when no upgrades are pending; exits 1 when the
// package database hasn't been synced (treated as "no info available").
func (p *Pacman) PendingUpgrades(cfg *config.Config, r *runner.Runner) (plugin.UpgradeReport, error) {
	_ = cfg
	out, err := r.Capture("pacman", "-Qu")
	if err != nil {
		// pacman -Qu exits 1 when databases are stale (no -Sy run). Treat as
		// "no upgrade info available" rather than a hard error.
		if runner.IsExitCode(err, 1) && out == "" {
			return plugin.UpgradeReport{Plugin: p.Name()}, nil
		}
		return plugin.UpgradeReport{}, fmt.Errorf("pacman -Qu: %w", err)
	}
	rep := plugin.UpgradeReport{Plugin: p.Name()}
	for _, line := range splitLines(out) {
		name, detail := parseUpgradeLine(line)
		if name == "" {
			continue
		}
		rep.Operations = append(rep.Operations, plugin.Operation{
			Kind:   plugin.OpUpdate,
			Target: name,
			Detail: detail,
		})
	}
	return rep, nil
}

// parseUpgradeLine parses "package oldver -> newver" output from pacman -Qu.
func parseUpgradeLine(line string) (name string, detail string) {
	// Format: "neovim 0.9.5-1 -> 0.10.0-1"
	parts := strings.SplitN(line, " ", 2)
	if len(parts) < 2 {
		return line, ""
	}
	name = parts[0]
	// The rest is "oldver -> newver"
	verPart := strings.TrimSpace(parts[1])
	return name, verPart
}

func (p *Pacman) Apply(cfg *config.Config, st *state.State, report plugin.Report, r *runner.Runner, u *ui.UI) error {
	if p.cachedDiff == nil {
		return fmt.Errorf("pacman: Apply called before Plan")
	}
	d := *p.cachedDiff
	if err := assertReportMatchesDiff(report, d); err != nil {
		return fmt.Errorf("pacman: %w", err)
	}
	d = diffForReport(report, d)
	if !d.HasChanges() {
		u.Step("pacman: nothing to do")
		return nil
	}

	// Promote declared dependency-installed packages before demoting or
	// pruning anything. Otherwise a declared package that becomes orphaned by
	// a removal in this same apply could be pruned before it is marked explicit.
	if len(d.Promote) > 0 {
		u.Step("pacman: marking %d declared package(s) as explicit", len(d.Promote))
		args := append([]string{"-D", "--asexplicit"}, d.Promote...)
		if _, err := r.Run(runner.Spec{Name: "pacman", Args: args, Sudo: true}); err != nil {
			return fmt.Errorf("pacman -D --asexplicit: %w", err)
		}
	}

	// Demote and prune before installing so that conflicting packages (e.g.
	// replacing "nvidia" with "nvidia-dkms") are gone before the new package
	// is installed. Installing first fails when the new package conflicts
	// with the one still on disk.
	if len(d.Remove) > 0 {
		// Capture pre-existing orphans so the prune below does not yank
		// packages that were already orphans before bigkis touched anything.
		preOrphans, err := captureOrphans(r)
		if err != nil {
			return fmt.Errorf("query existing orphans: %w", err)
		}

		u.Step("pacman: marking %d package(s) as deps", len(d.Remove))
		demoteArgs := append([]string{"-D", "--asdeps"}, d.Remove...)
		if _, err := r.Run(runner.Spec{Name: "pacman", Args: demoteArgs, Sudo: true}); err != nil {
			return fmt.Errorf("pacman -D --asdeps: %w", err)
		}

		protected := declaredSet(cfg)
		mode := cfg.Settings.PruneOrphans
		if mode == "" {
			mode = config.PruneOrphansScoped
		}
		switch mode {
		case config.PruneOrphansNone:
		case config.PruneOrphansAll:
			u.Step("pacman: pruning orphans (all)")
			if err := pruneOrphansExcept(r, nil, protected); err != nil {
				return err
			}
		default: // scoped
			u.Step("pacman: pruning orphans (scoped to this apply)")
			if err := pruneOrphansExcept(r, preOrphans, protected); err != nil {
				return err
			}
		}

		// Pacman does not consider a package that is only an optional
		// dependency to be an orphan, so the prune above can leave a planned
		// removal installed (and demoted) indefinitely. Remove those
		// leftovers explicitly unless a remaining package hard-requires them.
		if err := removePlannedLeftovers(r, d.Remove, u); err != nil {
			return err
		}
	}

	if len(d.Add) > 0 {
		u.Step("pacman: installing %d package(s)", len(d.Add))
		args := append([]string{"-S", "--needed", "--noconfirm"}, d.Add...)
		if _, err := r.Run(runner.Spec{Name: "pacman", Args: args, Sudo: true}); err != nil {
			return fmt.Errorf("pacman -S: %w", err)
		}
	}
	return nil
}

// assertReportMatchesDiff verifies the Report passed to Apply matches the
// Diff captured during Plan. The orchestrator passes the user-confirmed
// Report; we refuse to apply if it disagrees with the cached plan.
func assertReportMatchesDiff(report plugin.Report, d plan.Diff) error {
	declared := map[string]bool{}
	for _, op := range report.Operations {
		key := opKey(op.Kind, op.Target)
		declared[key] = true
	}
	cached := map[string]bool{}
	for _, name := range d.Add {
		cached[opKey(plugin.OpAdd, name)] = true
	}
	for _, name := range d.Promote {
		cached[opKey(plugin.OpPromote, name)] = true
	}
	for _, name := range d.Remove {
		cached[opKey(plugin.OpRemove, name)] = true
	}
	for k := range declared {
		if !cached[k] {
			return fmt.Errorf("report op %q not in cached plan; rerun Plan", k)
		}
	}
	// Relaxed: cached plan may contain ops the user chose to skip (subset
	// report from selective-apply TUI). Only declared→cached is enforced.
	return nil
}

// diffForReport narrows a cached plan to the operations the user confirmed.
// Selective apply can pass a subset of the planned operations.
func diffForReport(report plugin.Report, d plan.Diff) plan.Diff {
	keep := map[string]bool{}
	for _, op := range report.Operations {
		keep[opKey(op.Kind, op.Target)] = true
	}
	filter := func(items []string, kind plugin.OpKind) []string {
		var out []string
		for _, item := range items {
			if keep[opKey(kind, item)] {
				out = append(out, item)
			}
		}
		return out
	}
	return plan.Diff{
		Add:     filter(d.Add, plugin.OpAdd),
		Remove:  filter(d.Remove, plugin.OpRemove),
		Promote: filter(d.Promote, plugin.OpPromote),
		Keep:    d.Keep,
	}
}

func opKey(kind plugin.OpKind, target string) string {
	prefix := "+"
	switch kind {
	case plugin.OpRemove:
		prefix = "-"
	case plugin.OpPromote:
		prefix = "="
	case plugin.OpDemote:
		prefix = "~"
	}
	return prefix + target
}

// probeInstalled returns every native package on the system, including those
// installed only to satisfy dependencies.
func probeInstalled(r *runner.Runner) (map[string]struct{}, error) {
	out, err := r.Capture("pacman", "-Qq")
	if err != nil {
		return nil, err
	}
	set := make(map[string]struct{}, len(out))
	for _, name := range splitLines(out) {
		set[name] = struct{}{}
	}
	return set, nil
}

// splitInstallAndDependencyInstalled separates declared additions into packages
// that need a fresh install and packages that are already present as deps.
func splitInstallAndDependencyInstalled(adds []string, installed map[string]struct{}) (install, dependencyInstalled []string) {
	for _, name := range adds {
		if _, ok := installed[name]; ok {
			dependencyInstalled = append(dependencyInstalled, name)
		} else {
			install = append(install, name)
		}
	}
	return install, dependencyInstalled
}

func (p *Pacman) PersistState(cfg *config.Config, st *state.State) error {
	declared := dedupAndFilter(cfg.Pacman.Packages, cfg.Pacman.Ignored)
	return st.Set(p.Name(), declared)
}

// removePlannedLeftovers removes packages that were planned for removal but
// survived the orphan prune. It leaves anything a remaining package
// hard-requires, including when dependents cannot be determined.
func removePlannedLeftovers(r *runner.Runner, planned []string, u *ui.UI) error {
	if len(planned) == 0 {
		return nil
	}
	installed, err := probeInstalled(r)
	if err != nil {
		return fmt.Errorf("probe installed packages: %w", err)
	}
	var removable []string
	for _, name := range planned {
		if _, ok := installed[name]; !ok {
			continue
		}
		required, ok, err := hardRequiredBy(r, name)
		if err != nil {
			return err
		}
		if !ok {
			u.Warn("pacman: leaving %s installed (could not determine dependents)", name)
			continue
		}
		if required != "" {
			u.Warn("pacman: leaving %s installed (required by %s)", name, required)
			continue
		}
		removable = append(removable, name)
	}
	if len(removable) == 0 {
		return nil
	}
	u.Step("pacman: removing %d leftover package(s)", len(removable))
	args := append([]string{"-Rns", "--noconfirm"}, removable...)
	if _, err := r.Run(runner.Spec{Name: "pacman", Args: args, Sudo: true}); err != nil {
		return fmt.Errorf("pacman -Rns leftovers: %w", err)
	}
	return nil
}

// hardRequiredBy returns the packages that hard-depend on name. Optional
// dependents do not block removal. The bool is false when the field cannot be
// read, so callers can leave the package installed.
func hardRequiredBy(r *runner.Runner, name string) (required string, ok bool, err error) {
	res, err := r.Run(runner.Spec{
		Name: "pacman", Args: []string{"-Qi", name}, Sudo: true,
		CaptureOutput: true,
		Env:           map[string]string{"LC_ALL": "C"},
	})
	if err != nil {
		return "", false, fmt.Errorf("pacman -Qi %s: %w", name, err)
	}
	for _, line := range strings.Split(res.Stdout, "\n") {
		key, value, found := strings.Cut(line, ":")
		if !found || strings.TrimSpace(key) != "Required By" {
			continue
		}
		value = strings.TrimSpace(value)
		if value == "" || value == "None" {
			return "", true, nil
		}
		return value, true, nil
	}
	return "", false, nil
}

// captureOrphans returns the current set of orphan packages on the system.
// pacman -Qdtq exits with status 1 when there are no orphans, which we treat
// as an empty set rather than an error.
func captureOrphans(r *runner.Runner) (map[string]struct{}, error) {
	out, err := r.Capture("pacman", "-Qdtq")
	if err != nil {
		if runner.IsExitCode(err, 1) {
			return map[string]struct{}{}, nil
		}
		return nil, err
	}
	set := map[string]struct{}{}
	for _, name := range splitLines(out) {
		set[name] = struct{}{}
	}
	return set, nil
}

// pruneOrphans removes packages that are now installed only as dependencies
// of nothing. When preExisting is non-nil, orphans whose names are in that
// set are left alone (they were orphans before this apply). It loops because
// removing an orphan may orphan more.
func pruneOrphans(r *runner.Runner, preExisting map[string]struct{}) error {
	return pruneOrphansExcept(r, preExisting, nil)
}

// pruneOrphansExcept also protects declared packages, which may look orphaned
// while their explicit flag is still being reconciled.
func pruneOrphansExcept(r *runner.Runner, preExisting, protected map[string]struct{}) error {
	for {
		current, err := captureOrphans(r)
		if err != nil {
			return fmt.Errorf("query orphans: %w", err)
		}
		var toRemove []string
		for name := range current {
			if preExisting != nil {
				if _, was := preExisting[name]; was {
					continue
				}
			}
			if protected != nil {
				if _, declared := protected[name]; declared {
					continue
				}
			}
			toRemove = append(toRemove, name)
		}
		if len(toRemove) == 0 {
			return nil
		}
		args := append([]string{"-Rns", "--noconfirm"}, toRemove...)
		if _, err := r.Run(runner.Spec{Name: "pacman", Args: args, Sudo: true}); err != nil {
			return fmt.Errorf("pacman -Rns orphans: %w", err)
		}
	}
}

func splitLines(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}

func declaredSet(cfg *config.Config) map[string]struct{} {
	set := map[string]struct{}{}
	for _, name := range cfg.Pacman.Packages {
		set[name] = struct{}{}
	}
	for _, name := range cfg.Pacman.Ignored {
		set[name] = struct{}{}
	}
	return set
}

func dedupAndFilter(items, ignored []string) []string {
	ig := map[string]struct{}{}
	for _, x := range ignored {
		ig[x] = struct{}{}
	}
	seen := map[string]struct{}{}
	var out []string
	for _, x := range items {
		if _, skip := ig[x]; skip {
			continue
		}
		if _, dup := seen[x]; dup {
			continue
		}
		seen[x] = struct{}{}
		out = append(out, x)
	}
	return out
}
