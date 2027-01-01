package model

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/stanlyzoolo/keepkit/internal/discovery"
	"github.com/stanlyzoolo/keepkit/internal/ui"
)

// Both sizes use the same six rows, so the source picker stays in place.
// Separate the words at the second capital K using the active theme.
var compactWordmark = [...]struct{ keep, kit string }{
	{"█   █                  ", "█   █ █  ▄"},
	{"█ ▄▀  ▄▀▀▀▄ ▄▀▀▀▄ █▀▀▀▄", "█ ▄▀  ▄ ▄█▄"},
	{"██    █▄▄▄█ █▄▄▄█ █   █", "██    █  █"},
	{"█ ▀▄  █     █     █   █", "█ ▀▄  █  █"},
	{"█   █ ▀▄▄▄▄ ▀▄▄▄▄ █▄▄▄▀", "█   █ █  ▀▄"},
	{"                  █    ", ""},
}

var wideWordmark = [...]struct{ keep, kit string }{
	{"██   ██                     ", "██   ██ ██  ▄▄"},
	{"██ ▄█▀  ▄█▀▀█▄ ▄█▀▀█▄ ██▀▀█▄", "██ ▄█▀  ▄▄ ▄██▄▄"},
	{"████    ██▄▄██ ██▄▄██ ██  ██", "████    ██  ██"},
	{"██ ▀█▄  ██     ██     ██  ██", "██ ▀█▄  ██  ██"},
	{"██   ██ ▀█▄▄▄▄ ▀█▄▄▄▄ ██▄▄█▀", "██   ██ ██  ▀█▄▄"},
	{"                      ██    ", ""},
}

func (m Model) setupLogo(width int) []string {
	s := m.sty()
	glyphs := compactWordmark[:]
	if width >= 45 {
		glyphs = wideWordmark[:]
	}
	lines := make([]string, len(glyphs))
	for i, g := range glyphs {
		if lipgloss.Width(g.keep+" "+g.kit) > width {
			// Some terminals treat block elements as double-width characters.
			return []string{"", "", s.AccentBold.Render("Keep") + s.EmphasisBold.Render("Kit"), "", "", ""}
		}
		lines[i] = s.AccentBold.Render(g.keep) + " " + s.EmphasisBold.Render(g.kit)
	}
	return lines
}

func managerLabel(manager string) string {
	switch manager {
	case "brew":
		return "Homebrew"
	case "cargo":
		return "Cargo"
	case "go":
		return "Go"
	default:
		return manager
	}
}

func setupCell(text string, w int) string {
	if w < 1 {
		return ""
	}
	trimmed := ansi.Truncate(text, w, "…")
	return trimmed + strings.Repeat(" ", max(0, w-lipgloss.Width(trimmed)))
}

func (m Model) setupMark(focused, checked bool) string {
	s := m.sty()
	mark := s.Dim.Render("[ ] ")
	if checked {
		mark = s.Ok.Render("[✓] ")
	}
	if focused {
		return s.AccentBold.Render("▸ ") + mark
	}
	return "  " + mark
}

func (m Model) setupWidth() int   { return max(1, min(108, m.width-6)) }
func (m Model) setupHeight() int  { return max(1, m.height-toolbarHeight-helpbarHeight-2) }
func (m Model) reviewHeight() int { return max(1, min(26, m.setupHeight()-7)) }

type setupContent struct {
	lines []string
	hints []string
	// Clickable source or tool rows, relative to the centered content.
	x, y, stride, count, first int
}

