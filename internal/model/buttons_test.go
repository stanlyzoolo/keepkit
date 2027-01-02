package model

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/ui"
	"github.com/stanlyzoolo/keepkit/internal/version"
)

// Look up actions in the actual frame, independently of the hit map.
func buttonPoint(t *testing.T, m Model, label string) (int, int) {
	t.Helper()
	for y, row := range strings.Split(stripANSI(m.View()), "\n") {
		if left, _, found := strings.Cut(row, label); found {
			return lipgloss.Width(left) + 1, y
		}
	}
	t.Fatalf("button %q missing", label)
	return 0, 0
}

func clickButton(t *testing.T, m *Model, label string) tea.Cmd {
	t.Helper()
	x, y := buttonPoint(t, *m, label)
	stepBatch(m, leftClick(x, y))
	return stepBatch(m, leftRelease(x, y))
}

func TestBottomOpeners(t *testing.T) {
	forceColorProfile(t)
	for _, width := range []int{80, 147} {
		for i, key := range []string{"4", "a"} {
			for _, focus := range []int{focusTools, focusBrief, focusHelp} {
				m := newMouseTestModel(t, width, 24, "rg").WithRoundedButtons(true)
				m.focus = focus
				normal := m.View()
				row := strings.Split(stripANSI(normal), "\n")[m.height-2]
				left, right := m.footerButtons()
				b := []buttonSpan{left, right}[i]
				x, y := b.x+2, m.height-2
				if string([]rune(row)[x-1:x+2]) != " "+key+" " || m.buttonAt(x, y) != key || m.buttonAt(x, y-1) != "" || m.buttonAt(x, y+1) != "" {
					t.Fatalf("uncentered key %s in %q", key, row)
				}
				for j := 0; j < b.width; j++ {
					if m.buttonAt(b.x+1+j, y) != key {
						t.Fatal("missing clickable padding")
					}
				}
				if m.buttonAt(b.x+b.width+1, y) != "" {
					t.Fatal("click leaked into button gap")
				}
				stepBatch(&m, tea.MouseMsg{X: x, Y: y, Action: tea.MouseActionMotion})
				if m.hovered != key || m.View() == normal {
					t.Fatal("no hover")
				}
				stepBatch(&m, leftClick(x, y))
				stepBatch(&m, leftRelease(0, y))
				if m.mode != modeNormal {
					t.Fatal("release outside activated button")
				}
				stepBatch(&m, leftClick(x, y))
				stepBatch(&m, leftRelease(x, y))
				want := []inputMode{modeBatch, modeAPIStatus}
				if m.mode != want[i] || m.focus != focus {
					t.Fatalf("key %s mode %v focus %v", key, m.mode, m.focus)
				}
				if strings.Count(m.View(), "a=T,") != 1 || m.buttonAt(x, y) != "" {
					t.Fatal("button visible behind modal")
				}
			}
		}
	}
}

func TestClassicModalAndBriefHints(t *testing.T) {
	forceColorProfile(t)
	t.Setenv("GITHUB_TOKEN", "")
	t.Cleanup(version.SetConfigDirForTesting(t.TempDir()))
	t.Cleanup(func() { _ = version.ClearToken() })
	m := batchModel("rg", "bat").WithRoundedButtons(true)
	x, y := buttonPoint(t, m, "enter update to")
	if m.buttonAt(x, y) != "" {
		t.Fatal("Brief still has an update button")
	}
	clickButton(t, &m, "API")
	if clickButton(t, &m, "e set token") != nil || m.mode != modeAPIStatus {
		t.Fatal("token hint was clickable")
	}
	stepBatch(&m, keyRunes("e"))
	fake := strings.Repeat("secret", 28)
	stepBatch(&m, keyRunes(fake))
	if frame := m.View(); strings.Contains(frame, "secret") || lipgloss.Width(frame) != 80 || lipgloss.Height(frame) != 24 {
		t.Fatal("token mask or layout failed")
	}
	if clickButton(t, &m, "enter validate & save") != nil {
		t.Fatal("mouse submitted a token")
	}
	if stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter}) == nil || version.TokenSource() != "none" {
		t.Fatal("must validate before saving")
	}
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEsc})
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEsc})
	clickButton(t, &m, "updates")
	if clickButton(t, &m, "[enter] review") != nil || m.batch.phase != batchChoose {
		t.Fatal("batch hint clicked")
	}
	if stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter}) == nil || m.batch.phase != batchChecking {
		t.Fatal("keyboard review failed")
	}
}

