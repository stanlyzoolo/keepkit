package model

import (
	"errors"
	"time"

	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/version"
)

type releaseIssue struct {
	limited, partial bool
	retryAt          time.Time
}

// A return to the same row can retry a failed request, but rapid cursor
// movement should not spend quota. Explicit refresh bypasses this delay.
const retryDelay = time.Minute

func (m *Model) rememberReleaseIssue(msg remoteMsg) {
	if msg.err == nil {
		delete(m.releaseIssues, msg.toolName)
		return
	}
	delete(m.remoteAnswered, msg.toolName)
	if m.releaseIssues == nil {
		m.releaseIssues = make(map[string]releaseIssue)
	}
	issue := releaseIssue{limited: errors.Is(msg.err, version.ErrRateLimited), partial: msg.partial, retryAt: time.Now().Add(retryDelay)}
	if issue.limited && msg.rate.Known && msg.rate.Remaining == 0 && msg.rate.Reset.After(issue.retryAt) {
		issue.retryAt = msg.rate.Reset
	}
	m.releaseIssues[msg.toolName] = issue
}

// Never expose request URLs or transport errors in the card.
func (issue releaseIssue) cardHint(hasCard bool) string {
	if !hasCard {
		if issue.limited {
			return "rate limited — press a"
		}
		return "GitHub failed · [r] retry"
	}
	label := "cached"
	if issue.partial {
		label = "partial"
	}
	if issue.limited {
		return label + " · [a] quota"
	}
	return label + " · [r] retry"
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
	issue, failed := m.releaseIssues[t.Name]
	switch {
	case t.GitHub == "" && v.Latest == "":
		return "no release source · set github in meta.yaml"
	case v.Latest == "" && loader.NormalizeRepo(t.GitHub) == "":
		return "invalid repository · check github in meta.yaml"
	case m.refreshingFor == t.Name:
		return "checking GitHub releases…"
	case issue.limited:
		return "GitHub rate limited · [a] check quota or token"
	case failed:
		return "GitHub check failed · [r] retry"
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
