package model

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/stanlyzoolo/keepkit/internal/discovery"
	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/ui"
	"github.com/stanlyzoolo/keepkit/internal/updater"
	"github.com/stanlyzoolo/keepkit/internal/version"
)

func sampleSources() []discovery.Source {
	return []discovery.Source{
		{Manager: "brew", Items: []discovery.Item{
			{Ref: discovery.Ref{Manager: "brew", Command: "rg", Package: "ripgrep"}, Repo: "github.com/BurntSushi/ripgrep", Version: "14.1.1"},
			{Ref: discovery.Ref{Manager: "brew", Command: "bat", Package: "bat"}, Version: "0.25"},
			{Ref: discovery.Ref{Manager: "brew", Command: "pcre2", Package: "pcre2"}, Version: "10.43", Dependency: true},
		}},
		{Manager: "cargo", Items: []discovery.Item{
			{Ref: discovery.Ref{Manager: "cargo", Command: "rg", Package: "ripgrep"}, Version: "14.0.0", OnPath: true, Path: "/cargo/bin/rg"},
		}},
		{Manager: "go"}, {Manager: "npm"},
	}
}

func setupFixture(t *testing.T) Model {
	t.Helper()
	t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
	m := New(nil).WithFirstRun()
	stepBatch(&m, tea.WindowSizeMsg{Width: 80, Height: 24})
	stepBatch(&m, inventoryMsg{m.setup, sampleSources()})
	return m
}

func setupKeys(m *Model, keys ...string) {
	for _, key := range keys {
		switch key {
		case "enter":
			stepBatch(m, tea.KeyMsg{Type: tea.KeyEnter})
		case "esc":
			stepBatch(m, tea.KeyMsg{Type: tea.KeyEsc})
		case "right":
			stepBatch(m, tea.KeyMsg{Type: tea.KeyRight})
		default:
			stepBatch(m, keyRunes(key))
		}
	}
}

func TestQuickImport(t *testing.T) {
	m := setupFixture(t)
	if !strings.Contains(stripANSI(m.View()), "2 tools ready") {
		t.Fatal(stripANSI(m.View()))
	}
	if _, err := os.Stat(loader.MetaPath()); !os.IsNotExist(err) {
		t.Fatal("scan wrote metadata")
	}
	setupKeys(&m, "enter")
	got, err := loader.LoadMeta()
	if err != nil || len(got) != 2 || got[0].Name != "bat" || got[1].Name != "rg" || got[1].Install.Manager != "cargo" || m.setup != nil || m.mode != modeNormal {
		t.Fatal(got, err)
	}
	if tool, ok := m.selectedTool(); !ok || tool.Name != "bat" {
		t.Fatal(tool)
	}
}

func TestReviewAndCopyChoice(t *testing.T) {
	m := setupFixture(t)
	setupKeys(&m, "r", "c", "j", "right", " ", "d", "j", " ", "d")
	if m.setup.selected["pcre2"] {
		t.Fatal("hidden dependency was left selected")
	}
	setupKeys(&m, "s", " ", "esc")
	if !m.setup.enabled["brew"] {
		t.Fatal("escape did not undo source changes")
	}
	setupKeys(&m, "enter")
	if len(m.tools) != 1 || m.tools[0].Name != "rg" || m.tools[0].Install.Manager != "brew" || m.tools[0].GitHub != "github.com/BurntSushi/ripgrep" {
		t.Fatal(m.tools)
	}
}

func TestDiscoveryRepeatAndLateResult(t *testing.T) {
	m := setupFixture(t)
	setupKeys(&m, "esc")
	if _, err := os.Stat(loader.MetaPath()); !os.IsNotExist(err) {
		t.Fatal("skip wrote metadata")
	}
	m.meta = []loader.ToolMeta{{Name: "Bat", Note: "user note"}}
	m.tools = loader.ToolsFromMeta(m.meta)
	setupKeys(&m, "d")
	old := m.setup
	setupKeys(&m, "esc", "d")
	stepBatch(&m, inventoryMsg{old, sampleSources()})
	if !m.setup.loading {
		t.Fatal("stale scan applied")
	}
	stepBatch(&m, inventoryMsg{m.setup, sampleSources()})
	if m.setup.page != reviewTools || len(m.setup.selected) != 1 {
		t.Fatal(m.setup)
	}
	setupKeys(&m, "enter")
	if len(m.meta) != 2 || m.meta[0].Note != "user note" || m.meta[1].Name != "rg" {
		t.Fatal(m.meta)
	}
	if mt, ok := m.selectedMeta(); !ok || mt.Name != "rg" {
		t.Fatal(mt)
	}
}

