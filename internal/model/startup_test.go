package model

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/version"
)

func startupCollection(n int) Model {
	meta := make([]loader.ToolMeta, n)
	for i := range meta {
		name := fmt.Sprintf("kk-start-%03d", i)
		meta[i] = loader.ToolMeta{Name: name, GitHub: "owner/" + name}
	}
	return New(meta)
}

func TestStartupFanout(t *testing.T) {
	m := startupCollection(64)
	cmds := m.Init()().(tea.BatchMsg)
	if len(cmds) > 11 {
		t.Fatalf("64 tools dispatched %d commands at once", len(cmds))
	}
}

func TestStartupRevisit(t *testing.T) {
	m := startupCollection(1)
	m.Init()
	if cmd := m.autoFetchCmdsForSelected(); cmd != nil {
		t.Fatal("returning to the first tool scheduled more work before startup answered")
	}
}

func TestStartupDrainsAndPrioritizesSelection(t *testing.T) {
	t.Cleanup(version.SetConfigDirForTesting(t.TempDir()))
	t.Setenv("PATH", t.TempDir())
	m := startupCollection(64)
	m.width, m.height = 100, 30
	m.metaSelected = 52
	cache := version.Cache{}
	for _, tool := range m.tools {
		cache[tool.GitHub] = version.CacheEntry{CheckedAt: time.Now(), Latest: "v2", RepoStatus: "active", Body: "notes", ReadmeCheckedAt: time.Now(), Readme: "text"}
	}
	version.SaveCache(cache)
	// Skip the separate rate request. All remaining commands use local fixtures.
	cmds := m.Init()().(tea.BatchMsg)[1:]
	seen := map[string]int{}
	var local, remote []string
	for len(cmds) > 0 {
		cmd := cmds[0]
		cmds = cmds[1:]
		msg := cmd()
		if checked, ok := msg.(checkDone); ok {
			switch checked.result.(type) {
			case installedMsg:
				local = append(local, checked.job.name)
			case remoteMsg:
				remote = append(remote, checked.job.name)
			}
			seen[checked.job.name]++
		}
		if next := stepBatch(&m, msg); next != nil {
			cmds = append(cmds, next)
		}
		if len(local) == 1 && len(remote) == 1 && m.metaSelected == 52 {
			m.metaSelected = 63
			// Isolate reprioritizing the checks already scheduled.
			m.changelogData[m.tools[63].Name] = changelogMsg{}
			m.readmeData[m.tools[63].Name] = readmeMsg{}
			if m.autoFetchCmdsForSelected() != nil {
				t.Fatal("priority change duplicated a check")
			}
		}
	}
	for _, order := range [][]string{local, remote} {
		if len(order) != 64 || order[0] != m.tools[52].Name || order[5] != m.tools[63].Name {
			t.Fatalf("unexpected scheduling: %v", order)
		}
	}
	for _, tool := range m.tools {
		v := m.versions[tool.Name]
		if !v.InstalledKnown || v.Latest != "v2" || seen[tool.Name] < 2 {
			t.Fatalf("incomplete %s: %+v", tool.Name, v)
		}
	}
	if m.checks().local.running != 0 || m.checks().remote.running != 0 {
		t.Fatal("slots leaked")
	}
}

func TestStartupLateCheckCannotReplaceRefresh(t *testing.T) {
	m := startupCollection(1)
	name := m.tools[0].Name
	q := &m.checks().remote
	stale := q.schedule(name, func() tea.Msg { return remoteMsg{toolName: name, latest: "old"} }, false)
	m.refreshSelectedCmd(m.tools[0])
	stepBatch(&m, remoteMsg{toolName: name, latest: "new", conclusive: true})
	stepBatch(&m, stale())
	if m.versions[name].Latest != "new" || q.running != 0 {
		t.Fatal("stale answer overwrote manual refresh or leaked a slot")
	}
}

