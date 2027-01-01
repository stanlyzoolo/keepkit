package model

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/updater"
	"github.com/stanlyzoolo/keepkit/internal/version"
)

type batchPhase int

const (
	batchChoose batchPhase = iota
	batchChecking
	batchReview
	batchRunning
	batchVerifying
	batchReport
)

type batchResult int

const (
	batchPending batchResult = iota
	batchOK
	batchFailed
	batchSkipped
)

type batchItem struct {
	tool         loader.Tool
	from, target string
	selected     bool
	resumable    bool
	plan         updater.Plan
	result       batchResult
	detail       string
}

// Items keep their identity and order even when version merges reorder [1].
// Only the event loop mutates the queue. Commands capture one item by value.
type updateBatch struct {
	phase                   batchPhase
	items                   []batchItem
	cursor, offset, current int
	showKeys                bool
	keysOffset              int
	stopping                bool
	recoveryFailed          bool
	cancel                  context.CancelFunc
	generation              uint64
}

func (m *Model) openBatch() {
	m.mode = modeBatch
	m.batch = updateBatch{generation: m.batch.generation + 1}
	pending, err := loader.PendingUpdates()
	m.batch.recoveryFailed = err != nil
	for _, mt := range m.filteredMeta() {
		name := mt.Name
		if !m.hasUpdate(name) {
			continue
		}
		t, ok := m.toolByName(name)
		if !ok {
			continue
		}
		info := m.versions[name]
		item := batchItem{tool: t, from: info.Installed, target: info.Latest, selected: strings.TrimSpace(t.UpdateCmd) == ""}
		if name == selfToolName {
			item.selected = false
			item.result = batchSkipped
			item.detail = "update KeepKit separately"
		}
		item.resumable = pending[name] && item.result == batchPending
		m.batch.items = append(m.batch.items, item)
	}
}

func (b updateBatch) count(result batchResult) int {
	n := 0
	for _, item := range b.items {
		if item.result == result && (result != batchPending || item.selected) {
			n++
		}
	}
	return n
}

func (b updateBatch) active() bool {
	return b.phase == batchRunning || b.phase == batchVerifying
}

func (b updateBatch) canSelectMore() bool {
	for _, item := range b.items {
		if item.result == batchPending && !item.selected {
			return true
		}
	}
	return false
}

// Save before starting each command. Keep the current item until verification
// so a crash after installation still requires a fresh local version check.
func (b *updateBatch) checkpoint() {
	var names []string
	for _, item := range b.items {
		if (item.result == batchPending && item.selected) || (item.result != batchPending && item.resumable) {
			names = append(names, item.tool.Name)
		}
	}
	b.recoveryFailed = loader.SavePendingUpdates(names) != nil
}

func (b updateBatch) canRestore() bool {
	for _, item := range b.items {
		if item.resumable && ((b.phase == batchChoose && item.result == batchPending) ||
			(b.phase == batchReport && item.result == batchSkipped)) {
			return true
		}
	}
	return false
}