func TestManualDiscoveryAndSaveFailure(t *testing.T) {
	m := setupFixture(t)
	setupKeys(&m, "t")
	for _, bad := range []string{"-V", "../bin", "foo;cmd", "https://github.com.invalid/owner/repo"} {
		m.trackInput.SetValue(bad)
		setupKeys(&m, "enter")
		if len(m.meta) != 0 || m.setup == nil || m.setup.message == "" {
			t.Fatal("accepted", bad)
		}
	}
	m.trackInput.SetValue("")
	setupKeys(&m, "https://github.com/BurntSushi/ripgrep.git")
	if !strings.Contains(stripANSI(m.View()), "rg") {
		t.Fatal(m.View())
	}
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	restore := loader.SetConfigDirForTesting(blocker)
	setupKeys(&m, "enter")
	restore()
	if m.setup == nil || !strings.Contains(m.setup.message, "save") || len(m.tools) != 0 {
		t.Fatal("non-atomic save")
	}
	setupKeys(&m, "enter")
	if len(m.meta) != 1 || m.meta[0].Name != "rg" || m.meta[0].GitHub != "github.com/BurntSushi/ripgrep" {
		t.Fatal(m.meta)
	}
}

func TestSetupLayoutAndMouse(t *testing.T) {
	forceColorProfile(t)
	m := setupFixture(t).WithRoundedButtons(true)
	for i, p := range ui.Presets {
		m.previewTheme(i)
		for _, size := range [][2]int{{80, 24}, {147, 48}, {60, 20}} {
			stepBatch(&m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			for _, key := range []string{"r", "s", "esc", "t", "esc", "esc", "T", "esc"} {
				setupKeys(&m, key)
				view := m.View()
				if lipgloss.Width(view) != size[0] || lipgloss.Height(view) != size[1] {
					t.Fatalf("%s %v after %v: %dx%d", p.Name, size, key, lipgloss.Width(view), lipgloss.Height(view))
				}
			}
			x, y := buttonPoint(t, m, "Cargo")
			stepBatch(&m, leftClick(x, y))
			if m.setup.enabled["cargo"] {
				t.Fatal("click missed Cargo", size, x, y)
			}
			stepBatch(&m, leftClick(x, y))
		}
	}
}

func TestImportedPackagePinsVersionAndUpdate(t *testing.T) {
	m := setupFixture(t)
	root := t.TempDir()
	manifest := filepath.Join(root, "typescript", "package.json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifest, []byte(`{"name":"typescript","version":"5.6.1","bin":{"tsc":"cli"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	m.setup.sources = []discovery.Source{{Manager: "npm", Items: []discovery.Item{{Ref: discovery.Ref{Manager: "npm", Command: "tsc", Package: "typescript", Root: root}}}}}
	setupKeys(&m, "t", "typescript", "enter")
	saved, err := loader.LoadMeta()
	if err != nil || len(saved) != 1 {
		t.Fatal(saved, err)
	}
	tool := loader.ToolsFromMeta(saved)[0]
	if v, ok := version.InstalledVersion(tool); !ok || v != "5.6.1" {
		t.Fatal(v, ok)
	}
	plan, err := updater.Detect(tool)
	if err != nil || plan.Display != "npm install -g typescript" {
		t.Fatal(plan, err)
	}
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if _, ok := version.InstalledVersion(tool); ok {
		t.Fatal("fell through to PATH")
	}
	if _, err := updater.Detect(tool); err == nil {
		t.Fatal("proposed updating another copy")
	}
}

func TestFirstRunNoManagersAndConcurrentCreation(t *testing.T) {
	t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
	m := New(nil).WithFirstRun()
	stepBatch(&m, tea.WindowSizeMsg{Width: 80, Height: 24})
	stepBatch(&m, inventoryMsg{owner: m.setup})
	if !strings.Contains(stripANSI(m.View()), "No supported managers") {
		t.Fatal(m.View())
	}
	setupKeys(&m, "enter", "t", "owner/project", "enter")
	if len(m.tools) != 1 || m.tools[0].Name != "project" || m.tools[0].GitHub != "github.com/owner/project" || m.tools[0].Install != nil {
		t.Fatal(m.tools)
	}
	other := New(nil).WithFirstRun()
	stepBatch(&other, tea.WindowSizeMsg{Width: 80, Height: 24})
	stepBatch(&other, inventoryMsg{other.setup, sampleSources()})
	setupKeys(&other, "enter")
	got, err := loader.LoadMeta()
	if err != nil || len(got) != 1 || got[0].Name != "project" || other.setup == nil || len(other.meta) > 0 {
		t.Fatal("overwrote a tracker created during setup")
	}
}

func TestSourceFilterAndDependencyOptIn(t *testing.T) {
	m := setupFixture(t)
	setupKeys(&m, " ", "r")
	rows, _ := m.setup.visible()
	if len(rows) != 1 || rows[0].item.Manager != "cargo" {
		t.Fatal(rows)
	}
	setupKeys(&m, "s", " ", "enter", "c", "d", "G", " ", "enter")
	if len(m.tools) != 1 || m.tools[0].Name != "pcre2" {
		t.Fatal(m.tools)
	}
}

func TestSetupWordmark(t *testing.T) {
	forceColorProfile(t)
	m := setupFixture(t)
	for _, tc := range []struct{ cols, logoWidth int }{{80, 35}, {99, 35}, {100, 45}, {147, 45}} {
		stepBatch(&m, tea.WindowSizeMsg{Width: tc.cols, Height: 24})
		c := m.quickContent()
		logo := strings.Join(m.setupLogo(c.x-4), "\n")
		if lipgloss.Width(logo) != tc.logoWidth || lipgloss.Height(logo) != 6 {
			t.Fatalf("unexpected logo at %d columns: %s", tc.cols, logo)
		}
		for _, color := range []lipgloss.Color{m.sty().Theme.Accent, m.sty().Theme.Emphasis} {
			if !strings.Contains(logo, themeSeq(color)) {
				t.Fatalf("missing wordmark color %s", color)
			}
		}
		for i, line := range strings.Split(stripANSI(logo), "\n") {
			if !strings.HasPrefix(stripANSI(c.lines[i]), line) {
				t.Fatal("clipped wordmark")
			}
		}
	}
}

func TestSourceProblemsStayVisibleWithoutBlockingImport(t *testing.T) {
	for _, width := range []int{64, 80, 120} {
		m := setupFixture(t)
		stepBatch(&m, tea.WindowSizeMsg{Width: width, Height: 24})
		sources := sampleSources()
		sources[3].Problem = "check npm root -g"
		stepBatch(&m, inventoryMsg{m.setup, sources})
		for _, key := range []string{"", "r", "s", "a", "a"} {
			if key != "" {
				setupKeys(&m, key)
			}
			view := stripANSI(m.View())
			if !strings.Contains(view, "check npm root -g") || m.setup.enabled["npm"] || lipgloss.Width(view) > width {
				t.Fatalf("width=%d key=%q\n%s", width, key, view)
			}
		}
		setupKeys(&m, "enter", "enter")
		if len(m.meta) != 2 {
			t.Fatalf("healthy sources blocked: %+v", m.meta)
		}
	}
}

func TestEmptyDiscoverySuggestsCheckingPath(t *testing.T) {
	m := setupFixture(t)
	stepBatch(&m, inventoryMsg{m.setup, nil})
	for _, key := range []string{"", "r"} {
		if key != "" {
			setupKeys(&m, key)
		}
		if !strings.Contains(stripANSI(m.View()), "check PATH") {
			t.Fatal(stripANSI(m.View()))
		}
	}
}
