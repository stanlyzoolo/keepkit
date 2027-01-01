package updater

import (
	"context"
	"debug/buildinfo"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"

	"github.com/stanlyzoolo/keepkit/internal/discovery"
	"github.com/stanlyzoolo/keepkit/internal/loader"
)

func TestImportedManagerDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX manager stubs")
	}
	for _, manager := range []string{"brew", "cargo", "go"} {
		t.Run(manager, func(t *testing.T) {
			bin, root := t.TempDir(), t.TempDir()
			t.Setenv("PATH", bin)
			write := func(path, data string) {
				t.Helper()
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			ref := discovery.Ref{Manager: manager, Root: root, Package: "ripgrep", Command: "rg"}
			var envKey, script string
			switch manager {
			case "brew":
				keg := filepath.Join(root, "ripgrep", "14.1.1")
				write(filepath.Join(keg, "INSTALL_RECEIPT.json"), `{"installed_on_request":true}`)
				write(filepath.Join(keg, "bin", "rg"), "")
				script = `[ "$*" = "--cellar" ] && echo "$KK_ROOT"`
			case "cargo":
				write(filepath.Join(root, ".crates2.json"), `{"installs":{"ripgrep 14.1.1 (registry+example)":{"bins":["rg"]}}}`)
				write(filepath.Join(root, "bin", "rg"), "")
				envKey = "CARGO_INSTALL_ROOT"
				t.Setenv(envKey, "")
				t.Setenv("CARGO_HOME", root)
				script = "exit 1"
			case "go":
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				bi, err := buildinfo.ReadFile(exe)
				if err != nil {
					t.Fatal(err)
				}
				ref.Package = bi.Path
				if err := os.Symlink(exe, filepath.Join(root, ref.Command)); err != nil {
					t.Fatal(err)
				}
				envKey = "GOBIN"
				script = `[ "$*" = "env -json GOBIN GOPATH" ] && printf '{"GOBIN":"%s"}' "$KK_ROOT"`
			}
			write(filepath.Join(bin, manager), "#!/bin/sh\n"+script+"\n")
			t.Setenv("KK_ROOT", root)
			plan, err := Detect(loader.Tool{Name: ref.Command, Install: &ref})
			if err != nil {
				t.Fatal(err)
			}
			cmd, err := plan.Command(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if cmd.Path != filepath.Join(bin, manager) {
				t.Fatalf("unexpected executable %s", cmd.Path)
			}
			if envKey != "" && !slices.Contains(cmd.Environ(), envKey+"="+root) {
				t.Fatalf("missing destination %s", envKey)
			}
			other := t.TempDir()
			t.Setenv("KK_ROOT", other)
			t.Setenv("CARGO_INSTALL_ROOT", other)
			if _, err := plan.Command(context.Background()); err == nil {
				t.Fatal("accepted a different installation directory")
			}
		})
	}
}

func TestExplicitUpdateOverridesMissingImport(t *testing.T) {
	tool := loader.Tool{Name: "rg", Install: &discovery.Ref{Manager: "cargo", Root: filepath.Join(t.TempDir(), "missing")}, UpdateCmd: "custom-update rg"}
	plan, err := Detect(tool)
	if err != nil || plan.Manager != "custom" || plan.target != nil {
		t.Fatalf("explicit update lost: %+v, %v", plan, err)
	}
}
