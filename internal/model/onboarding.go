package model

import (
	"context"
	"fmt"
	"maps"
	"os"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/stanlyzoolo/keepkit/internal/discovery"
	"github.com/stanlyzoolo/keepkit/internal/loader"
)

type setupPage int

const (
	quickStart setupPage = iota
	reviewTools
	chooseSources
	manualTool
)

type onboarding struct {
	ctx               context.Context
	cancel            context.CancelFunc
	first, loading    bool
	page, returnTo    setupPage
	sources           []discovery.Source
	enabled, previous map[string]bool
	tracked           map[string]bool
	selected          map[string]bool
	preferred         map[string]discovery.Ref
	dependencies      bool
	source, row       int
	message           string
}

type inventoryMsg struct {
	owner   *onboarding
	sources []discovery.Source
}

func (m Model) WithFirstRun() Model {
	if len(m.meta) == 0 {
		m.openDiscovery(true)
	}
	return m
}

func (m *Model) openDiscovery(first bool) {
	ctx, cancel := context.WithCancel(context.Background())
	m.setup = &onboarding{ctx: ctx, cancel: cancel, first: first, loading: true,
		enabled: map[string]bool{}, tracked: map[string]bool{}, preferred: map[string]discovery.Ref{}}
	m.mode = modeDiscover
}

func (o *onboarding) scanCmd() tea.Cmd {
	return safeCmd("discovery", func() tea.Msg {
		return inventoryMsg{o, discovery.Scan(o.ctx)}
	})
}

func (o *onboarding) receive(sources []discovery.Source, meta []loader.ToolMeta) {
	o.loading = false
	o.message = ""
	o.sources = sources
	for _, mt := range meta {
		o.tracked[strings.ToLower(mt.Name)] = true
		if mt.Install != nil {
			o.tracked[strings.ToLower(mt.Install.Command)] = true
		}
	}
	for _, s := range sources {
		o.enabled[s.Manager] = s.Problem == ""
	}
	if !o.first {
		if o.page == manualTool {
			o.review()
			o.returnTo = reviewTools
			o.page = manualTool
		} else {
			o.review()
		}
	}
}

// A row represents a command, not a package. Keep every origin so the user
// can override PATH independently for each duplicate.
type candidate struct {
	item   discovery.Item
	copies []discovery.Item
}

func (o *onboarding) candidates(all bool) []candidate {
	rows := []candidate{}
	index := map[string]int{}
	for _, s := range o.sources {
		if !all && !o.enabled[s.Manager] {
			continue
		}
		for _, item := range s.Items {
			key := strings.ToLower(item.Command)
			if !all && o.tracked[key] {
				continue
			}
			i, exists := index[key]
			if !exists {
				i = len(rows)
				index[key] = i
				rows = append(rows, candidate{item: item})
			}
			c := &rows[i]
			c.copies = append(c.copies, item)
			prefer := o.preferred[key]
			direct := c.item.Dependency && !item.Dependency
			onPath := c.item.Dependency == item.Dependency && item.OnPath && !c.item.OnPath
			if item.Ref == prefer || (c.item.Ref != prefer && (direct || onPath)) {
				c.item = item
			}
		}
	}
	slices.SortStableFunc(rows, func(a, b candidate) int {
		if a.item.Dependency != b.item.Dependency {
			if a.item.Dependency {
				return 1
			}
			return -1
		}
		return strings.Compare(strings.ToLower(a.item.Command), strings.ToLower(b.item.Command))
	})
	return rows
}

func (o *onboarding) visible() ([]candidate, int) {
	rows := o.candidates(false)
	direct := len(rows)
	for direct > 0 && rows[direct-1].item.Dependency {
		direct--
	}
	deps := len(rows) - direct
	if !o.dependencies || o.page == quickStart {
		rows = rows[:direct]
	}
	return rows, deps
}

func (o *onboarding) review() {
	o.page = reviewTools
	o.row = 0
	o.dependencies = false
	o.selected = map[string]bool{}
	rows, _ := o.visible()
	for _, c := range rows {
		o.selected[c.item.Command] = true
	}
}

func (o *onboarding) cycle(c candidate, step int) {
	for i, it := range c.copies {
		if it.Ref == c.item.Ref {
			next := c.copies[(i+step+len(c.copies))%len(c.copies)]
			o.preferred[strings.ToLower(it.Command)] = next.Ref
			return
		}
	}
}

