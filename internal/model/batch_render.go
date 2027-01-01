package model

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// The footer and the expanded key sheet describe the same available actions.
type batchShortcut struct {
	key, label, description string
}

func (b updateBatch) shortcuts() []batchShortcut {
	var keys []batchShortcut
	add := func(key, label, description string) {
		keys = append(keys, batchShortcut{key, label, description})
	}
	switch b.phase {
	case batchChoose:
		if len(b.items) > 0 {
			add("↑↓", "move", "Move between tools with the arrows or j/k")
			if b.items[b.cursor].result == batchPending {
				add("space", "toggle", "Select or deselect the highlighted tool")
			}
			if b.canSelectMore() {
				add("a", "select all", "Select every eligible tool, including custom commands")
			} else if b.count(batchPending) > 0 {
				add("a", "clear all", "Clear the selection")
			}
		}
		if b.canRestore() {
			add("c", "restore", "Select unfinished tools. Check that the previous manager has stopped.")
		}
		add("r", "reload", "Rebuild the list and reset the selection")
		if b.count(batchPending) > 0 {
			add("enter", "review", "Check versions and review commands before running")
		}
		add("esc", "close", "Return to the collection")
	case batchChecking:
		add("esc", "cancel checks", "Cancel the review and return to selection")
	case batchReview:
		add("↑↓", "scroll", "Read the commands with the arrows or j/k")
		add("y", "run selected", "Run the reviewed commands one at a time")
		add("esc", "back", "Change the selection without running commands")
	case batchRunning, batchVerifying:
		add("s", "stop after this tool", "Finish this tool and skip the remaining updates")
		if b.phase == batchRunning && b.showKeys {
			add("s → x", "abort", "Force stop a stuck command. Installation may be incomplete.")
		}
	case batchReport:
		add("↑↓", "scroll", "Read the report with the arrows or j/k")
		if b.canRestore() {
			add("c", "review remaining", "Recheck stopped tools before confirming with y")
		}
		if b.count(batchFailed) > 0 {
			add("r", "retry failed", "Review failed tools again before confirming with y")
		}
		add("esc", "close", "Return to the collection")
	}
	return keys
}

// The outer status bar is dimmed behind the dialog. Keep alternative bindings
// there and put the primary actions inside the foreground frame.
func (m Model) batchHints() string {
	b := m.batch
	switch {
	case b.showKeys:
		return m.hint("esc", "back to updates")
	case b.stopping:
		return "Stopping after the current tool"
	case b.active():
		return m.hint("esc", "stop after this tool")
	case b.phase == batchChecking:
		return m.hint("q", "close")
	}
	var cells []string
	if len(b.items) > 0 {
		action := "scroll"
		if b.phase == batchChoose {
			action = "move"
		}
		cells = append(cells, m.hint("j/k", action))
	}
	cells = append(cells, m.hint("?", "queue keys"), m.hint("q", "close"))
	return fitCells(cells, "  ", m.width-2, 0)
}

// Wrap only between complete key/label pairs, including on narrow terminals.
func (m Model) batchFooter() string {
	b, s, w := m.batch, m.sty(), m.batchWidth()
	if b.stopping {
		if b.phase == batchRunning {
			if b.cancel == nil {
				return ansi.Truncate("Cancelling command…", w, "…")
			}
			warning := s.Danger.Render("[x] abort now")
			line := "Stopping after the current tool  " + warning
			if lipgloss.Width(line) > w {
				return ansi.Truncate("Stopping…  "+warning, w, "…")
			}
			return line
		}
		return ansi.Truncate("Stopping after the current tool", w, "…")
	}
	keys := b.shortcuts()
	if b.showKeys {
		keys = []batchShortcut{{"↑↓", "scroll", ""}, {"esc", "back", ""}}
	} else {
		keys = append(keys, batchShortcut{"?", "keys", ""})
	}
	gap := "  "
	if w < 50 {
		gap = " "
	}
	var rows []string
	var row string
	for _, k := range keys {
		cell := s.AccentBold.Render("["+k.key+"]") + " " + s.Text.Render(k.label)
		if row != "" && lipgloss.Width(row)+len(gap)+lipgloss.Width(cell) > w {
			rows = append(rows, row)
			row = ""
		}
		if row != "" {
			row += gap
		}
		row += ansi.Truncate(cell, w, "…")
	}
	return strings.Join(append(rows, row), "\n")
}

func (m Model) batchWidth() int { return max(1, min(94, m.width-8)) }

// Reserve the footer before calculating the scroll range so the last
// command is reachable even when the hints wrap to a second row.
func (m Model) batchContent() (lines []string, height int, footer string) {
	footer = m.batchFooter()
	height = max(1, min(22, m.height-10-lipgloss.Height(footer)))
	return m.batchLines(height), height, footer
}