func (m Model) quickContent() setupContent {
	o, s, w, h := m.setup, m.sty(), m.setupWidth(), m.setupHeight()
	rows, deps := o.visible()
	bySource := map[string][]string{}
	duplicates := 0
	for _, c := range rows {
		bySource[c.item.Manager] = append(bySource[c.item.Manager], c.item.Command)
		if len(c.copies) > 1 {
			duplicates++
		}
	}
	split := w >= 74 && h >= 15 && o.page == quickStart
	leftW, rightW := w, w
	if split {
		leftW = (w - 4) / 2
		rightW = w - leftW - 4
	}
	var left []string
	if split {
		left = m.setupLogo(leftW)
		left = append(left, "")
	}
	title := fmt.Sprintf("%d tools ready to track.", len(rows))
	switch {
	case o.loading:
		title = "Finding installed tools…"
	case o.page == chooseSources:
		title = "Which sources should we check?"
	case len(rows) == 1:
		title = "1 tool ready to track."
	case len(rows) == 0:
		title = "No new tools selected."
	}
	left = append(left, s.EmphasisBold.Render(title))
	if split {
		left = append(left, s.Text.Render("Compare versions and read docs"), s.Text.Render("without leaving your terminal."), "")
	}
	// Keep checkbox rows stationary when a source changes the summary.
	if o.page == quickStart {
		note := ""
		if duplicates > 0 {
			note = s.Signal.Render(fmt.Sprintf("Duplicates: %d", duplicates)) + s.Dim.Render(" · check in review")
		}
		if o.message != "" {
			note = s.Danger.Render(o.message)
		}
		left = append(left, note)
		action := m.hint("r", "review tools")
		if len(rows) > 0 {
			action = m.hint("enter", fmt.Sprintf("track all %d", len(rows))) + "   " + m.hint("r", "review")
		}
		if o.loading {
			action = ""
		}
		left = append(left, action, m.hint("t", "add a tool manually"))
	}
	enabled := 0
	for _, src := range o.sources {
		if o.enabled[src.Manager] {
			enabled++
		}
	}
	title = fmt.Sprintf("Package managers · %d/%d", enabled, len(o.sources))
	right := []string{s.EmphasisBold.Render(title), s.Rule.Render(strings.Repeat("─", rightW))}
	stride := 1
	if split || h >= 20 {
		stride = 2
	}
	for i, src := range o.sources {
		on := o.enabled[src.Manager]
		names := bySource[src.Manager]
		label := s.Text.Render(managerLabel(src.Manager))
		if i == o.source {
			label = s.AccentBold.Render(managerLabel(src.Manager))
		}
		count := s.SignalBold.Render(fmt.Sprint(len(names)))
		if !on {
			count = s.Dim.Render("off")
		}
		if src.Problem != "" {
			count = s.Danger.Render(src.Problem)
			if stride == 2 {
				count = s.Danger.Render("unavailable")
			}
		}
		right = append(right, setupCell(m.setupMark(i == o.source, on)+label, rightW-lipgloss.Width(count))+count)
		if stride == 2 {
			summary := strings.Join(names, " · ")
			if src.Problem != "" {
				summary = src.Problem
			}
			if summary == "" && on {
				summary = "No new direct installs"
			}
			right = append(right, s.Dim.Render("      "+summary))
		}
	}
	if o.loading {
		right = append(right, s.Dim.Render("Reading local package metadata…"))
	} else if len(o.sources) == 0 {
		right = append(right, s.Dim.Render("No supported managers · check PATH"))
	}
	right = append(right, s.Rule.Render(strings.Repeat("─", rightW)))
	note := "Direct installs only"
	if deps > 0 {
		note = fmt.Sprintf("Dependencies hidden: %d", deps)
	}
	right = append(right, s.Dim.Render(note))
	hints := []string{m.hint("↑↓", "sources"), m.hint("space", "toggle"), m.hint("a", "all/clear"), m.hint("esc", "skip"), m.hint("q", "quit")}

	if o.loading || len(o.sources) == 0 {
		hints = []string{m.hint("t", "manual"), m.hint("esc", "skip"), m.hint("q", "quit")}
	}
	if o.page == chooseSources {
		hints = []string{m.hint("enter", "apply"), m.hint("↑↓", "move"), m.hint("space", "toggle"), m.hint("a", "all"), m.hint("esc", "back")}
	}
	c := setupContent{hints: hints, stride: stride, count: len(o.sources)}
	if split {
		c.x, c.y = leftW+4, 2
		for i := 0; i < max(len(left), len(right)); i++ {
			var l, r string
			if i < len(left) {
				l = left[i]
			}
			if i < len(right) {
				r = right[i]
			}
			c.lines = append(c.lines, setupCell(l, leftW)+"    "+setupCell(r, rightW))
		}
	} else {
		c.lines = append(left, "")
		if h < 13 && o.page == quickStart {
			c.lines = left
		}
		c.y = len(c.lines) + 2
		c.lines = append(c.lines, right...)
	}
	return c
}

