package model

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stanlyzoolo/keepkit/internal/loader"
)

func TestBatchRestoreAfterRestart(t *testing.T) {
	t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
	m := batchModel("one", "two", "third")
	m.tools[2].UpdateCmd = "custom"
	startInterruptBatch(&m)
	path := filepath.Join(filepath.Dir(loader.MetaPath()), "queue.json")
	check := func(want string) {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil || strings.TrimSpace(string(data)) != want {
			t.Fatalf("saved names %q, want %q (%v)", data, want, err)
		}
	}
	check(`["one","two"]`)
	stepBatch(&m, updateDoneMsg{tool: "one"})
	check(`["one","two"]`)
	stepBatch(&m, batchVerifiedMsg{m.batch.generation, installedMsg{toolName: "one", installed: "2.0.0", present: true}})
	check(`["two"]`)

	// Simulate a fresh launch with a changed collection and updater.
	restarted := batchModel("one", "two", "new")
	restarted.tools[1].UpdateCmd = "changed custom"
	stepBatch(&restarted, keyRunes("4"))
	if !strings.Contains(stripANSI(restarted.renderBatch()), "[c] restore") {
		t.Fatal(restarted.renderBatch())
	}
	stepBatch(&restarted, keyRunes("c"))
	if restarted.batch.count(batchPending) != 1 || !restarted.batch.items[1].selected || restarted.batch.phase != batchChoose {
		t.Fatal(restarted.renderBatch())
	}
	stepBatch(&restarted, tea.KeyMsg{Type: tea.KeyEnter})
	fresh := planFor(restarted, nil)
	fresh.plan.Display = "changed custom"
	stepBatch(&restarted, fresh)
	if restarted.batch.phase != batchReview || restarted.updatingFor != "" || !strings.Contains(restarted.renderBatch(), "changed custom") {
		t.Fatal(restarted.renderBatch())
	}
	stepBatch(&restarted, keyRunes("y"))
	stepBatch(&restarted, updateDoneMsg{tool: "two"})
	stepBatch(&restarted, batchVerifiedMsg{restarted.batch.generation, installedMsg{toolName: "two", installed: "2.0.0", present: true}})
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("checkpoint left behind: %v", err)
	}
}

func TestBatchContinueStoppedOnly(t *testing.T) {
	t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
	m := batchModel("one", "two")
	startInterruptBatch(&m)
	stepBatch(&m, keyRunes("s"))
	stepBatch(&m, updateDoneMsg{tool: "one", err: os.ErrPermission})
	if !strings.Contains(stripANSI(m.renderBatch()), "[c] review remaining") {
		t.Fatal(m.renderBatch())
	}
	stepBatch(&m, keyRunes("c"))
	if m.batch.current != 1 || m.batch.phase != batchChecking || m.batch.count(batchFailed) != 1 || m.batch.count(batchPending) != 1 {
		t.Fatal(m.renderBatch())
	}
	stepBatch(&m, planFor(m, nil))
	if m.batch.phase != batchReview || m.updatingFor != "" {
		t.Fatal(m.renderBatch())
	}
}

func TestBatchRecoveryUnavailable(t *testing.T) {
	for _, broken := range []string{"malformed", "unwritable"} {
		t.Run(broken, func(t *testing.T) {
			t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
			dir := filepath.Dir(loader.MetaPath())
			// A regular file in place of the directory reliably blocks creation
			// even when tests run with elevated filesystem privileges.
			path := dir
			if broken == "malformed" {
				if err := os.MkdirAll(dir, 0700); err != nil {
					t.Fatal(err)
				}
				path = filepath.Join(dir, "queue.json")
			}
			if err := os.WriteFile(path, []byte(`["one",`), 0600); err != nil {
				t.Fatal(err)
			}
			m := batchModel("one", "two")
			stepBatch(&m, keyRunes("4"))
			if !strings.Contains(m.renderBatch(), "recovery unavailable") || m.batch.canRestore() {
				t.Fatal(m.renderBatch())
			}
			stepBatch(&m, keyRunes("c"))
			if m.batch.count(batchPending) != 2 || m.updatingFor != "" {
				t.Fatal("unreadable selection applied")
			}
			stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
			stepBatch(&m, planFor(m, nil))
			stepBatch(&m, planFor(m, nil))
			stepBatch(&m, keyRunes("y"))
			if m.updatingFor != "one" || m.batch.recoveryFailed != (broken == "unwritable") {
				t.Fatal(m.renderBatch())
			}
		})
	}
}

// Simulate a crash after a command changed the installed version but before
// KeepKit received verification. The local probe must win over the old card.
func TestBatchRestoreChecksDiskBeforeReview(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures")
	}
	t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("BATCH_DIR", dir)
	if err := loader.SavePendingUpdates([]string{"kk-complete", "kk-pending"}); err != nil {
		t.Fatal(err)
	}
	m := batchModel("kk-complete", "kk-pending")
	for i, v := range []string{"2.0.0", "1.0.0"} {
		tool := &m.tools[i]
		if err := os.WriteFile(filepath.Join(dir, tool.Name), []byte("#!/bin/sh\necho "+v+"\n"), 0700); err != nil {
			t.Fatal(err)
		}
		tool.UpdateCmd = `echo ` + tool.Name + ` >> "$BATCH_DIR/runs"`
	}
	stepBatch(&m, keyRunes("4"))
	stepBatch(&m, keyRunes("c"))
	for cmd := stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil; {
		cmd = stepBatch(&m, cmd())
	}
	if m.batch.phase != batchReview || m.batch.count(batchSkipped) != 1 || m.batch.count(batchPending) != 1 || m.hasUpdate("kk-complete") || !strings.Contains(m.renderBatch(), "echo kk-pending") {
		t.Fatal(m.renderBatch())
	}
	runs := filepath.Join(dir, "runs")
	if _, err := os.Stat(runs); !os.IsNotExist(err) {
		t.Fatalf("started before confirmation: %v", err)
	}
	cmds := stepBatch(&m, keyRunes("y"))().(tea.BatchMsg)
	for cmd := cmds[1]; cmd != nil; {
		cmd = stepBatch(&m, cmd())
	}
	if data, err := os.ReadFile(runs); err != nil || string(data) != "kk-pending\n" {
		t.Fatalf("unexpected runs %q, err=%v", data, err)
	}
}
