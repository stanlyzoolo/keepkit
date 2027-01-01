package model

import (
	"errors"

	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/version"
)

// Only show fixed text in the status bar. Network errors can include URLs
// and other request details. A later successful pass clears the hint.
func (m *Model) rememberReleaseIssue(msg remoteMsg) {
	if msg.err == nil {
		delete(m.releaseIssues, msg.toolName)
		return
	}
	if m.releaseIssues == nil {
		m.releaseIssues = make(map[string]string)
	}
	hint := "GitHub check failed · [r] retry"
	if errors.Is(msg.err, version.ErrRateLimited) {
		hint = "GitHub rate limited · [a] check quota or token"
	}
	m.releaseIssues[msg.toolName] = hint
}

func localVersionIssue(t loader.Tool, installed string, present bool) string {
	switch {
	case installed == "" && !present && t.Install != nil:
		return "saved installation unavailable · restore it and press [r]"
	case installed == "" && !present:
		return "command missing · check PATH and press [r]"
	case installed == "" && t.Install != nil:
		return "version unknown · check package metadata and press [r]"
	case installed == "":
		return "version unknown · check --version or -V"
	case !version.Comparable(installed):
		return "cannot compare installed version · check package metadata"
	default:
		return ""
	}
}

// Called when enter in Brief cannot start an update. A missing version
// and a completed comparison with no newer release need different advice.
func (m Model) updateHint(t loader.Tool) string {
	v := m.versions[t.Name]
	if !v.InstalledKnown && v.Installed == "" {
		return "detecting installed version…"
	}
	if hint := localVersionIssue(t, v.Installed, v.InstalledPresent); hint != "" {
		return hint
	}
	switch {
	case t.GitHub == "" && v.Latest == "":
		return "no release source · set github in meta.yaml"
	case v.Latest == "" && loader.NormalizeRepo(t.GitHub) == "":
		return "invalid repository · check github in meta.yaml"
	case m.refreshingFor == t.Name:
		return "checking GitHub releases…"
	case m.releaseIssues[t.Name] != "":
		return m.releaseIssues[t.Name]
	case v.Latest == "" && m.remoteAnswered[t.Name]:
		return "no release or tag found · [r] check again"
	case v.Latest == "":
		return "release not confirmed · [r] retry"
	case !version.Comparable(v.Latest):
		return "cannot compare release tag · [o] view releases"
	default:
		return "no update available for " + t.Name
	}
}