func sourceDetail(it discovery.Item) string {
	detail := managerLabel(it.Manager)
	if it.Package != "" && it.Package != it.Command {
		detail += " · " + it.Package
	}
	if it.OnPath {
		detail += " · PATH"
	}
	return detail
}

func (m Model) reviewContent() setupContent {
	o, s, w := m.setup, m.sty(), m.setupWidth()
	rows, deps := o.visible()
	n := 0
	for _, c := range rows {
		if o.selected[c.item.Command] {
			n++
		}
	}
	h := m.reviewHeight()
	start := max(0, min(o.row-h/2, len(rows)-h))
	end := min(len(rows), start+h)
	title := fmt.Sprintf("Choose what to track   %d selected · %d shown", n, len(rows))
	if len(rows) > h {
		title += fmt.Sprintf("   %d–%d", start+1, end)
	}
	lines := []string{s.EmphasisBold.Render(title), s.Rule.Render(strings.Repeat("─", w))}
	for i, c := range rows[start:end] {
		it := c.item
		name := it.Command
		if len(c.copies) > 1 {
			name += fmt.Sprintf(" ×%d", len(c.copies))
		}
		if it.Dependency {
			name += " · dep"
		}
		label := s.Text.Render(name)
		if start+i == o.row {
			label = s.AccentBold.Render(name)
		}
		ver := it.Version
		if ver == "" {
			ver = "—"
		}
		col := w / 3
		lines = append(lines, m.setupMark(start+i == o.row, o.selected[it.Command])+setupCell(label, col-6)+setupCell(s.Dim.Render(sourceDetail(it)), w-col-15)+s.Emphasis.Render(ver))
	}
	if len(rows) == 0 {
		lines = append(lines, s.Dim.Render("No new tools. Change sources or add one manually."))
	}
	lines = append(lines, s.Rule.Render(strings.Repeat("─", w)))
	var path, repo string
	if len(rows) > 0 {
		c := rows[o.row]
		path = c.item.Path
		if path == "" {
			path = c.item.Package
		}
		if len(c.copies) > 1 {
			path = m.hint("←→", "switch copy") + "  " + path
		}
		repo = c.item.Repo
		if repo != "" {
			repo = s.Link.Render(repo)
		} else {
			repo = s.Dim.Render("No release source linked")
		}
	}
	lines = append(lines, s.Text.Render(path), repo)
	note := m.hint("s", "sources") + "   " + m.hint("t", "manual")
	if deps > 0 {
		action := "show"
		if o.dependencies {
			action = "hide"
		}
		note += "   " + m.hint("d", fmt.Sprintf("%s dependencies (%d)", action, deps))
	}
	if len(m.meta) > 0 {
		note += s.Dim.Render(fmt.Sprintf("   %d already tracked", len(m.meta)))
	}
	message := o.message
	if message == "" {
		if len(o.sources) == 0 {
			message = "No supported managers · check PATH"
		}
		for _, src := range o.sources {
			if src.Problem != "" {
				message = managerLabel(src.Manager) + " · " + src.Problem + "   [s] sources"
				break
			}
		}
	}
	lines = append(lines, note, s.Danger.Render(message))
	return setupContent{lines: lines, y: 2, stride: 1, first: start, count: end - start,
		hints: []string{m.hint("enter", "track selected"), m.hint("space", "toggle"), m.hint("↑↓", "move"), m.hint("a", "all/clear"), m.hint("esc", "back")}}
}

