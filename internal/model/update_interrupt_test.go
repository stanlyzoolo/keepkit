package model

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stanlyzoolo/keepkit/internal/updater"
)

func TestUpdateDeadline(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixtures")
	}
	for _, tc := range []struct {
		name string
		argv []string
	}{
		{"shell", []string{"sh", "-c", "echo ready; sleep 3"}},
		{"inherited-output", []string{"python3", "-c", "import subprocess,time; subprocess.Popen(['sleep','3'],start_new_session=True); print('ready',flush=True); time.sleep(3)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := exec.LookPath(tc.argv[0]); err != nil {
				t.Skip(err)
			}
			cmd := runUpdateCmd(t.Context(), updater.Plan{Argv: tc.argv}, "probe", time.Second)
			chunk, ok := cmd().(updateChunkMsg)
			if !ok || chunk.line != "ready" {
				t.Fatal("fixture did not start")
			}
			done := waitForChunkCmd(chunk.tool, chunk.ch)().(updateDoneMsg)
			if done.elapsed > 2*time.Second || !errors.Is(done.err, context.DeadlineExceeded) {
				t.Fatalf("want 1s timeout, got %v after %v", done.err, done.elapsed)
			}
		})
	}
}

func startInterruptBatch(m *Model) tea.Cmd {
	stepBatch(m, keyRunes("4"))
	stepBatch(m, tea.KeyMsg{Type: tea.KeyEnter})
	first := planFor(*m, nil)
	first.plan.Argv = []string{"sh", "-c", "echo ready; sleep 3"}
	stepBatch(m, first)
	stepBatch(m, planFor(*m, nil))
	return stepBatch(m, keyRunes("y"))
}

func TestBatchAbortRunningCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	m := batchModel("one", "two")
	cmds := startInterruptBatch(&m)().(tea.BatchMsg)
	next := stepBatch(&m, cmds[1]())
	stepBatch(&m, keyRunes("x"))
	if m.batch.stopping {
		t.Fatal("unarmed abort")
	}
	stepBatch(&m, keyRunes("s"))
	if !strings.Contains(stripANSI(m.renderBatch()), "[x] abort") {
		t.Error("no explicit abort shortcut")
	}
	stepBatch(&m, keyRunes("x"))
	done := next().(updateDoneMsg)
	if !errors.Is(done.err, context.Canceled) || done.elapsed > 2*time.Second {
		t.Fatalf("cancel returned %v after %v", done.err, done.elapsed)
	}
	if stepBatch(&m, done) == nil || m.batch.phase != batchVerifying {
		t.Fatal("missing verification")
	}
	stepBatch(&m, batchVerifiedMsg{m.batch.generation, installedMsg{toolName: "one", installed: "1.0.0", present: true}})
	if m.batch.phase != batchReport || m.batch.count(batchFailed) != 1 || m.batch.count(batchSkipped) != 1 || !strings.Contains(m.renderBatch(), "cancelled") {
		t.Fatal(m.renderBatch())
	}
	stepBatch(&m, keyRunes("r"))
	if m.batch.current != 0 || m.batch.count(batchPending) != 1 || m.updatingFor != "" {
		t.Fatal(m.renderBatch())
	}
}

func TestBatchTimeoutChecksInstalledBeforeReport(t *testing.T) {
	m := batchModel("one", "two")
	startInterruptBatch(&m)
	stepBatch(&m, updateDoneMsg{tool: "one", err: context.DeadlineExceeded})
	if m.batch.phase != batchVerifying || m.updatingFor != "" {
		t.Fatalf("timeout advanced to %q before verification", m.updatingFor)
	}
	stepBatch(&m, batchVerifiedMsg{m.batch.generation, installedMsg{toolName: "one", installed: "2.0.0", present: true}})
	if m.batch.phase != batchReport || m.batch.count(batchOK) != 1 || m.batch.count(batchSkipped) != 1 || m.hasUpdate("one") || !strings.Contains(m.renderBatch(), "timed out") {
		t.Fatal(m.renderBatch())
	}
}
