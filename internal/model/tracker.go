package model

import (
	"errors"
	"slices"

	"github.com/stanlyzoolo/keepkit/internal/loader"
)

// WithTracker attaches the revision read alongside the initial tool list.
func (m Model) WithTracker(t loader.Tracker) Model {
	m.tracker = t
	return m
}

// Stage edits on a separate slice. The UI and its selection must still
// represent the saved records if the disk is full or another writer won.
func (m *Model) saveEntry(entry loader.ToolMeta) bool {
	return m.saveTracker(loader.UpsertMeta(slices.Clone(m.meta), entry))
}

func (m *Model) saveTracker(next []loader.ToolMeta) bool {
	err := m.tracker.Save(next)
	switch {
	case err == nil:
		m.meta = next
		m.saveProblem = ""
		return true
	case errors.Is(err, loader.ErrTrackerChanged):
		m.saveProblem = "not saved · meta.yaml changed · reopen KeepKit"
	case errors.Is(err, loader.ErrTrackerBusy):
		m.saveProblem = "not saved · another session is saving · retry"
	case errors.Is(err, loader.ErrTrackerInvalid):
		m.saveProblem = "not saved · invalid meta.yaml · check the file"
	default:
		m.saveProblem = "not saved · check disk space and permissions · retry"
	}
	return false
}
