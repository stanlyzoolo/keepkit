package model

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/ui"
)

func TestHeaderSummaryAndFrame(t *testing.T) {
	for _, width := range []int{32, 48, 80, 147, 200} {
		m := newMouseTestModel(t, width, 24).WithAppVersion("v0.4.0+dirty")
		for i := range 50 {
			name := fmt.Sprintf("tool-%02d", i)
			m.meta = append(m.meta, loader.ToolMeta{Name: name})
			if i < 17 {
				m.versions[name] = VersionInfo{Installed: "1.0", Latest: "v2.0"}
			}
		}
		m.tools = loader.ToolsFromMeta(m.meta)
		m.applyLayout()
		header := stripANSI(m.renderToolbar())
		lines := strings.Split(header, "\n")
		if len(lines) != 3 || lines[0] != "╭"+strings.Repeat("─", width-2)+"╮" || lines[2] != "╰"+strings.Repeat("─", width-2)+"╯" || lipgloss.Width(lines[1]) != width {
			t.Fatalf("unexpected frame %q", header)
		}
		if width >= 80 {
			view := stripANSI(m.View())
			if !strings.HasPrefix(view, header+"\n") || lipgloss.Height(view) != 24 || lipgloss.Width(view) != width || !strings.Contains(view, "[1] tools") {
				t.Fatalf("incorrect panel layout %dx%d", lipgloss.Width(view), lipgloss.Height(view))
			}
			if strings.Contains(header, "50 tools") || strings.Contains(header, "17↑") {
				t.Fatal(header)
			}
		}
		for x := range width {
			if (m.buttonAt(x, 1) == "T") != m.themeButton().contains(x-1) {
				t.Fatal("theme button bounds")
			}
		}
	}
}

func TestToolbarBuildAcrossThemes(t *testing.T) {
	forceColorProfile(t)
	m := newMouseTestModel(t, 80, 24, "rg").WithAppVersion("v0.4.0+dirty")
	for i, preset := range ui.Presets {
		m.previewTheme(i)
		bar := m.renderToolbar()
		plain := stripANSI(bar)
		if lipgloss.Width(bar) != 80 || lipgloss.Height(bar) != toolbarHeight ||
			!strings.Contains(plain, "keepkit "+m.appVersion) || !strings.Contains(plain, preset.Name) {
			t.Errorf("%s: unexpected toolbar %q", preset.Name, plain)
		}
		if !strings.Contains(bar, m.sty().Dim.Render(m.appVersion)) ||
			!strings.Contains(bar, m.sty().EmphasisBold.Render(selfToolName)) {
			t.Errorf("%s: missing build or name styling", preset.Name)
		}
		if strings.Contains(stripANSI(m.renderStatusBar()), m.appVersion) {
			t.Errorf("%s: duplicate version in Helpbar", preset.Name)
		}
	}
}

func TestThemePreviewCancelSave(t *testing.T) {
	restore := loader.SetConfigDirForTesting(t.TempDir())
	defer restore()
	m := newMouseTestModel(t, 100, 24, "one", "two")
	stepBatch(&m, keyRunes("3"))
	stepBatch(&m, keyRunes("T"))
	if m.mode != modeTheme || !m.overlayVisible() {
		t.Fatal("expected palette")
	}
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyUp})
	if !ui.Presets[m.themeIndex].Light || m.themeIsDark() || loader.LoadTheme() != "" {
		t.Fatal("unexpected preview")
	}
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != modeNormal || m.themeIndex != 0 || m.focus != focusHelp || m.sty().Theme != ui.Default {
		t.Fatal("cancel failed")
	}
	stepBatch(&m, keyRunes("T"))
	stepBatch(&m, keyRunes("j"))
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyDown})
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.mode != modeNormal || loader.LoadTheme() != "Nord" || m.themeIndex != ui.PresetIndex("Nord") {
		t.Fatal(loader.LoadTheme())
	}
	again := New(nil)
	if again.sty().Theme != m.sty().Theme || again.themeIndex != m.themeIndex {
		t.Fatal("theme did not persist")
	}
	if _, err := os.Stat(loader.MetaPath()); !os.IsNotExist(err) {
		t.Fatal("theme changed tracker")
	}
	if err := os.WriteFile(filepath.Join(filepath.Dir(loader.MetaPath()), "theme"), []byte("unknown"), 0600); err != nil {
		t.Fatal(err)
	}
	if New(nil).themeIndex != 0 {
		t.Fatal("unknown preset did not fall back")
	}
}

func TestThemeMouseAndInput(t *testing.T) {
	restore := loader.SetConfigDirForTesting(t.TempDir())
	defer restore()
	m := newMouseTestModel(t, 147, 24, "one")
	clickButton(t, &m, "KeepKit")
	stepBatch(&m, wheelDown(137, 6))
	if m.themeIndex != 1 {
		t.Fatal("wheel preview failed")
	}
	stepBatch(&m, leftClick(1, 5))
	if m.mode != modeNormal || m.themeIndex != 0 {
		t.Fatal("outside click failed to cancel")
	}
	clickButton(t, &m, "KeepKit")
	menu := m.themeMenu()
	if menu.x+menu.width != m.width || menu.y != toolbarHeight {
		t.Fatal("menu must open below the theme button")
	}
	stepBatch(&m, leftClick(menu.x+4, menu.y+4))
	if m.mode != modeNormal || loader.LoadTheme() != "Nord" {
		t.Fatal("click did not save Nord")
	}
	stepBatch(&m, keyRunes("/"))
	stepBatch(&m, keyRunes("T"))
	stepBatch(&m, leftClick(36, m.height-2))
	stepBatch(&m, leftRelease(36, m.height-2))
	if m.mode != modeSearch || m.search.Value() != "T" {
		t.Fatal("theme shortcut intercepted input")
	}
}

func TestThemeFrameAndDocs(t *testing.T) {
	forceColorProfile(t)
	m := batchModel("rg")
	m.readmeData["rg"] = readmeMsg{toolName: "rg", content: "## Sample\n\nBody text.\n\n```go\nfunc hello() {}\n```"}
	m.setHelpContent()
	stepBatch(&m, keyRunes("T"))
	if len(ui.Presets) != 11 {
		t.Fatal("incomplete collection")
	}
	for i, p := range ui.Presets {
		if m.themeIndex != i || m.sty().Theme != p.Theme {
			t.Fatal(p.Name)
		}
		view := m.View()
		if lipgloss.Height(view) != m.height || lipgloss.Width(view) != m.width || !strings.Contains(stripANSI(view), p.Name) {
			t.Fatalf("%s: wrong frame\n%s", p.Name, stripANSI(view))
		}
		if !strings.Contains(view, themeSeq(p.Theme.Accent)) || !strings.Contains(stripANSI(m.helpBase), "hello") {
			t.Fatalf("%s: missing accent or code in %q", p.Name, m.helpBase)
		}
		stepBatch(&m, keyRunes("j"))
	}
}
