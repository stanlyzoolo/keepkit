package model

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/updater"
)

func batchModel(names ...string) Model {
	var meta []loader.ToolMeta
	for _, name := range names {
		meta = append(meta, loader.ToolMeta{Name: name})
	}
	m := New(meta)
	for _, name := range names {
		m.versions[name] = VersionInfo{Installed: "1.0.0", Latest: "v2.0.0", InstalledKnown: true, InstalledPresent: true}
	}
	stepBatch(&m, tea.WindowSizeMsg{Width: 80, Height: 24})
	return m
}

func stepBatch(m *Model, msg tea.Msg) tea.Cmd {
	next, cmd := m.Update(msg)
	*m = next.(Model)
	return cmd
}

func planFor(m Model, err error) batchPlanMsg {
	b := m.batch
	item := b.items[b.current]
	return batchPlanMsg{generation: b.generation, index: b.current,
		installedMsg: installedMsg{toolName: item.tool.Name, installed: item.from, present: true},
		plan:         updater.Plan{Manager: "test", Argv: []string{"test-update", item.tool.Name}, Display: "test-update " + item.tool.Name}, err: err}
}

func TestBatchSelectionAndCancellation(t *testing.T) {
	m := batchModel("one", "two", "current", "unknown", selfToolName)
	m.versions["current"] = VersionInfo{Installed: "2.0", Latest: "v2.0.0"}
	delete(m.versions, "unknown")
	m.tools[1].UpdateCmd = "custom"
	stepBatch(&m, keyRunes("4"))
	if m.mode != modeBatch || !m.overlayVisible() || len(m.batch.items) != 3 || m.batch.count(batchPending) != 1 {
		t.Fatalf("unexpected selection: %+v", m.batch)
	}
	stepBatch(&m, tea.KeyMsg{Type: tea.KeySpace})
	if cmd := stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil || m.batch.phase != batchChoose {
		t.Fatal("empty selection proceeded")
	}
	stepBatch(&m, keyRunes("a"))
	if m.batch.count(batchPending) != 2 {
		t.Fatal("select all must exclude keepkit")
	}
	stepBatch(&m, keyRunes("j"))
	stepBatch(&m, tea.KeyMsg{Type: tea.KeySpace})
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	old := planFor(m, nil)
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEsc})
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	stepBatch(&m, old)
	if m.batch.phase != batchChecking || m.batch.current != 0 {
		t.Fatal("accepted cancelled probe")
	}
	stepBatch(&m, planFor(m, nil))
	if m.batch.phase != batchReview || !strings.Contains(m.View(), "test-update one") || m.updatingFor != "" {
		t.Fatal(m.View())
	}
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.updatingFor != "" {
		t.Fatal("repeated enter must never start updates")
	}
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEsc})
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != modeNormal || m.updatingFor != "" {
		t.Fatal("cancel left queue active")
	}
	m.updatingFor = "one"
	stepBatch(&m, keyRunes("4"))
	if m.mode != modeNormal || m.statusMsg != updateBusyStatus {
		t.Fatal("competing queue accepted")
	}
}

func TestBatchVerificationAndStop(t *testing.T) {
	m := batchModel("one", "two", "three", "four")
	stepBatch(&m, keyRunes("4"))
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	stepBatch(&m, planFor(m, nil))
	stepBatch(&m, planFor(m, updater.ErrUnknownManager))
	stepBatch(&m, planFor(m, nil))
	stepBatch(&m, planFor(m, nil))
	if !strings.Contains(m.View(), "unknown manager") {
		t.Fatal(m.View())
	}
	stepBatch(&m, keyRunes("y"))
	if m.updatingFor != "one" {
		t.Fatal("wrong first tool")
	}
	stepBatch(&m, updateDoneMsg{tool: "one"})
	stepBatch(&m, installedMsg{toolName: "one", installed: "1.0.0", present: true})
	stepBatch(&m, batchVerifiedMsg{m.batch.generation - 1, installedMsg{toolName: "one", installed: "2.0.0", present: true}})
	if m.batch.phase != batchVerifying || m.updateOutcome.verified {
		t.Fatal("unrelated version probe advanced queue")
	}
	stepBatch(&m, batchVerifiedMsg{m.batch.generation, installedMsg{toolName: "one", installed: "1.0.0", present: true}})
	if m.batch.count(batchFailed) != 1 || m.updatingFor != "three" {
		t.Fatal("no-op counted as verified or queue stalled")
	}
	stepBatch(&m, keyRunes("s"))
	stepBatch(&m, keyRunes("U"))
	if m.mode != modeBatch || m.updatingFor != "three" {
		t.Fatal("stop interrupted active tool")
	}
	stepBatch(&m, updateDoneMsg{tool: "three"})
	stepBatch(&m, batchVerifiedMsg{m.batch.generation, installedMsg{toolName: "three", installed: "2.0.0", present: true}})
	if m.batch.phase != batchReport || m.batch.count(batchOK) != 1 || m.batch.count(batchSkipped) != 2 || m.hasUpdate("three") || m.updatingFor != "" {
		t.Fatalf("bad final state: %+v", m.batch)
	}
	stepBatch(&m, keyRunes("r"))
	if m.batch.current != 0 || m.batch.count(batchPending) != 1 {
		t.Fatal("retry must target only failed items")
	}
	stepBatch(&m, planFor(m, nil))
	if m.batch.phase != batchReview || m.updatingFor != "" {
		t.Fatal("retry bypassed confirmation")
	}
}

