package updater

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/stanlyzoolo/keepkit/internal/discovery"
)

// Snapshot the directory itself. A "current" symlink can point to a
// different runtime after the user has reviewed a long queue.
type updateTarget struct {
	ref     discovery.Ref
	version string
	root    os.FileInfo
}

func importedPlan(ref discovery.Ref) (Plan, error) {
	root, err := os.Stat(ref.Root)
	if err != nil || !root.IsDir() {
		return Plan{}, fmt.Errorf("%s installation directory unavailable", ref.Manager)
	}
	it, ok := ref.Current()
	if !ok {
		return Plan{}, fmt.Errorf("%s installation missing: %w", ref.Command, ErrUnknownManager)
	}
	var argv []string
	switch it.Manager {
	case "brew":
		argv = []string{"brew", "upgrade", it.Package}
	case "cargo":
		argv = []string{"cargo", "install", it.Package}
	case "go":
		argv = []string{"go", "install", it.Package + "@latest"}
	case "npm":
		argv = []string{"npm", "install", "-g", it.Package}
	default:
		return Plan{}, ErrUnknownManager
	}
	plan := autoPlan(it.Manager, argv)
	plan.target = &updateTarget{ref: ref, version: it.Version, root: root}
	return plan, nil
}

// Command is the final check shared by single and batch updates. Resolve
// the executable once so the root probe and update use the same manager.
func (p Plan) Command(ctx context.Context) (*exec.Cmd, error) {
	if len(p.Argv) == 0 {
		return nil, errors.New("empty update command")
	}
	cmd := exec.CommandContext(ctx, p.Argv[0], p.Argv[1:]...)
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	if p.target == nil {
		return cmd, nil
	}
	t := p.target
	probe, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	active := discovery.ManagerRoot(probe, t.ref.Manager, cmd.Path)
	if !filepath.IsAbs(active) {
		return nil, fmt.Errorf("could not verify %s installation directory", p.Manager)
	}
	if !t.sameRoot(active) || !t.sameRoot(t.ref.Root) {
		return nil, fmt.Errorf("%s installation directory changed · review again", p.Manager)
	}
	current, ok := t.ref.Current()
	if !ok || current.Version != t.version {
		return nil, fmt.Errorf("%s installation changed · review again", t.ref.Command)
	}
	// Explicit environment settings also keep project-local Cargo config
	// or Go toolchain selection from redirecting the destination.
	switch p.Manager {
	case "cargo":
		cmd.Env = append(cmd.Environ(), "CARGO_INSTALL_ROOT="+active)
	case "go":
		cmd.Env = append(cmd.Environ(), "GOBIN="+active)
	}
	return cmd, nil
}

func (t *updateTarget) sameRoot(dir string) bool {
	info, err := os.Stat(dir)
	return err == nil && os.SameFile(t.root, info)
}
