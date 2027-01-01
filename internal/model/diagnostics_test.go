package model

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/stanlyzoolo/keepkit/internal/discovery"
	"github.com/stanlyzoolo/keepkit/internal/version"
)

func TestBriefExplainsBlockedUpdates(t *testing.T) {
	for _, tt := range []struct {
		reason string
		want   string
	}{
		{"pending", "detecting"},
		{"absent", "PATH"},
		{"import missing", "saved installation"},
		{"no version", "version unknown"},
		{"unlinked", "github"},
		{"invalid repo", "repository"},
		{"rate limit", "[a]"},
		{"failed", "[r]"},
		{"no releases", "no release"},
		{"unsupported tag", "compare"},
		{"unsupported install", "compare"},
		{"current", "no update available"},
	} {
		t.Run(tt.reason, func(t *testing.T) {
			m := newUpdateTestModel()
			vi := VersionInfo{InstalledKnown: true, InstalledPresent: true, Installed: "1.2.3"}
			switch tt.reason {
			case "pending":
				vi = VersionInfo{}
			case "absent", "import missing":
				vi = VersionInfo{InstalledKnown: true}
				if tt.reason == "import missing" {
					m.tools[0].Install = &discovery.Ref{Manager: "npm"}
				}
			case "no version":
				vi.Installed = ""
			case "unlinked":
				m.tools[0].GitHub = ""
			case "invalid repo":
				m.tools[0].GitHub = "gitlab.com/tools/test"
			case "unsupported tag":
				vi.Latest = "nightly"
			case "unsupported install":
				vi.Installed = "nightly"
				vi.Latest = "v2.0.0"
			case "current":
				vi.Latest = "v1.2.3"
			}
			m.versions["rg"] = vi
			switch tt.reason {
			case "rate limit":
				stepBatch(&m, remoteMsg{toolName: "rg", err: version.ErrRateLimited})
			case "failed":
				stepBatch(&m, remoteMsg{toolName: "rg", err: errors.New("private output")})
			case "no releases":
				stepBatch(&m, remoteMsg{toolName: "rg", conclusive: true})
			}
			stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
			if m.mode != modeNormal || !strings.Contains(m.statusMsg, tt.want) || strings.Contains(m.statusMsg, "private output") || !strings.Contains(stripANSI(m.View()), tt.want) {
				t.Fatalf("want %q, got %q", tt.want, m.statusMsg)
			}
		})
	}
}

func TestRefreshClearsUpdateDiagnostic(t *testing.T) {
	m := newUpdateTestModel()
	stepBatch(&m, remoteMsg{toolName: "rg", err: version.ErrRateLimited})
	stepBatch(&m, remoteMsg{toolName: "rg", conclusive: true})
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	if !strings.Contains(m.statusMsg, "no release") {
		t.Fatal(m.statusMsg)
	}
	stepBatch(&m, remoteMsg{toolName: "rg", latest: "v2.0.0", conclusive: true})
	if m.startToolUpdate() == nil || !m.hasUpdate("rg") {
		t.Fatal("valid release blocked")
	}
}

func TestQueueRejectsUnsupportedVersion(t *testing.T) {
	m := batchModel("rg")
	stepBatch(&m, keyRunes("4"))
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	msg := planFor(m, nil)
	msg.installed = "nightly"
	stepBatch(&m, msg)
	if m.batch.count(batchFailed) != 1 || !strings.Contains(m.batch.items[0].detail, "compare") {
		t.Fatalf("%+v", m.batch.items)
	}
	if stepBatch(&m, keyRunes("r")) == nil || m.batch.phase != batchChecking {
		t.Fatal("cannot retry failed comparison")
	}
	retry := planFor(m, nil)
	retry.installed = "1.0.0"
	stepBatch(&m, retry)
	if m.batch.phase != batchReview {
		t.Fatal("could not review corrected version")
	}
}

func TestQueueReportsDowngrade(t *testing.T) {
	m := batchModel("rg")
	stepBatch(&m, keyRunes("4"))
	stepBatch(&m, tea.KeyMsg{Type: tea.KeyEnter})
	stepBatch(&m, planFor(m, nil))
	stepBatch(&m, keyRunes("y"))
	stepBatch(&m, updateDoneMsg{tool: "rg"})
	stepBatch(&m, batchVerifiedMsg{m.batch.generation, installedMsg{toolName: "rg", installed: "0.9.0", present: true}})
	if m.batch.count(batchFailed) != 1 || !strings.Contains(stripANSI(m.View()), "downgraded") {
		t.Fatal(m.View())
	}
}

func TestVerificationStatusMatchesLog(t *testing.T) {
	for _, tt := range []struct{ version, want string }{
		{"2.0.0", "v1.0.0 → v2.0.0"},
		{"1.0.0", "still v1.0.0"},
		{"0.9.0", "downgraded"},
		{"nightly", "cannot verify"},
		{"", "version unknown"},
	} {
		t.Run(tt.want, func(t *testing.T) {
			m := updateDoneModel(t)
			stepBatch(&m, updateDoneMsg{tool: "rg"})
			if !strings.Contains(m.statusMsg, "verifying") {
				t.Fatalf("before verification: %q", m.statusMsg)
			}
			seq := m.statusSeq
			stepBatch(&m, installedMsg{toolName: "rg", installed: tt.version, present: true})
			stepBatch(&m, statusExpiredMsg{seq: seq})
			if !strings.Contains(m.statusMsg, tt.want) || !strings.Contains(stripANSI(m.updateOutcomeBlock()), tt.want) {
				t.Fatalf("status %q, log %q", m.statusMsg, m.updateOutcomeBlock())
			}
		})
	}
}

func TestLateVerificationDoesNotReclaimHelpbar(t *testing.T) {
	for _, action := range []string{"keypress", "expiry", "new message"} {
		t.Run(action, func(t *testing.T) {
			m := updateDoneModel(t)
			stepBatch(&m, updateDoneMsg{tool: "rg"})
			switch action {
			case "keypress":
				stepBatch(&m, keyRunes("2"))
			case "expiry":
				stepBatch(&m, statusExpiredMsg{seq: m.statusSeq})
			case "new message":
				m.setStatus("another action")
			}
			prior := m.statusMsg
			stepBatch(&m, installedMsg{toolName: "rg", installed: "2.0.0", present: true})
			if m.statusMsg != prior || !m.updateOutcome.verified {
				t.Fatalf("status %q → %q, outcome %+v", prior, m.statusMsg, m.updateOutcome)
			}
		})
	}
}

func TestCompactUpdateDiagnostic(t *testing.T) {
	m := newUpdateTestModel()
	stepBatch(&m, tea.WindowSizeMsg{Width: 64, Height: 24})
	stepBatch(&m, updateDetectedMsg{tool: "rg", err: errors.New("install path changed · check go env GOBIN GOPATH")})
	bar := stripANSI(m.renderStatusBar())
	if !strings.Contains(bar, "go env GOBIN GOPATH") || strings.Count(bar, "\n") != helpbarHeight-1 {
		t.Fatalf("unexpected helpbar %q", bar)
	}
}