func TestBatchPreflightAndStaleRelease(t *testing.T) {
	m := batchModel("first", "second", "third")
	stepBatch(&m, keyRunes("4"))
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	msg := planFor(m, nil)
	msg.installed = "2.0.0"
	stepBatch(&m, msg)
	stepBatch(&m, planFor(m, errors.New("manager missing")))
	stepBatch(&m, planFor(m, nil))
	m.versions["third"] = VersionInfo{Installed: "1.0.0", Latest: "v3.0.0"}
	cmd := stepBatch(&m, keyRunes("y"))
	if cmd != nil || m.batch.phase != batchReport || m.batch.count(batchFailed) != 1 || m.batch.count(batchSkipped) != 2 {
		t.Fatalf("stale plan ran: %+v", m.batch)
	}
}

func TestBatchLongReview(t *testing.T) {
	m := batchModel("one")
	stepBatch(&m, keyRunes("4"))
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	msg := planFor(m, nil)
	msg.plan.Display = "echo bad\n\x1b[2J" + strings.Repeat("x", 1300) + "END"
	stepBatch(&m, msg)
	if strings.Contains(m.renderBatch(), "\x1b[2J") {
		t.Fatal("control sequence reached terminal")
	}
	for range 24 {
		stepBatch(&m, keyRunes("j"))
	}
	overlay := m.renderBatch()
	if !strings.Contains(overlay, "END") || lipgloss.Width(overlay) > 76 || lipgloss.Height(overlay) > 20 {
		t.Fatalf("review clipped or oversized: %s", overlay)
	}
}

// Exercise the real detection, command stream, exit handling and version
// probes with two local shell fixtures. No package manager is called.
func TestBatchLocalCommands(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX test executables")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BATCH_DIR", dir)
	m := batchModel("kk-first", "kk-second")
	for i, tool := range m.tools {
		script := fmt.Sprintf("#!/bin/sh\nif [ -f \"$BATCH_DIR/%s.version\" ]; then echo 2.0.0; else echo 1.0.0; fi\n", tool.Name)
		if err := os.WriteFile(filepath.Join(dir, tool.Name), []byte(script), 0700); err != nil {
			t.Fatal(err)
		}
		m.tools[i].UpdateCmd = fmt.Sprintf(`echo %s >> "$BATCH_DIR/runs"; echo progress; : > "$BATCH_DIR/%s.version"`, tool.Name, tool.Name)
	}
	m.tools[0].UpdateCmd = `if [ ! -f "$BATCH_DIR/attempt" ]; then : > "$BATCH_DIR/attempt"; echo offline; exit 7; fi; ` + m.tools[0].UpdateCmd
	stepBatch(&m, keyRunes("4"))
	stepBatch(&m, keyRunes("a"))
	drain := func(cmd tea.Cmd) {
		t.Helper()
		for cmd != nil {
			msg := cmd()
			if commands, ok := msg.(tea.BatchMsg); ok {
				// beginUpdate pairs the spinner tick with the streaming command.
				if len(commands) != 2 {
					t.Fatalf("unexpected commands: %d", len(commands))
				}
				msg = commands[1]()
			}
			cmd = stepBatch(&m, msg)
		}
	}
	drain(stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter}))
	if m.batch.phase != batchReview {
		t.Fatal(m.View())
	}
	if _, err := os.Stat(filepath.Join(dir, "attempt")); !os.IsNotExist(err) {
		t.Fatal("executed before approval")
	}
	drain(stepBatch(&m, keyRunes("y")))
	if m.batch.phase != batchReport || !strings.Contains(m.View(), "offline") || m.batch.count(batchOK) != 1 {
		t.Fatal(m.View())
	}
	drain(stepBatch(&m, keyRunes("r")))
	if m.batch.phase != batchReview || m.batch.count(batchPending) != 1 {
		t.Fatal(m.View())
	}
	drain(stepBatch(&m, keyRunes("y")))
	data, err := os.ReadFile(filepath.Join(dir, "runs"))
	if err != nil || string(data) != "kk-second\nkk-first\n" || m.batch.count(batchOK) != 2 || m.updateCount() != 0 {
		t.Fatalf("runs=%q err=%v\n%s", data, err, m.View())
	}
}

