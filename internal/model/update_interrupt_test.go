package model

import (
	"context"
	"errors"
	"os/exec"
	"runtime"
	"testing"
	"time"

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
