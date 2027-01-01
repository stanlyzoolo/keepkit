package proc

import (
	"os/exec"
	"time"
)

// PrepareProbe bounds output collection for CommandContext probes using
// Output or CombinedOutput. A descendant can inherit the pipes and outlive
// the executable. In that case WaitDelay rejects incomplete probe data.
func PrepareProbe(cmd *exec.Cmd) {
	DetachTTY(cmd)
	cmd.Cancel = func() error { return KillGroup(cmd) }
	cmd.WaitDelay = 250 * time.Millisecond
}