func (m *Model) batchKey(key string) tea.Cmd {
	b := &m.batch
	// Help owns its own scroll position. Never pass a confirmation or a
	// selection change through to the queue behind it.
	if b.showKeys && key != "ctrl+c" {
		switch key {
		case "?", "esc", "q":
			b.showKeys = false
		case "j", "down":
			b.keysOffset = max(0, min(b.keysOffset+1, m.batchScrollLimit()))
		case "k", "up":
			b.keysOffset = max(0, b.keysOffset-1)
		case "s":
			if b.active() {
				b.stopping = true
				b.showKeys = false
			}
		}
		return nil
	}
	if key == "?" && !b.stopping {
		b.showKeys = true
		b.keysOffset = 0
		return nil
	}
	if b.active() {
		switch key {
		case "x":
			// A separate key prevents a repeated stop key from killing a manager.
			if b.stopping && b.phase == batchRunning && b.cancel != nil {
				b.cancel()
				b.cancel = nil
			}
		case "s", "esc", "q", "ctrl+c":
			b.showKeys = false
			b.stopping = true
		}
		return nil
	}
	switch key {
	case "esc", "q", "ctrl+c":
		if key == "esc" && (b.phase == batchReview || b.phase == batchChecking) {
			b.phase = batchChoose
			b.offset = 0
			return nil
		}
		m.mode = modeNormal
		m.batch = updateBatch{generation: b.generation}
		if key == "ctrl+c" {
			return tea.Quit
		}
		return nil
	case "j", "down", "k", "up":
		delta := 1
		if key == "k" || key == "up" {
			delta = -1
		}
		if b.phase == batchChoose {
			b.cursor = max(0, min(len(b.items)-1, b.cursor+delta))
		} else if b.phase == batchReport || b.phase == batchReview {
			b.offset = max(0, min(b.offset+delta, m.batchScrollLimit()))
		}
	case " ":
		if b.phase == batchChoose && len(b.items) > 0 {
			item := &b.items[b.cursor]
			if item.result == batchPending {
				item.selected = !item.selected
			}
		}
	case "a":
		if b.phase == batchChoose {
			selectAll := b.canSelectMore()
			for i := range b.items {
				item := &b.items[i]
				if item.result == batchPending {
					item.selected = selectAll
				}
			}
		}
	case "enter":
		if b.phase == batchChoose && b.count(batchPending) > 0 {
			return m.prepareBatch()
		}
	case "y":
		if b.phase == batchReview && b.count(batchPending) > 0 {
			b.current = 0
			return m.runNextBatchItem()
		}
	case "c":
		if !b.canRestore() {
			return nil
		}
		if b.phase == batchChoose {
			for i := range b.items {
				item := &b.items[i]
				item.selected = item.resumable && item.result == batchPending
			}
			return nil
		}
		return m.recheckBatch(batchSkipped)
	case "r":
		if b.phase == batchChoose {
			m.openBatch()
			return nil
		}
		if b.phase == batchReport && b.count(batchFailed) > 0 {
			return m.recheckBatch(batchFailed)
		}
	}
	return nil
}

func (m *Model) recheckBatch(result batchResult) tea.Cmd {
	for i := range m.batch.items {
		item := &m.batch.items[i]
		if item.result != result || (result == batchSkipped && !item.resumable) {
			continue
		}
		item.result = batchPending
		item.plan = updater.Plan{}
		item.detail = ""
		item.target = m.versions[item.tool.Name].Latest
	}
	return m.prepareBatch()
}

// Cancellation can leave a manager probe in flight. Its answer cannot
// populate a later review, even for the same tool.
type batchPlanMsg struct {
	installedMsg
	generation uint64
	index      int
	plan       updater.Plan
	err        error
}

func (m *Model) prepareBatch() tea.Cmd {
	b := &m.batch
	b.generation++
	b.current, b.offset = 0, 0
	b.stopping = false
	b.phase = batchChecking
	return m.checkNextBatchItem()
}

func (m *Model) checkNextBatchItem() tea.Cmd {
	b := &m.batch
	for ; b.current < len(b.items); b.current++ {
		item := b.items[b.current]
		if !item.selected || item.result != batchPending {
			continue
		}
		result := batchPlanMsg{generation: b.generation, index: b.current}
		return safeCmd("batchPlan", func() tea.Msg {
			result.installedMsg = probeInstalled(item.tool)
			if !version.IsNewer(result.installed, item.target) {
				return result
			}
			result.plan, result.err = updater.Prepare(item.tool)
			return result
		})
	}
	b.phase = batchReview
	b.showKeys = false
	if b.count(batchPending) == 0 {
		b.phase = batchReport
	}
	return nil
}

func (m *Model) acceptBatchPlan(msg batchPlanMsg) tea.Cmd {
	b := &m.batch
	if m.mode != modeBatch || b.phase != batchChecking || b.generation != msg.generation || b.current != msg.index || msg.toolName != b.items[b.current].tool.Name {
		return nil
	}
	item := &b.items[msg.index]
	m.mergeInstalled(msg.installedMsg)
	item.from = msg.installed
	item.resumable = false
	switch issue := localVersionIssue(item.tool, msg.installed, msg.present); {
	case issue != "":
		item.result, item.detail = batchFailed, issue
	case !version.Comparable(item.target):
		item.result, item.detail = batchFailed, "cannot compare release tag · refresh in Brief"
	case !version.IsNewer(msg.installed, item.target):
		item.result, item.detail = batchSkipped, "no longer outdated"
	case m.versions[item.tool.Name].Latest != item.target:
		item.result, item.detail = batchSkipped, "release changed · review again"
	case errors.Is(msg.err, updater.ErrUnknownManager):
		item.result, item.detail = batchSkipped, "unknown manager · set update_cmd"
	case msg.err != nil:
		item.result, item.detail = batchFailed, msg.err.Error()
	case !msg.plan.MatchesInstalled(msg.installed):
		item.result, item.detail = batchFailed, "version changed · retry review"
	default:
		item.plan = msg.plan
	}
	b.current++
	return m.checkNextBatchItem()
}

