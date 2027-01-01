package model

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stanlyzoolo/keepkit/internal/discovery"
	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/updater"
	"github.com/stanlyzoolo/keepkit/internal/version"
)

// Run only our fake manager, including on the failure paths. A marker file
// distinguishes refusing the update from noticing the wrong target afterward.
func npmFixture(t *testing.T) (loader.Tool, string, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("POSIX fixture")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "prefix A", "lib", "node_modules")
	pkg := filepath.Join(root, "typescript")
	if err := os.MkdirAll(pkg, 0755); err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(pkg, "package.json")
	npmManifest(t, manifest, "1.0.0")
	link := filepath.Join(dir, "prefix A", "bin", "tsc")
	if err := os.MkdirAll(filepath.Dir(link), 0755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(pkg, "cli.js")
	if err := os.WriteFile(target, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(dir, "runs")
	t.Setenv("PATH", dir)
	t.Setenv("KK_ROOT", root)
	t.Setenv("KK_RUNS", marker)
	script := `#!/bin/sh
case "$*" in
  'root -g') printf '%s\n' "$KK_ROOT" ;;
  'install -g typescript') echo "$KK_ROOT" >> "$KK_RUNS" ;;
  *) exit 17 ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "npm"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	ref := &discovery.Ref{Manager: "npm", Root: root, Package: "typescript", Command: "tsc"}
	return loader.Tool{Name: "tsc", Install: ref}, manifest, marker
}

func npmManifest(t *testing.T, path, v string) {
	t.Helper()
	data := fmt.Sprintf(`{"name":"typescript","version":%q,"bin":{"tsc":"cli.js"}}`, v)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestImportedUpdateRechecksTarget(t *testing.T) {
	for _, change := range []string{"unchanged", "symlink", "switched root", "missing root", "missing package", "missing command", "redirected command", "new version", "retargeted symlink"} {
		t.Run(change, func(t *testing.T) {
			tool, manifest, marker := npmFixture(t)
			root := tool.Install.Root
			prefix := filepath.Join(t.TempDir(), "alias")
			alias := filepath.Join(prefix, "lib", "node_modules")
			if err := os.Symlink(filepath.Dir(filepath.Dir(root)), prefix); err != nil {
				t.Fatal(err)
			}
			if change == "retargeted symlink" {
				tool.Install.Root = alias
				t.Setenv("KK_ROOT", alias)
			}
			plan, err := updater.Detect(tool)
			if err != nil {
				t.Fatal(err)
			}
			switch change {
			case "symlink":
				t.Setenv("KK_ROOT", alias)
			case "switched root":
				t.Setenv("KK_ROOT", t.TempDir())
			case "missing root":
				t.Setenv("KK_ROOT", "")
			case "missing package":
				if err := os.Remove(manifest); err != nil {
					t.Fatal(err)
				}
			case "missing command", "redirected command":
				link := filepath.Join(filepath.Dir(filepath.Dir(root)), "bin", "tsc")
				if err := os.Remove(link); err != nil {
					t.Fatal(err)
				}
				if change == "redirected command" {
					if err := os.Symlink(filepath.Join(os.Getenv("PATH"), "npm"), link); err != nil {
						t.Fatal(err)
					}
				}
			case "new version":
				npmManifest(t, manifest, "2.0.0")
			case "retargeted symlink":
				other, _, _ := npmFixture(t)
				// Keep the original marker while both paths point into a new installation.
				t.Setenv("KK_RUNS", marker)
				t.Setenv("KK_ROOT", alias)
				if err := os.Remove(prefix); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Dir(filepath.Dir(other.Install.Root)), prefix); err != nil {
					t.Fatal(err)
				}
			}
			done, ok := startUpdateCmd(plan, tool.Name)().(updateDoneMsg)
			if !ok {
				t.Fatal("expected command completion")
			}
			_, statErr := os.Stat(marker)
			if change == "unchanged" || change == "symlink" {
				if done.err != nil || statErr != nil {
					t.Fatal(done.err, statErr)
				}
			} else if done.err == nil || !os.IsNotExist(statErr) {
				t.Fatalf("stale plan ran: err=%v, marker=%v", done.err, statErr)
			}
		})
	}
}

func TestBatchRootChangedAfterReview(t *testing.T) {
	tool, _, marker := npmFixture(t)
	m := batchModel(tool.Name)
	m.tools[0] = tool
	stepBatch(&m, keyRunes("4"))
	check := stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	stepBatch(&m, check())
	if m.batch.phase != batchReview {
		t.Fatal(m.View())
	}
	t.Setenv("KK_ROOT", t.TempDir())
	cmds := stepBatch(&m, keyRunes("y"))().(tea.BatchMsg)
	stepBatch(&m, cmds[1]())
	if _, err := os.Stat(marker); !os.IsNotExist(err) || m.batch.phase != batchReport || m.batch.count(batchFailed) != 1 || !strings.Contains(m.batch.items[0].detail, "npm") {
		t.Fatalf("unreviewed target: %v, %+v", err, m.batch)
	}
}

func TestDelayedProbeCannotVerifyUpdate(t *testing.T) {
	for _, when := range []string{"before verification", "after verification"} {
		t.Run(when, func(t *testing.T) {
			tool, manifest, _ := npmFixture(t)
			m := batchModel(tool.Name)
			m.tools[0] = tool
			stale := m.fetchInstalledCmd(tool)()
			m.beginUpdate(tool.Name) // Simulate the manager's result on disk.
			npmManifest(t, manifest, "2.0.0")
			verify := stepBatch(&m, updateDoneMsg{tool: tool.Name})().(tea.BatchMsg)
			if when == "before verification" {
				stepBatch(&m, stale)
				if m.updateOutcome.verified {
					t.Error("a pre-update refresh verified the update")
				}
			}
			stepBatch(&m, verify[1]())
			if when == "after verification" {
				stepBatch(&m, stale)
			}
			if m.updateOutcome.now != "2.0.0" || m.versions[tool.Name].Installed != "2.0.0" || m.hasUpdate(tool.Name) {
				t.Fatalf("stale refresh overwrote verification: %+v %+v", m.updateOutcome, m.versions)
			}
		})
	}
}

func TestUpdateChecksBeforeConfirmation(t *testing.T) {
	for _, tt := range []struct{ change, want string }{
		{"manager missing", "npm missing from PATH"},
		{"other prefix", "npm root -g"},
		{"failed query", "npm root -g"},
		{"package missing", "saved installation"},
		{"stale version", "version changed"},
		{"ready", ""},
	} {
		t.Run(tt.change, func(t *testing.T) {
			tool, manifest, marker := npmFixture(t)
			m := batchModel(tool.Name)
			m.tools[0] = tool
			m.focus = focusBrief
			check := stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
			switch tt.change {
			case "manager missing":
				t.Setenv("PATH", t.TempDir())
			case "other prefix":
				t.Setenv("KK_ROOT", t.TempDir())
			case "failed query":
				t.Setenv("KK_ROOT", "private manager output")
			case "package missing":
				if err := os.Remove(manifest); err != nil {
					t.Fatal(err)
				}
			case "stale version":
				npmManifest(t, manifest, "2.0.0")
			}
			stepBatch(&m, check())
			if tt.want == "" {
				if m.mode != modeConfirmUpdate {
					t.Fatal(m.statusMsg)
				}
			} else if m.mode != modeNormal || !strings.Contains(m.statusMsg, tt.want) || strings.Contains(m.statusMsg, "private manager output") || strings.Contains(m.statusMsg, "update_cmd") {
				t.Fatalf("want %q before confirmation, mode=%d status=%q", tt.want, m.mode, m.statusMsg)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("update ran without confirmation")
			}
		})
	}
}

func TestQueueRetryAfterPrefixRestored(t *testing.T) {
	tool, _, marker := npmFixture(t)
	m := batchModel(tool.Name)
	m.tools[0] = tool
	t.Setenv("KK_ROOT", t.TempDir())
	stepBatch(&m, keyRunes("4"))
	check := stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	stepBatch(&m, check())
	if m.batch.phase != batchReport || m.batch.count(batchFailed) != 1 || !strings.Contains(stripANSI(m.View()), "npm root -g") {
		t.Fatal(stripANSI(m.View()))
	}
	t.Setenv("KK_ROOT", tool.Install.Root)
	retry := stepBatch(&m, keyRunes("r"))
	stepBatch(&m, retry())
	if m.batch.phase != batchReview || !strings.Contains(stripANSI(m.View()), "npm install -g typescript") {
		t.Fatal(stripANSI(m.View()))
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("retry bypassed confirmation")
	}
}

func TestQueueDetectsVersionChangeDuringReviewCheck(t *testing.T) {
	tool, manifest, marker := npmFixture(t)
	m := batchModel(tool.Name)
	m.tools[0] = tool
	stepBatch(&m, keyRunes("4"))
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	msg := planFor(m, nil)
	// Another process upgraded the package between the local probe and detection.
	npmManifest(t, manifest, "2.0.0")
	msg.plan, msg.err = updater.Prepare(tool)
	if msg.err != nil {
		t.Fatal(msg.err)
	}
	stepBatch(&m, msg)
	if m.batch.count(batchFailed) != 1 || !strings.Contains(m.batch.items[0].detail, "version changed") {
		t.Fatalf("%+v", m.batch.items)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("preparation launched an update")
	}
}

func TestReimportUsesSelectedInstallation(t *testing.T) {
	t.Cleanup(loader.SetConfigDirForTesting(t.TempDir()))
	tool, _, _ := npmFixture(t)
	item, ok := tool.Install.Current()
	if !ok {
		t.Fatal("missing fixture")
	}
	m := New([]loader.ToolMeta{{Name: "tsc", GitHub: "old/tsc"}})
	stepBatch(&m, tea.WindowSizeMsg{Width: 120, Height: 24})
	old := installedMsg{toolName: "tsc", installed: "9.0.0", present: true}
	stepBatch(&m, old)
	stepBatch(&m, remoteMsg{toolName: "tsc", latest: "v10.0.0", conclusive: true})
	m.lastRun["tsc"] = "/old/bin/tsc --help"
	t.Setenv("HOME", t.TempDir())
	t.Cleanup(version.SetConfigDirForTesting(t.TempDir()))
	seedReadmeCache(t, "old/tsc", "# Old command")
	initial := m.Init()().(tea.BatchMsg)
	late := initial[len(initial)-1]()
	setupKeys(&m, "u", "enter", "d")
	stepBatch(&m, inventoryMsg{m.setup, []discovery.Source{{Manager: "npm", Items: []discovery.Item{item}}}})
	setupKeys(&m, "enter")
	if m.mode != modeNormal || len(m.tools) != 1 || m.tools[0].Install == nil {
		t.Fatal(m.View())
	}
	if strings.Contains(stripANSI(m.View()), "9.0.0") || m.hasUpdate("tsc") {
		t.Error("old version survived reimport")
	}
	stepBatch(&m, m.fetchInstalledCmd(m.tools[0])())
	stepBatch(&m, late)
	if content, _ := m.readmeContent("tsc"); strings.Contains(content, "Old command") {
		t.Error("old README survived reimport")
	}
	stepBatch(&m, old) // A direct refresh may finish after the new probe.
	if got := m.versions["tsc"].Installed; got != "1.0.0" {
		t.Errorf("reimported version = %q", got)
	}
	setupKeys(&m, "enter")
	if got := m.runInput.Value(); got != launchPath(item.Path) {
		t.Errorf("run prompt = %q", got)
	}
}

func TestNpmCommandOwnership(t *testing.T) {
	tool, _, _ := npmFixture(t)
	meta := loader.ToolMeta{Name: tool.Name, Install: tool.Install}
	m := New([]loader.ToolMeta{meta})
	stepBatch(&m, tea.WindowSizeMsg{Width: 120, Height: 24})
	setupKeys(&m, "enter")
	if m.mode != modeRunInput {
		t.Fatal("matching command blocked")
	}
	link := filepath.Join(filepath.Dir(filepath.Dir(tool.Install.Root)), "bin", "tsc")
	other := filepath.Join(tool.Install.Root, "other")
	if err := os.Mkdir(other, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(other, "package.json"), []byte(`{"name":"other","version":"2.0.0","bin":{"tsc":"cli.js"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(other, "cli.js")
	if err := os.WriteFile(target, []byte("#!/bin/sh\necho wrong\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := updater.Prepare(tool); err == nil {
		t.Error("review accepted another package's command")
	}
	if msg := helpForTool(meta, helpModeHelp)().(helpOutputMsg); msg.err == nil {
		t.Error("help ran another package's command")
	}
	setupKeys(&m, "enter")
	if !strings.Contains(m.statusMsg, "No executable") || m.lastRun[tool.Name] != "" {
		t.Fatal("redirected launch was accepted")
	}
	m.lastRun[tool.Name] = launchPath(link)
	setupKeys(&m, "enter")
	if m.mode == modeRunInput {
		t.Fatal("cached run command bypassed ownership check")
	}
}

func TestNpmFallbackRechecksCommand(t *testing.T) {
	tool, _, _ := npmFixture(t)
	m := New([]loader.ToolMeta{{Name: tool.Name, Install: tool.Install}})
	stepBatch(&m, tea.WindowSizeMsg{Width: 120, Height: 24})
	setupKeys(&m, "enter")
	command := m.runInput.Value()
	stepBatch(&m, launchDoneMsg{toolName: tool.Name, command: command, err: os.ErrNotExist})
	if m.pendingLaunchName != tool.Name {
		t.Fatal("expected a deferred launch")
	}
	item, ok := tool.Install.Current()
	if !ok {
		t.Fatal("missing fixture")
	}
	if err := os.Remove(item.Path); err != nil {
		t.Fatal(err)
	}
	setupKeys(&m, "esc")
	if !strings.Contains(m.statusMsg, "No executable") || m.pendingLaunchName != "" {
		t.Fatal("missing command accepted for fallback")
	}
}