var manualRepo = regexp.MustCompile(`^(?:(?:https?://)?github\.com/|git@github\.com:)?([a-zA-Z0-9][a-zA-Z0-9-]*/[a-zA-Z0-9_][a-zA-Z0-9_.-]*)/?$`)

func (o *onboarding) manual(raw string) (candidate, string) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return candidate{}, ""
	}
	name, repo := value, ""
	if match := manualRepo.FindStringSubmatch(value); match != nil {
		repo = "github.com/" + strings.TrimSuffix(match[1], ".git")
		_, name, _ = strings.Cut(strings.TrimPrefix(repo, "github.com/"), "/")
	}
	var found candidate
	for _, c := range o.candidates(true) {
		for _, it := range c.copies {
			byRepo := repo != "" && strings.EqualFold(repo, it.Repo)
			byPackage := repo == "" && strings.EqualFold(value, it.Package)
			if byRepo || byPackage || strings.EqualFold(value, it.Command) {
				found = c
				// Explicit package and repository matches beat a different
				// package which happens to expose the same command.
				_, chosen := o.preferred[strings.ToLower(it.Command)]
				if !chosen && (byRepo && !strings.EqualFold(repo, c.item.Repo) || byPackage && !strings.EqualFold(value, c.item.Package)) {
					found.item = it
				}
				break
			}
		}
		if found.item.Command != "" {
			break
		}
	}
	if found.item.Command == "" {
		if !discovery.ValidCommand(name) {
			return candidate{}, "Enter a command, owner/repo or GitHub URL."
		}
		found.item.Command = name
	}
	if repo != "" {
		found.item.Repo = repo
	}
	if o.tracked[strings.ToLower(found.item.Command)] {
		return found, "Already tracking " + found.item.Command + "."
	}
	return found, ""
}

func (m *Model) leaveSetup() tea.Cmd {
	first := m.setup.first
	m.setup.cancel()
	m.setup = nil
	m.mode = modeNormal
	m.trackInput.Blur()
	if first {
		return m.Init()
	}
	return nil
}

func (m *Model) importTools(items []discovery.Item) tea.Cmd {
	o := m.setup
	if len(items) == 0 {
		o.message = "Select at least one tool."
		return nil
	}
	if o.first {
		if _, err := os.Stat(loader.MetaPath()); err == nil {
			o.message = "Tracker already exists. Reopen KeepKit."
			return nil
		}
	}
	next := slices.Clone(m.meta)
	for _, it := range items {
		entry := loader.ToolMeta{Name: it.Command, GitHub: it.Repo, Status: loader.StatusTrying, Added: loader.TodayDate()}
		if it.Manager != "" {
			entry.Install = &it.Ref
		}
		next = append(next, entry)
	}
	if err := loader.SaveMeta(next); err != nil {
		o.message = "Could not save meta.yaml. Retry."
		return nil
	}
	firstNew := len(m.tools)
	m.meta = next
	m.tools = loader.ToolsFromMeta(next)
	m.focus = focusTools
	m.helpMode = helpModeReadme
	m.search.SetValue("")
	m.metaSelected = m.indexOfMeta(items[0].Command)
	m.setToolsContent()
	m.briefViewport.GotoTop()
	m.briefViewport.SetContent(m.renderCard())
	m.setHelpContent()
	m.helpViewport.GotoTop()
	cmds := []tea.Cmd{m.leaveSetup()}
	if !o.first {
		cmds = append(cmds, m.autoFetchCmdsForSelected())
		for _, t := range m.tools[firstNew+1:] {
			cmds = append(cmds, m.fetchInstalledCmd(t))
			if t.GitHub != "" {
				cmds = append(cmds, fetchRemoteCmd(t))
			}
		}
	}
	msg := fmt.Sprintf("Added %d tools", len(items))
	if len(items) == 1 {
		msg = "Added " + items[0].Command
	}
	return tea.Batch(append(cmds, m.setStatus(msg))...)
}