func TestStartupFastNavigation(t *testing.T) {
	m := startupCollection(64)
	m.Init()
	for i := range m.tools {
		m.metaSelected = i
		m.autoFetchCmdsForSelected()
	}
	q := m.checks()
	if q.local.running != 4 || q.remote.running != 4 || q.notes.running != 2 || q.readme.running != 2 {
		t.Fatal("rapid navigation bypassed background limits")
	}
	m.metaSelected = 42
	if m.autoFetchCmdsForSelected() != nil || q.notes.waiting[0].name != m.tools[42].Name || q.readme.waiting[0].name != m.tools[42].Name {
		t.Fatal("revisit must promote waiting documents without duplicating requests")
	}
}

// Isolate the event-loop work of merging startup checks from subprocesses,
// network latency and terminal I/O. Every eighth tool has an update.
func BenchmarkStartupMerges(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		m := startupCollection(64)
		stepBatch(&m, tea.WindowSizeMsg{Width: 120, Height: 32})
		for i, t := range m.tools {
			latest := "1.0.0"
			if i%8 == 0 {
				latest = "2.0.0"
			}
			stepBatch(&m, installedMsg{toolName: t.Name, installed: "1.0.0", present: true})
			stepBatch(&m, remoteMsg{toolName: t.Name, latest: latest, conclusive: true})
		}
		if m.updateCount() != 8 {
			b.Fatal("missing updates")
		}
	}
}

func TestBackgroundResultsPreserveUnchangedPanels(t *testing.T) {
	m := startupCollection(2)
	stepBatch(&m, tea.WindowSizeMsg{Width: 120, Height: 30})
	name := m.tools[1].Name
	m.briefViewport.SetContent("visible card")
	stepBatch(&m, installedMsg{toolName: name, installed: "1.0.0", present: true})
	m.toolsViewport.SetContent("unchanged list")
	stepBatch(&m, remoteMsg{toolName: name, latest: "v1.0.0", conclusive: true})
	stepBatch(&m, changelogMsg{toolName: name, body: "other notes"})
	if !strings.Contains(m.toolsViewport.View(), "unchanged list") || !strings.Contains(m.briefViewport.View(), "visible card") {
		t.Fatal("unrelated result rebuilt unchanged panels")
	}
	stepBatch(&m, remoteMsg{toolName: name, latest: "v2.0.0", conclusive: true})
	if m.metaSelected != 1 || !strings.Contains(m.toolsViewport.View(), "↑") || !strings.Contains(m.briefViewport.View(), "visible card") {
		t.Fatal("new update must reorder the list and preserve the selected card")
	}
}

func TestReadmeKeySharesNavigationSlots(t *testing.T) {
	t.Cleanup(version.SetConfigDirForTesting(t.TempDir()))
	m := startupCollection(4)
	stepBatch(&m, tea.WindowSizeMsg{Width: 120, Height: 24})
	cache := version.Cache{}
	for _, tool := range m.tools {
		cache[tool.GitHub] = version.CacheEntry{ReadmeCheckedAt: time.Now(), Readme: "Docs for " + tool.Name}
	}
	version.SaveCache(cache)
	open := func(i int) tea.Cmd {
		m.metaSelected = i
		m.focus = focusHelp
		m.helpMode = helpModeHelp
		return stepBatch(&m, keyRunes("R"))
	}
	first, second := open(0), open(1)
	if first == nil || second == nil {
		t.Fatal("expected two initial reads")
	}
	for _, i := range []int{2, 3, 2} {
		if open(i) != nil {
			t.Fatal("R started a third read while both slots were occupied")
		}
	}
	next := stepBatch(&m, first())
	if next == nil {
		t.Fatal("waiting read did not start")
	}
	last := stepBatch(&m, next())
	if last == nil || !strings.Contains(m.readmeData[m.tools[2].Name].content, "Docs for kk-start-002") {
		t.Fatal("revisiting a waiting tool did not prioritize its README")
	}
	if stepBatch(&m, last()) != nil || stepBatch(&m, second()) != nil || len(m.readmeData) != 4 {
		t.Fatal("duplicate or missing reads")
	}
}
