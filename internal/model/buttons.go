package model

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/stanlyzoolo/keepkit/internal/ui"
)

// Stable Kitty image IDs. The theme button stays visible during dialogs.
const (
	updatesImage = iota
	apiImage
	themeImage
)

type buttonSpan struct {
	key, label string
	x, width   int
	meter      ui.Meter
}

func newButton(key, label string) buttonSpan {
	b := buttonSpan{key: key, label: label, width: 3}
	if label != "" {
		b.width += 2 + lipgloss.Width(label)
	}
	return b
}

func (b buttonSpan) contains(x int) bool {
	return x >= b.x && x < b.x+b.width
}

func (m Model) showButtons() bool {
	if m.mode != modeNormal || m.statusMsg != "" {
		return false
	}
	_, banner := m.selfBannerCells()
	return !banner
}

func (m Model) graphicsEnabled() bool {
	return m.roundedButtons && lipgloss.ColorProfile() != termenv.Ascii
}

// Keep the quota and the rejection indicator readable as the Helpbar narrows.
func (m Model) apiButton(room int) buttonSpan {
	s := m.sty()
	label := m.renderRateMarker()
	if label == "" {
		label = s.Emphasis.Render("API")
	}
	if !gaugeVisible(m.rate) {
		if room >= 15 {
			label = s.Emphasis.Render("GitHub API")
		}
		return newButton("a", label)
	}
	compact := m.renderRateGauge(0)
	spare := room - 5 - lipgloss.Width(compact)
	if spare < 0 {
		return newButton("a", label)
	}
	prefix := ""
	if spare >= 12 {
		prefix = s.Emphasis.Render("GitHub ")
		spare -= 7
	}
	cells := min(gaugeCells, spare-1)
	if cells < 3 {
		return newButton("a", prefix+compact)
	}
	b := newButton("a", prefix+m.renderRateGauge(cells))
	if m.graphicsEnabled() {
		color := s.Theme.Signal
		if m.rateDanger() {
			color = s.Theme.Danger
		}
		b.meter = ui.Meter{
			Start: 5 + lipgloss.Width(prefix+label), Width: cells,
			Percent: gaugeFilled(usedOf(m.rate), m.rate.Limit, 100), Color: color,
		}
	}
	return b
}

// Positions are relative to the inside of the frame. Reserve the classic
// shortcuts before spending extra space on the meter.
func (m Model) footerButtons() (left, right buttonSpan) {
	inner := m.width - 2
	if inner < 10 || !m.showButtons() {
		return
	}
	hints := m.globalHints()
	self := m.selfCompactCell()
	if self != "" {
		hints = append([]string{self}, hints...)
	}
	if inner < 43 {
		left = newButton("4", "")
		right = newButton("a", "")
	} else if self != "" && inner < 80 {
		// Keep the pending count and token warning when the self-update
		// action shares the row. The full labels and quota can wait.
		left = newButton("4", m.sty().SignalBold.Render(m.updateBadge()))
		right = m.apiButton(0)
	} else {
		s := m.sty()
		label := s.Emphasis.Render("updates")
		if badge := m.updateBadge(); badge != "" {
			label += " " + s.SignalBold.Render(badge)
		}
		left = newButton("4", label)
		room := inner - 4 - left.width - lipgloss.Width(strings.Join(hints, " "))
		// Prefer a numeric quota over the last hint on narrow screens.
		right = m.apiButton(max(15, room))
	}
	left.x = 1
	right.x = inner - 1 - right.width
	return
}

func (m Model) buttonAt(x, y int) string {
	if !m.ready || m.mode != modeNormal || x < 1 || x >= m.width-1 {
		return ""
	}
	if y == 1 {
		if b := m.themeButton(); b.x >= 0 && b.contains(x-1) {
			return b.key
		}
	}
	if y == m.height-2 {
		left, right := m.footerButtons()
		if left.contains(x - 1) {
			return left.key
		}
		if right.contains(x - 1) {
			return right.key
		}
	}
	return ""
}

func (m Model) buttonText(index int, b buttonSpan) string {
	s := m.sty()
	t := s.Theme
	active := m.hovered == b.key || (b.key == "T" && m.mode == modeTheme)
	color := t.Accent
	if active && m.pressed == b.key {
		color = t.Emphasis
	}
	key := lipgloss.NewStyle().Foreground(t.Surface).Background(color).Bold(true)
	label := " " + b.label
	if !m.graphicsEnabled() {
		text := key.Render("[" + b.key + "]")
		if b.label == "" {
			return text
		}
		label += " "
		if active {
			label = key.Render(stripANSI(label))
		}
		return text + label
	}
	if active {
		label = key.Render(stripANSI(label))
	}
	frame := ui.ButtonFrame(index, b.width, t, color, active, b.meter)
	if b.label == "" {
		return frame + " " + key.Render(b.key) + " "
	}
	return frame + " " + key.Render(b.key+" ") + label + " "
}

func (m Model) renderHelpbar(style lipgloss.Style) string {
	inner := max(1, m.width-2)
	left, right := m.footerButtons()
	hints := m.globalHints()
	if self := m.selfCompactCell(); self != "" {
		hints = append([]string{self}, hints...)
	}
	if left.width == 0 {
		return style.Render(fitCells(hints, " ", inner, 0))
	}
	end := left.x + left.width
	room := right.x - end - 2
	gap := hintSep
	if lipgloss.Width(strings.Join(hints, gap)) > room {
		gap = " "
	}
	text := fitCells(hints, gap, room, 0)
	width := lipgloss.Width(text)
	start := max(end+1, min((inner-width)/2, right.x-1-width))
	return style.Render(" " + m.buttonText(updatesImage, left) +
		strings.Repeat(" ", start-end) + text +
		strings.Repeat(" ", right.x-start-width) + m.buttonText(apiImage, right) + " ")
}

func (m Model) buttonMouse(msg tea.MouseMsg) (Model, tea.Cmd, bool) {
	if !m.ready || m.selActive || m.mode != modeNormal {
		return m, nil, false
	}
	if msg.Button != tea.MouseButtonLeft && msg.Action != tea.MouseActionMotion {
		return m, nil, false
	}
	target := m.buttonAt(msg.X, msg.Y)
	m.hovered = target
	switch msg.Action {
	case tea.MouseActionMotion:
		return m, nil, true
	case tea.MouseActionPress:
		m.pressed = target
		return m, nil, target != ""
	case tea.MouseActionRelease:
		down := m.pressed
		m.pressed = ""
		if down == "" {
			return m, nil, false
		}
		if down != target {
			return m, nil, true
		}
		next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(target)})
		return next.(Model), cmd, true
	}
	return m, nil, false
}
