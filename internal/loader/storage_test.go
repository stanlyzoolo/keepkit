package loader

import (
	"errors"
	"os"
	"testing"
)

func TestTrackerPreviousCopy(t *testing.T) {
	useTempConfigDir(t)
	path := MetaPath()
	if err := SaveMeta([]ToolMeta{{Name: "rg"}}); err != nil {
		t.Fatal(err)
	}
	const first = "# original comment\n- name: rg\n  note: original\n"
	if err := os.WriteFile(path, []byte(first), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveMeta([]ToolMeta{{Name: "rg", Note: "changed"}}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path + ".previous")
	if err != nil || string(data) != first {
		t.Fatal("previous copy missing or changed", err)
	}
}

func TestTrackerPreservesMalformedFile(t *testing.T) {
	useTempConfigDir(t)
	if err := SaveMeta([]ToolMeta{{Name: "rg"}}); err != nil {
		t.Fatal(err)
	}
	const broken = "[{name: "
	if err := os.WriteFile(MetaPath(), []byte(broken), 0600); err != nil {
		t.Fatal(err)
	}
	if err := SaveMeta([]ToolMeta{{Name: "bat"}}); err == nil {
		t.Fatal("overwrote damaged tracker")
	}
}

func TestTrackerConflictingSessions(t *testing.T) {
	useTempConfigDir(t)
	_, a, err := OpenTracker()
	if err != nil {
		t.Fatal(err)
	}
	b := a
	if err := a.Save([]ToolMeta{{Name: "rg"}}); err != nil {
		t.Fatal(err)
	}
	if err := b.Save([]ToolMeta{{Name: "bat"}}); !errors.Is(err, ErrTrackerChanged) {
		t.Fatalf("concurrent creation: %v", err)
	}
	_, b, err = OpenTracker()
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Save([]ToolMeta{{Name: "rg", Note: "mine"}}); err != nil {
		t.Fatal(err)
	}
	if err := b.Save([]ToolMeta{{Name: "bat"}}); !errors.Is(err, ErrTrackerChanged) {
		t.Fatalf("concurrent edit: %v", err)
	}
	if err := os.Remove(MetaPath()); err != nil {
		t.Fatal(err)
	}
	if err := a.Save(nil); !errors.Is(err, ErrTrackerChanged) {
		t.Fatalf("deleted tracker recreated: %v", err)
	}
}

func TestTrackerLockAndBackupFailure(t *testing.T) {
	useTempConfigDir(t)
	if err := SaveMeta([]ToolMeta{{Name: "rg"}}); err != nil {
		t.Fatal(err)
	}
	lock, err := lockTracker(MetaPath())
	if err != nil {
		t.Fatal(err)
	}
	err = SaveMeta(nil)
	if closeErr := lock.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	if !errors.Is(err, ErrTrackerBusy) {
		t.Fatalf("writer bypassed lock: %v", err)
	}
	if err := os.Mkdir(MetaPath()+".previous", 0700); err != nil {
		t.Fatal(err)
	}
	if err := SaveMeta(nil); err == nil {
		t.Fatal("missing backup did not block write")
	}
	if got, err := LoadMeta(); err != nil || len(got) != 1 || got[0].Name != "rg" {
		t.Fatal(got, err)
	}
}