func (m *Model) setupKey(msg tea.KeyMsg) tea.Cmd {
	o := m.setup
	key := msg.String()
	o.message = ""
	if key == "ctrl+c" || key == "q" && o.page != manualTool {
		o.cancel()
		return tea.Quit
	}
	if key == "esc" {
		switch o.page {
		case manualTool:
			m.trackInput.Blur()
			o.page = o.returnTo
			rows, _ := o.visible()
			o.row = max(0, min(o.row, len(rows)-1))
		case chooseSources:
			o.enabled = o.previous
			o.page = reviewTools
		case reviewTools:
			if !o.first {
				return m.leaveSetup()
			}
			o.page = quickStart
		default:
			return m.leaveSetup()
		}
		return nil
	}
	if o.page == manualTool {
		switch key {
		case "enter", "tab", "shift+tab":
			if o.loading {
				o.message = "Waiting for local inventory…"
				return nil
			}
			c, reason := o.manual(m.trackInput.Value())
			if key != "enter" {
				o.cycle(c, 1)
				return nil
			}
			if reason != "" || c.item.Command == "" {
				o.message = reason
				return nil
			}
			return m.importTools([]discovery.Item{c.item})
		case "ctrl+d":
			if !o.loading {
				for _, src := range o.sources {
					o.enabled[src.Manager] = src.Problem == ""
				}
				m.trackInput.Blur()
				o.review()
			}
			return nil
		}
		var cmd tea.Cmd
		m.trackInput, cmd = m.trackInput.Update(msg)
		return cmd
	}
	if key == "T" {
		m.openThemes()
		return nil
	}
	if key == "t" && o.page != chooseSources {
		o.returnTo, o.page = o.page, manualTool
		m.trackInput.SetValue("")
		m.trackInput.Focus()
		return textinput.Blink
	}
	if o.loading {
		return nil
	}
	rows, _ := o.visible()
	if o.page == quickStart || o.page == chooseSources {
		n := len(o.sources)
		switch key {
		case "j", "down":
			o.source = min(o.source+1, max(0, n-1))
		case "k", "up":
			o.source = max(0, o.source-1)
		case " ":
			if n > 0 {
				s := o.sources[o.source]
				if s.Problem == "" {
					o.enabled[s.Manager] = !o.enabled[s.Manager]
				}
			}
		case "a":
			all := true
			for _, s := range o.sources {
				if s.Problem == "" && !o.enabled[s.Manager] {
					all = false
				}
			}
			for _, s := range o.sources {
				o.enabled[s.Manager] = !all && s.Problem == ""
			}
		case "r", "enter":
			if o.page == chooseSources {
				o.page = reviewTools
				o.row = 0
				return nil
			}
			if key == "r" {
				o.review()
				return nil
			}
			var items []discovery.Item
			for _, c := range rows {
				items = append(items, c.item)
			}
			return m.importTools(items)
		}
		return nil
	}
	switch key {
	case "s":
		o.previous = maps.Clone(o.enabled)
		o.page = chooseSources
	case "j", "down":
		o.row++
	case "k", "up":
		o.row--
	case "pgdown":
		o.row += m.reviewHeight()
	case "pgup":
		o.row -= m.reviewHeight()
	case "g", "home":
		o.row = 0
	case "G", "end":
		o.row = len(rows) - 1
	case "d":
		o.dependencies = !o.dependencies
		if !o.dependencies {
			for _, c := range rows {
				if c.item.Dependency {
					delete(o.selected, c.item.Command)
				}
			}
		}
		rows, _ = o.visible()
	case "a", "c":
		all := true
		for _, c := range rows {
			if !o.selected[c.item.Command] {
				all = false
				break
			}
		}
		for _, c := range rows {
			o.selected[c.item.Command] = key == "a" && !all
		}
	case " ", "left", "right", "tab":
		if len(rows) > 0 {
			c := rows[o.row]
			if key == " " {
				o.selected[c.item.Command] = !o.selected[c.item.Command]
			} else {
				step := 1
				if key == "left" {
					step = -1
				}
				o.cycle(c, step)
				rows, _ = o.visible()
			}
		}
	case "enter":
		var items []discovery.Item
		for _, c := range rows {
			if o.selected[c.item.Command] {
				items = append(items, c.item)
			}
		}
		return m.importTools(items)
	}
	o.row = max(0, min(o.row, len(rows)-1))
	return nil
}

// A discovered executable may live under a directory containing spaces.
// The editable run prompt is a shell command, unlike the version probe.
func launchPath(path string) string {
	if runtime.GOOS == "windows" {
		return `"` + path + `"`
	}
	return "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
}
