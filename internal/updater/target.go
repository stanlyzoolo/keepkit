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
	"github.com/stanlyzoolo/keepkit/internal/loader"
)

// Snapshot the directory itself. A "current" symlink can point to a
// different runtime after the user has reviewed a long queue.
type updateTarget struct {
	ref     discovery.Ref
	version string
	root    os.FileInfo
}

// Prepare checks whether a plan can be offered for review. Only manager
// queries may run here. Resolve again at launch because review can stay
// open indefinitely and earlier queue items can change the environment.
func Prepare(t loader.Tool) (Plan, error) {
	plan, err := Detect(t)
	if err != nil {
		return Plan{}, err
	}
	if _, err = plan.Command(context.Background()); err != nil {
		return Plan{}, err
	}
	return plan, nil
}

// MatchesInstalled compares the imported package snapshot with the
// local version shown to the user. Other plans have no package snapshot.
func (p Plan) MatchesInstalled(installed string) bool {
	return p.target == nil || p.target.version == installed
}

var errMissingInstall = errors.New("saved installation unavailable · restore and refresh")

func importedPlan(ref discovery.Ref) (Plan, error) {
	root, err := os.Stat(ref.Root)
	if err != nil || !root.IsDir() {
		return Plan{}, errors.New("saved installation folder unavailable · check access")
	}
	it, ok := ref.Current()
	if !ok {
		return Plan{}, errMissingInstall
	}
	var argv []string
	switch it.Manager {
	case "brew":
		argv = []string{"brew", "upgrade", it.Package}
	case "cargo":
		if it.CargoSource != "crates.io" {
			return Plan{}, errors.New("unverified Cargo source · set update_cmd")
		}
		argv = []string{"cargo", "install", "--registry", "crates-io", it.Package}
	case "go":
		argv = []string{"go", "install", it.Package + "@latest"}
	case "npm":
		argv = []string{"npm", "install", "-g", it.Package}
	default:
		return Plan{}, ErrUnknownManager
	}
	plan := autoPlan(it.Manager, argv)
	plan.target = &updateTarget{ref: it.Ref, version: it.Version, root: root}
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
		if errors.Is(cmd.Err, exec.ErrNotFound) {
			return nil, fmt.Errorf("%s missing from PATH · restore and retry", p.Argv[0])
		}
		if errors.Is(cmd.Err, exec.ErrDot) {
			return nil, fmt.Errorf("%s resolves locally · use an absolute PATH entry", p.Argv[0])
		}
		return nil, cmd.Err
	}
	if p.target == nil {
		return cmd, nil
	}
	t := p.target
	probe, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	active := discovery.ManagerRoot(probe, t.ref.Manager, cmd.Path)
	if errors.Is(probe.Err(), context.DeadlineExceeded) {
		return nil, fmt.Errorf("%s check timed out · retry", p.Manager)
	}
	if err := probe.Err(); err != nil {
		return nil, err
	}
	if !filepath.IsAbs(active) {
		return nil, fmt.Errorf("unknown install path · %s", discovery.RootHint(p.Manager))
	}
	if !t.sameRoot(active) || !t.sameRoot(t.ref.Root) {
		return nil, fmt.Errorf("install path changed · %s", discovery.RootHint(p.Manager))
	}
	current, ok := t.ref.Current()
	if !ok {
		return nil, errMissingInstall
	}
	if !p.MatchesInstalled(current.Version) {
		return nil, errors.New("version changed · refresh and review again")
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
