package model

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stanlyzoolo/keepkit/internal/loader"
)

func TestTrackerSessions(t *testing.T) {
	t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
	if err := loader.SaveMeta([]loader.ToolMeta{{Name: "rg", Status: loader.StatusTrying}}); err != nil {
		t.Fatal(err)
	}
	open := func() Model {
		meta, tracker, err := loader.OpenTracker()
		if err != nil {
			t.Fatal(err)
		}
		m := New(meta).WithTracker(tracker)
		stepBatch(&m, tea.WindowSizeMsg{Width: 100, Height: 30})
		m.focus = focusBrief
		return m
	}
	a, b := open(), open()
	stepBatch(&a, keyRunes("s"))
	b.mode = modeEditNote
	b.noteInput.SetValue("draft")
	stepBatch(&b, tea.KeyMsg{Type: tea.KeyEnter})
	got, err := loader.LoadMeta()
	if err != nil || len(got) != 1 || got[0].Status != loader.StatusInactive || got[0].Note != "" {
		t.Fatalf("second session overwrote first edit: %+v (err %v)", got, err)
	}
	if b.mode != modeEditNote || b.noteInput.Value() != "draft" || b.meta[0].Note != "" || !strings.Contains(stripANSI(b.View()), "changed") {
		t.Fatal("missing visible conflict warning")
	}
}

func TestTrackerFailedSave(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keepkit"), []byte("blocked"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(loader.SetConfigDirForTesting(dir))
	m := New([]loader.ToolMeta{{Name: "rg", Status: loader.StatusTrying}})
	stepBatch(&m, tea.WindowSizeMsg{Width: 100, Height: 30})
	m.focus = focusBrief
	stepBatch(&m, keyRunes("s"))
	if m.meta[0].Status != loader.StatusTrying || !strings.Contains(stripANSI(m.View()), "not saved") {
		t.Fatalf("failed save changed status to %q, diagnostic %q", m.meta[0].Status, m.statusMsg)
	}
}

func TestTrackerDraftSurvivesFailedSave(t *testing.T) {
	for _, mode := range []inputMode{modeEditNote, modeEditTags, modeTrack, modeRename, modeConfirmUntrack} {
		t.Run(fmt.Sprint(mode), func(t *testing.T) {
			t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
			initial := []loader.ToolMeta{{Name: "one"}, {Name: "two"}}
			if err := loader.SaveMeta(initial); err != nil {
				t.Fatal(err)
			}
			meta, tracker, err := loader.OpenTracker()
			if err != nil {
				t.Fatal(err)
			}
			m := New(meta).WithTracker(tracker)
			stepBatch(&m, tea.WindowSizeMsg{Width: 100, Height: 30})
			m.mode = mode
			m.noteInput.SetValue("draft")
			m.tagsInput.SetValue("draft")
			m.trackInput.SetValue("third")
			m.nameInput.SetValue("new")
			m.untrackTarget = "one"
			path := loader.MetaPath() + ".previous"
			if err := os.Mkdir(path, 0700); err != nil {
				t.Fatal(err)
			}
			stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
			if m.mode != mode || m.saveProblem == "" || !reflect.DeepEqual(m.meta, initial) || len(m.tools) != 2 || m.tools[0].Name != "one" {
				t.Fatalf("failed save changed the collection or closed editor: %+v", m.meta)
			}
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
			saved, err := loader.LoadMeta()
			if err != nil || m.saveProblem != "" || m.mode != modeNormal || reflect.DeepEqual(saved, initial) || !reflect.DeepEqual(m.meta, saved) {
				t.Fatalf("retry failed: %+v, %v", saved, err)
			}
		})
	}
}