func (m Model) manualContent() setupContent {
	o, s := m.setup, m.sty()
	c, reason := o.manual(m.trackInput.Value())
	title := "Start with one command."
	if len(m.meta) > 0 {
		title = "Add another tool"
	}
	input := m.trackInput
	input.Prompt = ""
	input.Width = max(1, min(m.setupWidth()-6, 66))
	lines := []string{s.AccentBold.Render("+ track manually"), "", s.EmphasisBold.Render(title), s.Text.Render("Enter a command, package name or GitHub URL."), "",
		s.AccentBold.Render("❯ ") + input.View(), s.Rule.Render(strings.Repeat("─", min(m.setupWidth(), 68)))}
	switch {
	case o.message != "":
		lines = append(lines, s.Danger.Render(o.message))
	case reason != "":
		lines = append(lines, s.Signal.Render(reason))
	case c.item.Command == "":
		lines = append(lines, s.Dim.Render("Try rg, fzf or github.com/BurntSushi/ripgrep"))
	case c.item.Manager == "":
		lines = append(lines, s.Emphasis.Render(c.item.Command)+s.Dim.Render(" · manual entry"), s.Link.Render(c.item.Repo))
	default:
		lines = append(lines, s.EmphasisBold.Render(c.item.Command)+"   "+s.Text.Render(sourceDetail(c.item))+"   "+s.Signal.Render(c.item.Version), s.Link.Render(c.item.Repo))
		if len(c.copies) > 1 {
			lines = append(lines, m.hint("tab", "switch copy"))
		}
	}
	return setupContent{lines: lines, hints: []string{m.hint("enter", "track"), m.hint("ctrl+d", "review tools"), m.hint("esc", "back")}}
}

func (m Model) setupContent() setupContent {
	switch m.setup.page {
	case reviewTools:
		return m.reviewContent()
	case manualTool:
		return m.manualContent()
	default:
		return m.quickContent()
	}
}

func (m Model) renderSetup() string {
	s := m.sty()
	c := m.setupContent()
	h, w := m.setupHeight(), m.setupWidth()
	rows := c.lines[:min(h, len(c.lines))]
	for i, line := range rows {
		rows[i] = setupCell(line, w)
	}
	body := lipgloss.Place(max(1, m.width-2), h, lipgloss.Center, lipgloss.Center, strings.Join(rows, "\n"))
	hints := c.hints
	if m.mode == modeTheme {
		hints = []string{m.hint("↑↓", "preview"), m.hint("enter", "save"), m.hint("esc", "cancel")}
	}
	footer := fitCells(hints, hintSep, m.width-4, 0)
	lower := s.PanelBorder.Render(body) + "\n" + s.StatusBar.Width(m.width-2).Render(lipgloss.PlaceHorizontal(m.width-2, lipgloss.Center, footer))
	if m.mode == modeTheme {
		lower = m.renderThemes(lower)
	}
	frame := m.renderToolbar() + "\n" + lower
	if m.graphicsEnabled() {
		frame = ui.ClearButton(updatesImage) + ui.ClearButton(apiImage) + frame
	}
	return ui.Presets[m.themeIndex].Paint(frame)
}

func (m *Model) setupMouse(msg tea.MouseMsg) tea.Cmd {
	if !m.ready {
		return nil
	}
	if msg.Action == tea.MouseActionMotion {
		m.hovered = ""
		if msg.Y == 1 && m.themeButton().contains(msg.X-1) {
			m.hovered = "T"
		}
		return nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		return m.setupKey(tea.KeyMsg{Type: tea.KeyUp})
	case tea.MouseButtonWheelDown:
		return m.setupKey(tea.KeyMsg{Type: tea.KeyDown})
	case tea.MouseButtonLeft:
		if msg.Action != tea.MouseActionPress {
			return nil
		}
	default:
		return nil
	}
	if msg.Y == 1 && m.themeButton().contains(msg.X-1) {
		m.openThemes()
		return nil
	}
	c := m.setupContent()
	x := msg.X - 1 - (m.width-2-m.setupWidth())/2
	y := msg.Y - toolbarHeight - 1 - max(0, m.setupHeight()-len(c.lines))/2 - c.y
	if c.stride == 0 || x < c.x || x >= m.setupWidth() || y < 0 || y >= c.stride*c.count {
		return nil
	}
	if m.setup.page == reviewTools {
		m.setup.row = c.first + y/c.stride
	} else {
		m.setup.source = y / c.stride
	}
	return m.setupKey(tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}})
}