func (m Model) batchScrollLimit() int {
	lines, h, _ := m.batchContent()
	return max(0, len(lines)-h)
}

// Preserve every character of a reviewed command. In particular a multiline
// update_cmd must not be able to paint over the confirmation prompt.
func batchText(text string) string {
	if strings.IndexFunc(text, func(r rune) bool { return !strconv.IsPrint(r) }) >= 0 {
		return strconv.Quote(text)
	}
	return text
}

func (m Model) batchLines(height int) []string {
	b, s, w := m.batch, m.sty(), m.batchWidth()
	var lines []string
	add := func(text string) {
		lines = append(lines, strings.Split(ansi.Hardwrap(text, w, true), "\n")...)
	}
	if b.showKeys {
		for _, k := range b.shortcuts() {
			add(s.AccentBold.Render(fmt.Sprintf("%-8s", k.key)) + k.description)
		}
		add(s.AccentBold.Render("? / esc ") + "Return to the queue")
		return lines
	}
	if b.recoveryFailed {
		add(s.Danger.Render("Queue recovery unavailable · check queue.json"))
	}
	if len(b.items) == 0 {
		add("No detected updates.")
		return lines
	}
	if b.phase == batchChecking || b.active() {
		item := b.items[b.current]
		name := batchText(item.tool.Name)
		if b.phase == batchChecking {
			add("Detecting updater for " + name + "…")
			return lines
		}
		action := "Updating "
		if b.phase == batchVerifying {
			action = "Verifying "
		}
		add(s.AccentBold.Render(action+name) + "  " + batchText(item.from) + " → " + batchText(item.target))
		lines = append(lines, s.Dim.Render(ansi.Truncate("$ "+batchText(item.plan.Display), w, "…")))
		room := height - len(lines)
		for _, line := range m.updateLog[max(0, len(m.updateLog)-max(0, room)):] {
			lines = append(lines, truncateToWidth(flattenLine(line), w))
		}
		return lines
	}
	for i, item := range b.items {
		name := batchText(item.tool.Name)
		if b.phase == batchChoose {
			mark := "[ ]"
			if item.selected {
				mark = "[x]"
			}
			desc := batchText(item.from) + " → " + batchText(item.target)
			if strings.TrimSpace(item.tool.UpdateCmd) != "" {
				desc += " · custom"
			}
			if item.result != batchPending {
				mark = " - "
				desc = batchText(item.detail)
			}
			line := truncateToWidth(mark+" "+name+"  "+desc, w-2)
			if i == b.cursor {
				lines = append(lines, s.AccentBold.Render("▸ "+line))
			} else {
				lines = append(lines, "  "+line)
			}
			continue
		}
		switch item.result {
		case batchPending:
			if !item.selected {
				continue
			}
			add(s.EmphasisBold.Render(name) + "  " + batchText(item.from) + " → " + batchText(item.target) + " · " + item.plan.Manager)
			add(s.Accent.Render("  $ ") + batchText(item.plan.Display))
		case batchOK:
			add(s.Ok.Render("✓ "+name) + "  " + batchText(item.detail))
		case batchFailed:
			add(s.Danger.Render("✕ "+name) + "  " + batchText(item.detail))
		case batchSkipped:
			add(s.Dim.Render("– " + name + "  " + batchText(item.detail)))
		}
	}
	return lines
}

func (m Model) renderBatch() string {
	b, s, w := m.batch, m.sty(), m.batchWidth()
	lines, h, footer := m.batchContent()
	offset := b.offset
	var title string
	switch b.phase {
	case batchChoose:
		title = fmt.Sprintf("Select updates · %d selected", b.count(batchPending))
		offset = b.cursor - h/2
	case batchChecking:
		title = "Checking commands"
	case batchReview:
		title = fmt.Sprintf("Review commands · %d to run", b.count(batchPending))
	case batchRunning, batchVerifying:
		title = fmt.Sprintf("Updates · %d verified · %d failed · %d left", b.count(batchOK), b.count(batchFailed), b.count(batchPending))
	case batchReport:
		title = fmt.Sprintf("Report · %d verified · %d failed · %d skipped", b.count(batchOK), b.count(batchFailed), b.count(batchSkipped))
	}
	if b.showKeys {
		title = "Queue keys · " + title
		offset = b.keysOffset
	}
	offset = max(0, min(offset, len(lines)-h))
	end := min(len(lines), offset+h)
	if len(lines) > h {
		title += fmt.Sprintf(" · %d–%d/%d", offset+1, end, len(lines))
	}
	header := s.EmphasisBold.Render(truncateToWidth(title, w))
	body := lipgloss.JoinVertical(lipgloss.Left, header, "", strings.Join(lines[offset:end], "\n"), "", footer)
	return s.OverlayBorder.Width(w + 2).Render(body)
}