func TestButtonFramesAcrossThemes(t *testing.T) {
	forceColorProfile(t)
	m := batchModel("rg").WithRoundedButtons(true)
	for i, p := range ui.Presets {
		m.previewTheme(i)
		frame := m.View()
		if strings.Count(frame, "a=T,") != 3 || lipgloss.Width(frame) != 80 || lipgloss.Height(frame) != 24 {
			t.Fatalf("layout in %s", p.Name)
		}
		if strings.Contains(m.renderBrief(), "a=T,") || strings.Count(m.renderToolbar(), "a=T,") != 1 {
			t.Fatal("unexpected button placement")
		}
	}
}

func TestUsageAndThemeTargets(t *testing.T) {
	forceColorProfile(t)
	for _, width := range []int{80, 120, 147} {
		m := newMouseTestModel(t, width, 24, "rg").WithRoundedButtons(true)
		m.rate = version.RateLimit{Known: true, Limit: 60, Remaining: 42}
		for i, p := range ui.Presets {
			m.previewTheme(i)
			toolbar := m.renderToolbar()
			if !strings.Contains(toolbar, p.Swatch()) || !strings.Contains(stripANSI(toolbar), " T  "+p.Name+" ▾") {
				t.Fatalf("theme control missing for %s", p.Name)
			}
			_, api := m.footerButtons()
			if api.meter.Width == 0 || api.meter.Percent != 30 {
				t.Fatal("missing usage meter")
			}
			for k := range api.meter.Width {
				if m.buttonAt(api.x+1+api.meter.Start+k, m.height-2) != "a" {
					t.Fatal("meter not clickable")
				}
			}
			bar := m.renderStatusBar()
			row := strings.Split(stripANSI(bar), "\n")[1]
			before, _, ok := strings.Cut(row, "? keys")
			if !ok || m.buttonAt(lipgloss.Width(before), m.height-2) != "" || !strings.HasSuffix(row, "18/60  │") {
				t.Fatal(row)
			}
			m.hovered = "a"
			hover := m.renderStatusBar()
			if hover == bar || stripANSI(hover) != stripANSI(bar) {
				t.Fatal("hover must change the fill without moving text")
			}
			m.hovered = ""
		}
	}
}

func TestUpdatesButtonTracksPendingTools(t *testing.T) {
	forceColorProfile(t)
	names := strings.Fields("rg fzf bat gh delta jq fd git go vim zip tar")
	for _, graphics := range []bool{false, true} {
		m := batchModel(names...).WithRoundedButtons(graphics)
		m.rate = version.RateLimit{Known: true, Limit: 60, Remaining: 42}
		for _, tc := range []struct {
			pending int
			label   string
		}{
			{12, "updates 12↑"}, {3, "updates 3↑"}, {0, "updates"},
		} {
			for _, name := range names[tc.pending:] {
				v := m.versions[name]
				v.Installed = v.Latest
				m.versions[name] = v
			}
			left, _ := m.footerButtons()
			if got := stripANSI(left.label); got != tc.label {
				t.Fatalf("got %q, want %q", got, tc.label)
			}
			row := strings.Split(stripANSI(m.renderStatusBar()), "\n")[1]
			before, _, ok := strings.Cut(row, tc.label)
			x := lipgloss.Width(before+tc.label) - 1
			if !ok || lipgloss.Width(row) != 80 || !strings.Contains(row, "q quit") || !strings.Contains(row, "18/60") || m.buttonAt(x, m.height-2) != "4" {
				t.Fatalf("unexpected Helpbar or click target: %q", row)
			}
		}
	}
}

func TestCompactToolAndHelpbar(t *testing.T) {
	defer armRejectedToken(t)()
	for _, width := range []int{80, 120, 160} {
		m := New([]loader.ToolMeta{{Name: "git"}}).WithAppVersion("v0.5.0")
		stepBatch(&m, tea.WindowSizeMsg{Width: width, Height: 24})
		stepBatch(&m, installedMsg{toolName: "git", installed: "2.54.0", present: true})
		for _, latest := range []string{"2.54.0", "2.55.0"} {
			stepBatch(&m, remoteMsg{toolName: "git", latest: latest, conclusive: true})
			row := stripANSI(m.toolsViewport.View())
			if !strings.Contains(row, "git") || !strings.Contains(row, "2.54.0") ||
				(strings.Contains(row, "↑") != (latest == "2.55.0")) {
				t.Errorf("width %d latest %s: %q", width, latest, strings.TrimSpace(row))
			}
		}
		m.selfState = selfDismissed
		m.rate = version.RateLimit{Known: true, Limit: 60, Remaining: 40}
		bar := stripANSI(m.renderStatusBar())
		for _, want := range []string{"1↑", "U update keepkit", "API✕", "t track"} {
			if !strings.Contains(bar, want) {
				t.Errorf("width %d missing %q in %s", width, want, bar)
			}
		}
		if lipgloss.Width(bar) != width || lipgloss.Height(bar) != 3 {
			t.Errorf("width %d: unexpected bar dimensions", width)
		}
	}
}