func TestBatchVerificationRequiresTarget(t *testing.T) {
	for _, tc := range []struct {
		installed string
		present   bool
		want      batchResult
	}{
		{"", false, batchFailed},
		{"", true, batchFailed},
		{"0.9.0", true, batchFailed},
		{"1.5.0", true, batchFailed},
		{"2.0.0", true, batchOK},
		{"2.1.0", true, batchOK},
	} {
		m := batchModel("one")
		stepBatch(&m, keyRunes("4"))
		stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
		stepBatch(&m, planFor(m, nil))
		stepBatch(&m, keyRunes("y"))
		stepBatch(&m, updateDoneMsg{tool: "one"})
		stepBatch(&m, batchVerifiedMsg{m.batch.generation, installedMsg{toolName: "one", installed: tc.installed, present: tc.present}})
		if m.batch.phase != batchReport || m.batch.items[0].result != tc.want || m.versions["one"].Installed != tc.installed {
			t.Errorf("installed=%q present=%v: %+v", tc.installed, tc.present, m.batch)
		}
	}
}

func TestBatchShortcutsInDialog(t *testing.T) {
	m := batchModel("first", "second")
	stepBatch(&m, keyRunes("4"))
	check := func(want ...string) {
		t.Helper()
		view := stripANSI(m.renderBatch())
		for _, label := range want {
			if !strings.Contains(view, label) {
				t.Fatalf("missing %q in phase %d\n%s", label, m.batch.phase, view)
			}
		}
	}
	check("[↑↓] move", "[space] toggle", "[a] clear all", "[r] reload", "[enter] review", "[esc] close", "[?] keys")
	stepBatch(&m, keyRunes("a"))
	check("[a] select all")
	if strings.Contains(m.renderBatch(), "[enter]") {
		t.Fatal("review offered with no selection")
	}
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyDown})
	stepBatch(&m, keyRunes("?"))
	check("Queue keys", "Select or deselect")
	stepBatch(&m, tea.KeyMsg{Type: tea.KeySpace})
	stepBatch(&m, keyRunes("a"))
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.batch.showKeys || m.batch.cursor != 1 || m.batch.count(batchPending) != 0 {
		t.Fatal("help affected the selection")
	}
	stepBatch(&m, tea.KeyMsg{Type: tea.KeySpace})
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	check("[esc] cancel checks")
	stepBatch(&m, planFor(m, nil))
	check("[y] run selected", "[esc] back")
	stepBatch(&m, keyRunes("?"))
	stepBatch(&m, keyRunes("y"))
	if m.updatingFor != "" || m.batch.phase != batchReview {
		t.Fatal("help passed y through to the confirmation")
	}
	stepBatch(&m, keyRunes("?"))
	stepBatch(&m, keyRunes("y"))
	check("[s] stop after this tool")
	stepBatch(&m, keyRunes("?"))
	stepBatch(&m, keyRunes("s"))
	check("Stopping after the current tool")
	stepBatch(&m, updateDoneMsg{tool: "second", err: errors.New("offline")})
	check("[r] retry failed", "[esc] close")
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.mode != modeNormal {
		t.Fatal("could not exit report")
	}
}

func TestBatchFooterStaysVisible(t *testing.T) {
	var tools []string
	for i := range 32 {
		tools = append(tools, fmt.Sprintf("tool-%02d", i))
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 54, Height: 16}, {Width: 130, Height: 30}} {
		m := batchModel(tools...)
		stepBatch(&m, size)
		stepBatch(&m, keyRunes("4"))
		for range tools {
			stepBatch(&m, keyRunes("j"))
		}
		view := stripANSI(m.View())
		if !strings.Contains(view, "tool-31") || !strings.Contains(view, "[enter] review") || !strings.Contains(view, "[?] keys") || lipgloss.Width(m.renderBatch()) > size.Width-4 || lipgloss.Height(m.renderBatch()) > size.Height-4 {
			t.Fatalf("selection or footer clipped at %+v\n%s", size, view)
		}
		stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
		for range tools {
			stepBatch(&m, planFor(m, nil))
		}
		for range 80 {
			stepBatch(&m, keyRunes("j"))
		}
		offset := m.batch.offset
		stepBatch(&m, keyRunes("?"))
		stepBatch(&m, keyRunes("k"))
		stepBatch(&m, keyRunes("?"))
		view = stripANSI(m.View())
		if m.batch.offset != offset || !strings.Contains(view, "test-update tool-31") || !strings.Contains(view, "[y] run selected") {
			t.Fatalf("review scroll lost at %+v\n%s", size, view)
		}
	}
}
