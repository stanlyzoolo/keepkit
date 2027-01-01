package model

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/stanlyzoolo/keepkit/internal/version"
)

func TestOfflineCardRecovers(t *testing.T) {
	m := newUpdateTestModel()
	tool := m.tools[0]
	m.helpMode = helpModeHelp
	m.helpCache["rg"] = [2]string{"help"}
	m.changelogData["rg"] = changelogMsg{body: "notes"}
	stepBatch(&m, remoteMsg{toolName: "rg", latest: "v2", card: version.RepoCard{About: "known tool", Latest: "v2", RepoStatus: "active"}, conclusive: true})
	stepBatch(&m, remoteMsg{toolName: "rg", err: errors.New("private endpoint")})
	card := stripANSI(m.briefViewport.View())
	if !strings.Contains(card, "cached") || !strings.Contains(card, "known tool") || strings.Contains(card, "private endpoint") {
		t.Fatal(card)
	}
	if !m.needsRemote(tool) || m.remoteAnswered["rg"] {
		t.Fatal("failed refresh permanently settled the tool")
	}
	if m.autoFetchCmdsForSelected() != nil {
		t.Fatal("cursor movement immediately retried GitHub")
	}
	if m.refreshSelectedCmd(tool) == nil {
		t.Fatal("manual refresh unavailable during cooldown")
	}
	stepBatch(&m, remoteMsg{toolName: "rg", latest: "v3", card: version.RepoCard{About: "recovered", Latest: "v3"}, conclusive: true})
	card = stripANSI(m.briefViewport.View())
	if strings.Contains(card, "cached") || !strings.Contains(card, "recovered") || m.needsRemote(tool) || m.versions["rg"].Latest != "v3" {
		t.Fatal(card)
	}
}

func TestIncompleteCardKeepsKnownFields(t *testing.T) {
	m := newUpdateTestModel()
	stepBatch(&m, remoteMsg{toolName: "rg", latest: "v2", repoStatus: "active", card: version.RepoCard{About: "known tool", Latest: "v2", RepoStatus: "active", Stars: 29}, conclusive: true})
	stepBatch(&m, remoteMsg{toolName: "rg", partial: true, latest: "v3", card: version.RepoCard{Latest: "v3"}, err: errors.New("repo unavailable")})
	if c := m.repoCards["rg"]; c.Latest != "v3" || c.About != "known tool" || c.Stars != 29 {
		t.Fatalf("metadata lost: %+v", c)
	}
	stepBatch(&m, remoteMsg{toolName: "rg", partial: true, repoStatus: "archived", card: version.RepoCard{RepoStatus: "archived", Stars: 35}, err: errors.New("release unavailable")})
	if c := m.repoCards["rg"]; c.Latest != "v3" || m.versions["rg"].Latest != "v3" || c.About != "" || c.Stars != 35 {
		t.Fatalf("release lost or obsolete description retained: %+v", c)
	}
}

func TestOfflineColdCardExplainsFailure(t *testing.T) {
	m := newUpdateTestModel()
	stepBatch(&m, remoteMsg{toolName: "rg", err: errors.New("private endpoint")})
	if card := stripANSI(m.briefViewport.View()); !strings.Contains(card, "[r] retry") || strings.Contains(card, "cached") || strings.Contains(card, "private endpoint") {
		t.Fatal(card)
	}
}

func TestRecoverableCardRetryWindow(t *testing.T) {
	m := newUpdateTestModel()
	reset := time.Now().Add(20 * time.Minute)
	msg := remoteMsg{toolName: "rg", partial: true, latest: "v2", card: version.RepoCard{Latest: "v2"}, err: version.ErrRateLimited, rate: version.RateLimit{Known: true, Remaining: 0, Reset: reset}}
	stepBatch(&m, msg)
	if card := stripANSI(m.briefViewport.View()); !strings.Contains(card, "partial · [a] quota") {
		t.Fatal(card)
	}
	if m.allowRemoteRetry("rg", reset.Add(-time.Second)) || !m.allowRemoteRetry("rg", reset) || m.allowRemoteRetry("rg", reset.Add(time.Second)) {
		t.Fatal("retry must wait for quota and suppress duplicate requests")
	}
}
