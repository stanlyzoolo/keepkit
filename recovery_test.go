package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stanlyzoolo/keepkit/internal/loader"
)

func TestTrackerRecoveryPrompt(t *testing.T) {
	t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
	if err := loader.SaveMeta([]loader.ToolMeta{{Name: "rg", Note: "previous"}}); err != nil {
		t.Fatal(err)
	}
	if err := loader.SaveMeta([]loader.ToolMeta{{Name: "rg", Note: "later"}}); err != nil {
		t.Fatal(err)
	}
	path := loader.MetaPath()
	const damaged = "[{bad: "
	if err := os.WriteFile(path, []byte(damaged), 0600); err != nil {
		t.Fatal(err)
	}
	var out strings.Builder
	for _, answer := range []string{"", "y", "\n", "n\n", "other\n"} {
		out.Reset()
		if _, _, err := promptTrackerRecovery(strings.NewReader(answer), &out); !errors.Is(err, loader.ErrTrackerInvalid) || !strings.Contains(out.String(), "[y/N]") {
			t.Fatalf("answer %q: %v, %s", answer, err, out.String())
		}
		data, err := os.ReadFile(path)
		if err != nil || string(data) != damaged {
			t.Fatal("replaced without confirmation")
		}
	}
	meta, tracker, err := promptTrackerRecovery(strings.NewReader("Y\n"), &out)
	if err != nil || len(meta) != 1 || meta[0].Note != "previous" {
		t.Fatal(meta, err)
	}
	files, err := filepath.Glob(path + ".damaged-*")
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	if data, err := os.ReadFile(files[0]); err != nil || string(data) != damaged {
		t.Fatal("damaged file was lost")
	}
	meta[0].Note = "after recovery"
	if err := tracker.Save(meta); err != nil {
		t.Fatal(err)
	}
}