func (m *Model) runNextBatchItem() tea.Cmd {
	b := &m.batch
	for ; b.current < len(b.items); b.current++ {
		item := &b.items[b.current]
		if !item.selected || item.result != batchPending {
			continue
		}
		info := m.versions[item.tool.Name]
		switch {
		case b.stopping:
			item.result, item.detail = batchSkipped, "stopped"
			item.resumable = true
		case !m.hasUpdate(item.tool.Name) || info.Installed != item.from || info.Latest != item.target:
			item.result, item.detail = batchSkipped, "version changed · review again"
		default:
			b.phase = batchRunning
			b.checkpoint()
			m.updatePlan = item.plan
			return m.beginUpdate(item.tool.Name)
		}
	}
	b.phase = batchReport
	b.checkpoint()
	b.stopping = false
	b.showKeys = false
	b.offset = 0
	return nil
}

// A successful exit can be a no-op (e.g. a package lagging behind GitHub).
// Wait for this specific probe, never a startup or refresh installedMsg.
type batchVerifiedMsg struct {
	generation uint64
	installedMsg
}

func (m *Model) batchCommandDone(msg updateDoneMsg) tea.Cmd {
	b := &m.batch
	if b.phase != batchRunning || msg.tool != m.updatingFor {
		return nil
	}
	if b.cancel != nil {
		b.cancel()
		b.cancel = nil
	}
	m.updatingFor = ""
	m.recordUpdateOutcome(msg)
	m.briefViewport.SetContent(m.renderCard())
	item := &b.items[b.current]
	if interruptionReason(msg.err) != "" {
		// The package may already have changed on disk. Check before
		// offering a retry, and do not start a second manager.
		b.stopping = true
		b.showKeys = false
	} else if msg.err != nil {
		item.result = batchFailed
		item.detail = msg.err.Error()
		if tail := tailLines(m.updateLog, 2); tail != "" {
			item.detail += " · " + tail
		}
		b.current++
		return m.runNextBatchItem()
	}
	b.phase = batchVerifying
	t, generation := item.tool, b.generation
	return safeCmd("batchVerify", func() tea.Msg {
		return batchVerifiedMsg{generation, probeInstalled(t)}
	})
}

func (m *Model) acceptBatchVerification(msg batchVerifiedMsg) tea.Cmd {
	b := &m.batch
	if m.mode != modeBatch || b.phase != batchVerifying || msg.generation != b.generation || msg.toolName != b.items[b.current].tool.Name {
		return nil
	}
	item := &b.items[b.current]
	m.mergeInstalled(msg.installedMsg)
	b.current++
	item.result = batchFailed
	switch issue := localVersionIssue(item.tool, msg.installed, msg.present); {
	case issue != "":
		item.detail = issue
	case version.IsNewer(msg.installed, item.from):
		item.detail = "downgraded " + item.from + " → " + msg.installed
	case !version.IsNewer(item.from, msg.installed):
		item.detail = "no upgrade · installed " + msg.installed
	case version.IsNewer(msg.installed, item.target):
		item.detail = fmt.Sprintf("installed %s · below %s", msg.installed, item.target)
	default:
		item.result = batchOK
		item.detail = item.from + " → " + msg.installed
	}
	if reason := interruptionReason(m.updateOutcome.err); reason != "" {
		item.detail = reason + " · " + item.detail
		item.resumable = item.result == batchFailed
	}
	return m.runNextBatchItem()
}

func interruptionReason(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timed out"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	default:
		return ""
	}
}
