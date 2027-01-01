package model

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/ui"
)

const (
	toolbarHeight = 3
	helpbarHeight = 3
	panelContentY = toolbarHeight + 1 // skip the panel's top border
)

// The toolbar shows the running build. An arrow marks a newer release until
// installation, after which the Helpbar offers a restart.
func (m Model) appVersionCell() string {
	s := m.sty()
	name := s.EmphasisBold.Render(selfToolName)
	if m.appVersion == "" {
		return name
	}
	ver := displayVersion(m.appVersion)
	if m.selfUpdateAvailable() {
		return name + " " + s.SignalBold.Render(ver+" ↑")
	}
	return name + " " + s.Dim.Render(ver)
}

func (m Model) themeButton() buttonSpan {
	label := ui.Presets[m.themeIndex].Name + " ▾"
	if m.mode == modeTheme {
		label = ui.Presets[m.themeIndex].Name + " ▴"
	}
	if lipgloss.Width(label)+7 > m.width-2 {
		label = ""
	}
	if label != "" {
		label = m.sty().Emphasis.Render(label)
	}
	b := newButton("T", label)
	b.x = m.width - 3 - b.width
	return b
}

func (m Model) renderToolbar() string {
	s := m.sty()
	w := max(1, m.width-2)
	brand := m.appVersionCell()
	mark := s.Rule.Render("▂") + s.Accent.Render("▄") + s.AccentBold.Render("▆")
	left := " " + mark + " " + brand
	b := m.themeButton()
	if b.x < 0 {
		return s.StatusBar.Width(w).Render(ansi.Truncate(brand, w, ""))
	}
	palette := ui.Presets[m.themeIndex].Swatch() + "  "
	if lipgloss.Width(left+palette)+2 > b.x {
		palette = ""
	}
	if lipgloss.Width(left)+1 > b.x {
		left = ansi.Truncate(" "+brand, max(0, b.x-1), "")
	}
	gap := strings.Repeat(" ", max(0, b.x-lipgloss.Width(left+palette)))
	return s.StatusBar.Width(w).Render(left + gap + palette + m.buttonText(themeImage, b) + " ")
}

func (m *Model) openUpdates() tea.Cmd {
	if m.updatingFor != "" {
		return m.setStatus(updateBusyStatus)
	}
	m.openBatch()
	return nil
}

func (m Model) themeIsDark() bool {
	if m.themeIndex == 0 {
		return m.darkBG
	}
	return !ui.Presets[m.themeIndex].Light
}

func (m *Model) openThemes() {
	m.mode = modeTheme
	m.previousTheme = m.themeIndex
}

func (m *Model) previewTheme(i int) {
	if i == m.themeIndex {
		return
	}
	m.themeIndex = i
	m.styles = ui.NewStyles(ui.Presets[i].Theme)
	m.spinner.Style = m.styles.Accent
	if !m.ready {
		return
	}
	// Viewports hold styled strings. Rebuild them without changing the selection,
	// scrolling to the top, fetching data or resetting the help spotlight.
	nav := m.helpNavIdx
	m.toolsViewport.SetContent(m.renderLeftContent())
	m.briefViewport.SetContent(m.renderCard())
	m.setHelpContent()
	if nav >= 0 && nav < len(m.helpEntries) {
		m.helpNavIdx = nav
		m.helpViewport.SetContent(m.renderHelpContent())
	}
}

func (m *Model) themeKey(key string) tea.Cmd {
	switch key {
	case "j", "down", "right", "tab":
		m.previewTheme((m.themeIndex + 1) % len(ui.Presets))
	case "k", "up", "left", "shift+tab":
		m.previewTheme((m.themeIndex + len(ui.Presets) - 1) % len(ui.Presets))
	case "enter":
		m.mode = modeNormal
		if m.setup != nil {
			m.mode = modeDiscover
		}
		if err := loader.SaveTheme(ui.Presets[m.themeIndex].Name); err != nil {
			return m.setStatus("Theme applied for this session · could not save preference")
		}
	case "esc", "q", "T", "ctrl+c":
		m.previewTheme(m.previousTheme)
		m.mode = modeNormal
		if m.setup != nil {
			m.mode = modeDiscover
		}
		if key == "ctrl+c" {
			return tea.Quit
		}
	}
	return nil
}

type themeMenu struct {
	width, first, rows int
	x, y               int
}

func (m Model) themeMenu() themeMenu {
	rows := min(len(ui.Presets), max(1, m.height-toolbarHeight-helpbarHeight-4))
	first := min(max(0, m.themeIndex-rows/2), len(ui.Presets)-rows)
	w := min(42, m.width)
	return themeMenu{width: w, first: first, rows: rows, x: m.width - w, y: toolbarHeight}
}

// The palette opens below the theme button and keeps the preview in full color.
func (m Model) renderThemes(layout string) string {
	menu, s := m.themeMenu(), m.sty()
	w := max(1, menu.width-4)
	title := fmt.Sprintf("Theme  %d/%d", m.themeIndex+1, len(ui.Presets))
	rows := []string{s.EmphasisBold.Render(truncateToWidth(title, w))}
	for i := menu.first; i < menu.first+menu.rows; i++ {
		p := ui.Presets[i]
		line := s.Text.Render("  " + p.Name)
		if i == m.themeIndex {
			line = s.AccentBold.Render("▸ " + p.Name)
		}
		if i == m.previousTheme {
			line += s.Ok.Render(" ✓")
		}
		swatch := p.Swatch()
		if gap := w - lipgloss.Width(line+swatch); gap > 0 {
			line += strings.Repeat(" ", gap) + swatch
		}
		rows = append(rows, ansi.Truncate(line, w, "…"))
	}
	footer := fitCells([]string{m.hint("↑↓", "preview"), m.hint("enter", "save"), m.hint("esc", "cancel")}, "  ", w, 0)
	if footer != "" {
		rows = append(rows, footer)
	}
	box := s.OverlayBorder.Width(w + 2).Render(strings.Join(rows, "\n"))
	lines := strings.Split(layout, "\n")
	for i, row := range strings.Split(box, "\n") {
		y := menu.y - toolbarHeight + i
		if y < 0 || y >= len(lines) {
			continue
		}
		left := ansi.Truncate(lines[y], menu.x, "")
		right := ansi.Cut(lines[y], menu.x+menu.width, m.width)
		lines[y] = left + strings.Repeat(" ", max(0, menu.x-lipgloss.Width(left))) + row + right
	}
	return strings.Join(lines, "\n")
}

func (m *Model) themeMouse(msg tea.MouseMsg) tea.Cmd {
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		return m.themeKey("up")
	case tea.MouseButtonWheelDown:
		return m.themeKey("down")
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			return nil
		}
		menu := m.themeMenu()
		row := msg.Y - menu.y - 2
		if msg.X < menu.x || msg.X >= menu.x+menu.width || msg.Y < menu.y || row >= menu.rows+2 {
			return m.themeKey("esc")
		}
		if row >= 0 && row < menu.rows {
			m.previewTheme(menu.first + row)
			return m.themeKey("enter")
		}
	}
	return nil
}
