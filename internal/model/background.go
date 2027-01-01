package model

import (
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stanlyzoolo/keepkit/internal/loader"
)

// Only the Bubble Tea event loop touches queue state. Each completion frees
// one slot. Waiting work has no goroutine and no running timeout.
type checkQueue struct {
	limit, running int
	waiting        []*checkJob
	jobs           map[string]*checkJob
}

type checkJob struct {
	name string
	run  tea.Cmd
}

type checkDone struct {
	queue  *checkQueue
	job    *checkJob
	result tea.Msg
}

func (q *checkQueue) schedule(name string, run tea.Cmd, priority bool) tea.Cmd {
	if run == nil {
		return nil
	}
	if q.jobs == nil {
		q.jobs = make(map[string]*checkJob)
	}
	if q.jobs[name] != nil {
		if priority {
			q.promote(name)
		}
		return nil
	}
	job := &checkJob{name: name, run: run}
	q.jobs[name] = job
	if priority {
		q.waiting = slices.Insert(q.waiting, 0, job)
	} else {
		q.waiting = append(q.waiting, job)
	}
	return q.next()
}

func (q *checkQueue) promote(name string) {
	if job := q.jobs[name]; job != nil {
		if i := slices.Index(q.waiting, job); i > 0 {
			copy(q.waiting[1:i+1], q.waiting[:i])
			q.waiting[0] = job
		}
	}
}

func (q *checkQueue) next() tea.Cmd {
	if len(q.waiting) == 0 || q.running >= q.limit {
		return nil
	}
	job := q.waiting[0]
	q.waiting[0] = nil
	q.waiting = q.waiting[1:]
	q.running++
	return func() tea.Msg { return checkDone{q, job, job.run()} }
}

// A refresh or rename supersedes outstanding work. A running command
// retains its slot until it answers, but cannot overwrite its successor.
func (q *checkQueue) forget(name string) {
	if job := q.jobs[name]; job != nil {
		delete(q.jobs, name)
		if i := slices.Index(q.waiting, job); i >= 0 {
			q.waiting = slices.Delete(q.waiting, i, i+1)
		}
	}
}

func (m Model) finishCheck(done checkDone) (tea.Model, tea.Cmd) {
	q, job := done.queue, done.job
	q.running--
	next := q.next()
	if q.jobs[job.name] != job {
		return m, next
	}
	delete(q.jobs, job.name)
	updated, cmd := m.Update(done.result)
	return updated, tea.Batch(cmd, next)
}

// Init receives a model copy, so the queues live behind a shared pointer.
type backgroundChecks struct {
	local, remote, notes, readme checkQueue
}

func newBackgroundChecks() *backgroundChecks {
	return &backgroundChecks{
		local:  checkQueue{limit: 4},
		remote: checkQueue{limit: 4},
		notes:  checkQueue{limit: 2},
		readme: checkQueue{limit: 2},
	}
}

func (m *Model) checks() *backgroundChecks {
	if m.background == nil {
		m.background = newBackgroundChecks()
	}
	return m.background
}

func (m *Model) forgetChecks(name string) {
	q := m.checks()
	q.local.forget(name)
	q.remote.forget(name)
	q.notes.forget(name)
	q.readme.forget(name)
	delete(m.readmeLoading, name)
	if m.changelogLoadingFor == name {
		m.changelogLoadingFor = ""
	}
}

func (m *Model) queueTools(tools []loader.Tool) []tea.Cmd {
	q := m.checks()
	var cmds []tea.Cmd
	for _, t := range tools {
		if cmd := q.local.schedule(t.Name, m.fetchInstalledCmd(t), false); cmd != nil {
			cmds = append(cmds, cmd)
		}
		if t.GitHub != "" {
			if cmd := q.remote.schedule(t.Name, fetchRemoteCmd(t), false); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
	}
	return cmds
}

// Commands outside the check queues can outlive an untrack or rename.
// Capture the entry generation on the event loop, never in the worker.
type entryResult struct {
	name  string
	epoch uint64
	msg   tea.Msg
}

func (m Model) entryCmd(name string, cmd tea.Cmd) tea.Cmd {
	epoch := m.entryEpoch[name]
	return func() tea.Msg { return entryResult{name, epoch, cmd()} }
}
