package explain

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/0xGurg/bigkis/internal/config"
	"github.com/0xGurg/bigkis/internal/state"
)

// Most tests focus on pure-logic aspects of explain; a fake pacman executable
// also exercises the real pacman install probe.

func TestInspect_DeclaredOnly(t *testing.T) {
	const pkg = "bigkis-test-package-not-installed"
	cfg := &config.Config{Pacman: config.Pacman{Packages: []string{pkg}}}
	r := Inspect(pkg, cfg, &state.State{})
	if len(r.Declared) != 1 || r.Declared[0].Plugin != "pacman" {
		t.Errorf("expected declared in pacman, got %v", r.Declared)
	}
	if !strings.Contains(r.StatusLine, "drift") {
		// Declared but not installed -> drift.
		t.Errorf("status = %q, want drift", r.StatusLine)
	}
}

func TestInspect_InstalledPacmanPackageIsInSync(t *testing.T) {
	dir := t.TempDir()
	pacman := filepath.Join(dir, "pacman")
	script := `#!/bin/sh
case "$1 $2" in
  '-Qi qt6-svg')
    printf 'Name : qt6-svg\nVersion : 6.8.0-1\n'
    ;;
  '-Qm qt6-svg') exit 1 ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(pacman, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	const pkg = "qt6-svg"
	cfg := &config.Config{Pacman: config.Pacman{Packages: []string{pkg}}}
	st := &state.State{}
	if err := st.Set("pacman", []string{pkg}); err != nil {
		t.Fatal(err)
	}

	got := Inspect(pkg, cfg, st)
	if got.StatusLine != "in sync" {
		t.Fatalf("status = %q, want in sync", got.StatusLine)
	}
	if len(got.Installed) != 1 || got.Installed[0].Plugin != "pacman" {
		t.Fatalf("installed = %+v, want one pacman install", got.Installed)
	}
	if !reflect.DeepEqual(got.Managed, []string{"pacman"}) {
		t.Fatalf("managed = %v, want [pacman]", got.Managed)
	}
}

func TestInspect_IgnoredShortCircuits(t *testing.T) {
	cfg := &config.Config{Pacman: config.Pacman{Ignored: []string{"opendoas"}}}
	r := Inspect("opendoas", cfg, &state.State{})
	if len(r.Ignored) == 0 {
		t.Fatal("expected ignored entry")
	}
	if !strings.Contains(r.StatusLine, "ignored") {
		t.Errorf("status = %q, want ignored", r.StatusLine)
	}
}

func TestInspect_NodePackageOverride(t *testing.T) {
	cfg := &config.Config{
		Node: config.Node{
			Package: []config.NodePackage{{Name: "@vue/cli", Manager: "yarn"}},
		},
	}
	r := Inspect("@vue/cli", cfg, &state.State{})
	if len(r.Declared) == 0 {
		t.Fatal("expected declared from [[node.package]]")
	}
	if r.Declared[0].Plugin != "node" {
		t.Errorf("plugin = %q, want node", r.Declared[0].Plugin)
	}
}

func TestInspect_ManagedPreviouslyButNoLongerDeclared(t *testing.T) {
	const pkg = "bigkis-test-package-not-installed"
	st := &state.State{}
	if err := st.Set("pacman", []string{pkg}); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	r := Inspect(pkg, cfg, st)
	if len(r.Managed) == 0 {
		t.Errorf("expected managed entry, got %v", r.Managed)
	}
	if !strings.Contains(r.StatusLine, "no longer declared") {
		t.Errorf("status = %q, want 'no longer declared'", r.StatusLine)
	}
}

func TestInspect_RenderIncludesAllSections(t *testing.T) {
	cfg := &config.Config{Pacman: config.Pacman{Packages: []string{"git"}}}
	r := Inspect("git", cfg, &state.State{})
	out := r.Render()
	for _, want := range []string{"package: git", "declared:", "installed:", "managed:", "status:"} {
		if !strings.Contains(out, want) {
			t.Errorf("render missing %q in:\n%s", want, out)
		}
	}
}

func TestDerive_AllBranches(t *testing.T) {
	cases := []struct {
		name     string
		r        Result
		contains string
	}{
		{"ignored", Result{Ignored: []string{"pacman"}}, "ignored"},
		{"in sync", Result{Declared: []Source{{Plugin: "pacman"}}, Installed: []Install{{Plugin: "pacman"}}}, "in sync"},
		{"declared dependency", Result{Declared: []Source{{Plugin: "pacman"}}, Installed: []Install{{Plugin: "pacman", Detail: "native, installed as dependency"}}}, "dependency"},
		{"declared flatpak with pacman dep", Result{Declared: []Source{{Plugin: "flatpak"}}, Installed: []Install{{Plugin: "flatpak", Detail: "system"}, {Plugin: "pacman", Detail: "native, installed as dependency"}}}, "in sync"},
		{"drift declared", Result{Declared: []Source{{Plugin: "pacman"}}}, "declared but not installed"},
		{"drift removed", Result{Managed: []string{"pacman"}, Installed: []Install{{Plugin: "pacman"}}}, "no longer declared"},
		{"unmanaged", Result{Installed: []Install{{Plugin: "pacman"}}}, "unmanaged"},
		{"unknown", Result{}, "unknown"},
		{
			"declared-pacman-installed-flatpak",
			Result{
				Declared:  []Source{{Plugin: "pacman"}},
				Installed: []Install{{Plugin: "flatpak"}},
			},
			"declared via pacman but installed via flatpak",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := derive(c.r)
			if !strings.Contains(got, c.contains) {
				t.Errorf("derive = %q, want substring %q", got, c.contains)
			}
		})
	}
}

func TestInspect_FlatpakUserPackagesAreDeclared(t *testing.T) {
	cfg := &config.Config{
		Flatpak: config.Flatpak{
			UserPackages: map[string][]string{
				"alice": {"com.valvesoftware.Steam"},
			},
		},
	}
	r := Inspect("com.valvesoftware.Steam", cfg, &state.State{})
	if len(r.Declared) == 0 {
		t.Fatalf("expected per-user flatpak to count as declared, got %v", r.Declared)
	}
	if r.Declared[0].Plugin != "flatpak" {
		t.Errorf("plugin = %q, want flatpak", r.Declared[0].Plugin)
	}
	if !strings.Contains(r.Declared[0].Where, "user_packages.alice") {
		t.Errorf("Where = %q, want user_packages.alice scope", r.Declared[0].Where)
	}
}

func TestInspect_DeclaredPacmanDependencyIsDrift(t *testing.T) {
	dir := t.TempDir()
	pacman := filepath.Join(dir, "pacman")
	script := `#!/bin/sh
case "$1 $2" in
  '-Qi qt6-svg')
    printf 'Name : qt6-svg\nVersion : 6.8.0-1\nInstall Reason : Installed as a dependency for another package\n'
    ;;
  '-Qm qt6-svg') exit 1 ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(pacman, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)

	const pkg = "qt6-svg"
	cfg := &config.Config{Pacman: config.Pacman{Packages: []string{pkg}}}
	got := Inspect(pkg, cfg, &state.State{})
	if got.StatusLine == "in sync" || !strings.Contains(got.StatusLine, "dependency") {
		t.Fatalf("status = %q, want dependency drift", got.StatusLine)
	}
}

func TestInspect_ForcesCLocaleForPacmanFields(t *testing.T) {
	dir := t.TempDir()
	pacman := filepath.Join(dir, "pacman")
	script := `#!/bin/sh
case "$1 $2" in
  '-Qm qt6-svg') exit 1 ;;
  '-Qi qt6-svg')
    if [ "$LC_ALL" != "C" ]; then
      printf 'Nom : qt6-svg\nVersion : 6.8.0-1\nRaison : Installé comme dépendance\n'
    else
      printf 'Name : qt6-svg\nVersion : 6.8.0-1\nInstall Reason : Installed as a dependency for another package\n'
    fi
    ;;
  *) exit 2 ;;
esac
`
	if err := os.WriteFile(pacman, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	const pkg = "qt6-svg"
	cfg := &config.Config{Pacman: config.Pacman{Packages: []string{pkg}}}
	got := Inspect(pkg, cfg, &state.State{})
	if !strings.Contains(got.StatusLine, "dependency") {
		t.Fatalf("status = %q, want dependency drift", got.StatusLine)
	}
}
