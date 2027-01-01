package version

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	"github.com/stanlyzoolo/keepkit/internal/configdir"
	"github.com/stanlyzoolo/keepkit/internal/loader"
	"github.com/stanlyzoolo/keepkit/internal/logx"
)

const cacheTTL = 24 * time.Hour

// ghClient is the shared HTTP client for all GitHub API calls.
var ghClient = &http.Client{Timeout: 5 * time.Second}

// RateLimit is a snapshot of the GitHub REST API rate-limit state. Limit is 60
// for unauthenticated requests and 5000 with a token. Known reports whether any
// successful observation has been made yet.
type RateLimit struct {
	Limit     int
	Remaining int
	Reset     time.Time
	Known     bool
}

// rate state, guarded by rlMu.
var (
	rlMu sync.RWMutex
	rl   RateLimit
)

// Rate returns the current rate-limit snapshot.
func Rate() RateLimit {
	rlMu.RLock()
	defer rlMu.RUnlock()
	return rl
}

// updateRateFromHeaders parses the X-RateLimit-* response headers and folds
// them into the shared rl snapshot via mergeRateObservation. Missing or
// malformed headers are ignored (the previous snapshot is left untouched).
func updateRateFromHeaders(h http.Header) {
	limitStr := h.Get("X-RateLimit-Limit")
	remainingStr := h.Get("X-RateLimit-Remaining")
	resetStr := h.Get("X-RateLimit-Reset")
	if limitStr == "" && remainingStr == "" && resetStr == "" {
		return
	}
	limit, errL := strconv.Atoi(limitStr)
	remaining, errR := strconv.Atoi(remainingStr)
	resetUnix, errT := strconv.ParseInt(resetStr, 10, 64)
	if errL != nil || errR != nil || errT != nil {
		return
	}
	mergeRateObservation(RateLimit{
		Limit:     limit,
		Remaining: remaining,
		Reset:     time.Unix(resetUnix, 0),
		Known:     true,
	})
}

// mergeRateObservation folds a new rate snapshot into the shared rl under the
// shouldReplaceRate precedence rule and returns the resulting snapshot. Every
// write to rl must go through here so no observation source can clobber a more
// informed one.
func mergeRateObservation(snap RateLimit) RateLimit {
	rlMu.Lock()
	defer rlMu.Unlock()
	if shouldReplaceRate(rl, snap, time.Now()) {
		rl = snap
	}
	return rl
}

// shouldReplaceRate decides whether an incoming rate observation may replace
// the current one. GET /rate_limit is unreliable: with a token it can report a
// pristine counter (used=0, sliding reset) while the per-request X-RateLimit-*
// headers count real usage — observed live against api.github.com. So the rule
// is "more informed wins": accept a snapshot that reports the same or more
// usage (lower/equal Remaining), a different Limit (the auth context changed,
// e.g. a token was added or removed), or anything once the current window has
// expired (a reset counter is then legitimate). A same-window snapshot claiming
// FEWER used requests than already observed is the /rate_limit staleness lie
// and is dropped. Out-of-order concurrent header updates get the same
// treatment for free: the most-used observation sticks.
func shouldReplaceRate(cur, snap RateLimit, now time.Time) bool {
	if !snap.Known {
		return false
	}
	if !cur.Known {
		return true
	}
	if snap.Limit != cur.Limit {
		return true
	}
	if snap.Remaining <= cur.Remaining {
		return true
	}
	return !now.Before(cur.Reset)
}

// doGH performs a GitHub API request with the shared client. It sets the Accept
// header and, when a token resolves, an Authorization header, then accounts for
// the rate-limit headers on the response. This is the single auth + accounting
// point for all GitHub calls; callers keep their own status-code handling.
//
// Accept is only defaulted when the caller set none, so a fetcher that needs a
// different media type (fetchReadme asks for raw markdown) can pre-set it and
// still ride the shared auth + rate-accounting path instead of a second HTTP
// code path.
//
// A 401 to a request that carried a token is answered by retrying the same
// request once without it. An expired token is strictly worse than no token —
// unauthenticated the very same URLs answer 200 at 60 requests/hour, while
// authenticated with a dead credential every single one is rejected — so a
// blackout degrades into a working, if smaller, session instead. The retry lives
// here because this is the only place that decides to send a token at all; a
// startup pre-check cannot help, since Init fires the rate seed and every repo
// pass in one batch and no check would land before the passes it was meant to
// warn. Cost: with the passes running in parallel a few requests pay their own
// retry before the mark lands — bounded by the tool count, and those requests
// would have failed outright anyway.
func doGH(req *http.Request) (*http.Response, error) {
	return doGHWithToken(req, resolveToken())
}

func doGHWithToken(req *http.Request, token string) (*http.Response, error) {
	if req.Header.Get("Accept") == "" {
		req.Header.Set("Accept", "application/vnd.github.v3+json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := ghClient.Do(req)
	if err != nil {
		logx.Errorf("version.doGH: %s %s: %v", req.Method, req.URL.Path, err)
		return nil, err
	}
	updateRateFromHeaders(resp.Header)
	if token == "" || resp.StatusCode != http.StatusUnauthorized {
		return resp, nil
	}

	// Bad credentials. Drain and close before reusing the connection, then retry
	// the same request without the header. All GitHub calls here are bodiless
	// GETs, so the clone carries everything that matters.
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()

	retry := req.Clone(req.Context())
	retry.Header.Del("Authorization")
	retryResp, retryErr := ghClient.Do(retry)

	// Mark the token only once the retry has answered, because a 401 is evidence
	// about the *credential* only when dropping it changes the answer. A host
	// that 401s an anonymous request too — a proxy, an enterprise instance — is
	// refusing the resource, and marking the token there would strip
	// Authorization for the rest of the session and put "rejected (HTTP 401)"
	// beside a credential that is fine. A transport failure on the retry teaches
	// nothing new, so the first response's 401 stands as the evidence.
	if retryErr != nil || retryResp.StatusCode != http.StatusUnauthorized {
		rejectToken(token)
	}
	if retryErr != nil {
		logx.Errorf("version.doGH: %s %s (unauthenticated retry): %v", retry.Method, retry.URL.Path, retryErr)
		return nil, retryErr
	}
	// The retry's headers are the honest ones: they carry the anonymous 60/h
	// window, which is what the gauge must show from here on.
	updateRateFromHeaders(retryResp.Header)
	return retryResp, nil
}

// ErrRateLimited signals that a GitHub request was rejected because the API
// rate limit is exhausted (403/429 with X-RateLimit-Remaining == 0). Callers
// use errors.Is to degrade gracefully instead of showing a raw HTTP error.
var ErrRateLimited = errors.New("github api rate limit exceeded")

// ErrTokenInvalid signals that GitHub rejected the credentials a request
// carried (HTTP 401). Two producers: FetchRateWithToken, which validates a
// candidate token before persistence, and classifyStatus, which names the code
// wherever it surfaces.
//
// On the shared request path it is a classification rather than a hot path:
// doGH consumes a 401 that a token earned, retries the request anonymously and
// returns that response instead (see doGH), and GitHub does not answer 401 to a
// request carrying no credentials at all. What is left for classifyStatus to
// name is the defensive case — a proxy or an enterprise host that 401s an
// anonymous request — plus the log line either way.
var ErrTokenInvalid = errors.New("github token invalid")

// errNoReleases signals that a repo's /releases/latest returned 404 — the repo
// simply has no releases. This is a conclusive answer (not a transient outage),
// so it must not block a cache entry from being marked fresh; otherwise a repo
// without releases would re-fetch all three endpoints on every start.
var errNoReleases = errors.New("no releases found")

// ErrNoReadme signals that a repo's /readme returned 404 — the repository has
// no README file at all. Like errNoReleases this is a conclusive answer, so the
// UI shows a tool-named placeholder instead of an error, and the model caches
// the negative for the session rather than refetching on every selection move.
var ErrNoReadme = errors.New("no readme found")

// readmeMaxBytes caps a fetched README. Well past any real tool's docs, but it
// keeps a pathological repository from bloating cache.json and from stalling the
// update loop in glamour (rendering is synchronous, and cost grows with size).
const readmeMaxBytes = 512 << 10

// classifyStatus maps a non-2xx GitHub response to an error. A 403 or 429 whose
// own X-RateLimit-Remaining header reads 0 is rate-limit exhaustion and returns
// ErrRateLimited; a 403 with remaining>0 is a genuine access denial and returns a
// generic HTTP error. A 401 is bad credentials and returns ErrTokenInvalid, so
// the one class of failure the user can actually fix carries a name instead of
// an anonymous "HTTP 401". Remaining is read from this response's own headers,
// never from the global rl snapshot, because a concurrent request may overwrite
// rl between this request's accounting and its classification.
func classifyStatus(resp *http.Response) error {
	remaining := resp.Header.Get("X-RateLimit-Remaining")
	path := ""
	if resp.Request != nil && resp.Request.URL != nil {
		path = resp.Request.URL.Path
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		if remaining == "0" {
			logx.Errorf("version.classifyStatus: %s http=%d remaining=%s: rate limited",
				path, resp.StatusCode, remaining)
			return ErrRateLimited
		}
	}
	// A 401 is worth a line: unlike a 404 it is neither conclusive nor normal,
	// and it is the one status whose fix is in the user's hands.
	if resp.StatusCode == http.StatusUnauthorized {
		logx.Errorf("version.classifyStatus: %s http=%d remaining=%s: token rejected",
			path, resp.StatusCode, remaining)
		return ErrTokenInvalid
	}
	// A 404 is a conclusive "not found" (a stale/private/renamed repo ref), not
	// a transient failure. It would recur on every startup and re-create the
	// session log each launch, defeating the "a log file means something went
	// wrong" signal — so classify it without logging. fetchRelease already
	// handles its own 404 as errNoReleases before reaching here.
	if resp.StatusCode != http.StatusNotFound {
		logx.Errorf("version.classifyStatus: %s http=%d remaining=%s", path, resp.StatusCode, remaining)
	}
	return fmt.Errorf("GitHub API: HTTP %d", resp.StatusCode)
}

// rateLimitResponse decodes the subset of GET /rate_limit we consume.
type rateLimitResponse struct {
	Resources struct {
		Core struct {
			Limit     int   `json:"limit"`
			Remaining int   `json:"remaining"`
			Reset     int64 `json:"reset"`
		} `json:"core"`
	} `json:"resources"`
}

// decodeCoreRate reads a /rate_limit response body into a RateLimit snapshot.
func decodeCoreRate(body io.Reader) (RateLimit, error) {
	data, err := io.ReadAll(body)
	if err != nil {
		return RateLimit{}, err
	}
	var rr rateLimitResponse
	if err := json.Unmarshal(data, &rr); err != nil {
		return RateLimit{}, err
	}
	return RateLimit{
		Limit:     rr.Resources.Core.Limit,
		Remaining: rr.Resources.Core.Remaining,
		Reset:     time.Unix(rr.Resources.Core.Reset, 0),
		Known:     true,
	}, nil
}

// FetchRate queries GET /rate_limit and merges the result into the shared
// snapshot, returning the merged value. The rate_limit endpoint does not
// consume core quota, so it is safe to call on demand (overlay open, refresh,
// startup seed) — but its numbers are advisory only: it can claim zero usage
// while real requests have been counted (see shouldReplaceRate), so it seeds
// an unknown snapshot and must never override a more informed one.
func FetchRate() (RateLimit, error) {
	req, err := http.NewRequest("GET", apiBase()+"/rate_limit", nil)
	if err != nil {
		return RateLimit{}, err
	}
	resp, err := doGH(req)
	if err != nil {
		return RateLimit{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return RateLimit{}, classifyStatus(resp)
	}
	snap, err := decodeCoreRate(resp.Body)
	if err != nil {
		return RateLimit{}, err
	}
	return mergeRateObservation(snap), nil
}

// FetchRateWithToken validates a candidate token by issuing GET /rate_limit with
// an explicit Authorization header. It does NOT touch tokenMem, the token file,
// or the global rl snapshot, so an unpersisted token never leaks into shared
// state. A 401 returns ErrTokenInvalid; callers persist via SetToken only after a
// successful (200) result.
//
// Going straight to ghClient rather than through doGH is load-bearing, not an
// incidental detail: doGH answers a 401 by retrying the request without the
// token, so this function would see that anonymous 200 and report a dead
// credential as valid — and then persist it. Validation is the one caller that
// must observe the rejection instead of surviving it.
func FetchRateWithToken(token string) (RateLimit, error) {
	req, err := http.NewRequest("GET", apiBase()+"/rate_limit", nil)
	if err != nil {
		return RateLimit{}, err
	}
	req.Header.Set("Accept", "application/vnd.github.v3+json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := ghClient.Do(req)
	if err != nil {
		return RateLimit{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized {
		return RateLimit{}, ErrTokenInvalid
	}
	if resp.StatusCode != http.StatusOK {
		return RateLimit{}, classifyStatus(resp)
	}
	return decodeCoreRate(resp.Body)
}

var cacheMu sync.Mutex

// testCacheDir overrides the cache directory in tests.
var testCacheDir string

// testAPIBase overrides the GitHub API base URL in tests.
var testAPIBase string

// SetConfigDirForTesting points both files this package writes — cache.json and
// the token (testTokenDir, token.go) — at dir, and returns a restore func.
//
// Exported like loader.SetConfigDirForTesting and for the same reason: a model
// test that drives the [a] overlay reaches SetToken, which rewrites the user's
// real GitHub token file, and any fetch path rewrites the real cache. Test
// binaries install this once in TestMain rather than relying on every test to
// remember. restore reverts to the previous overrides, so a nested per-test
// override cannot un-isolate the rest of the run.
func SetConfigDirForTesting(dir string) (restore func()) {
	prevCache, prevToken := testCacheDir, testTokenDir
	testCacheDir, testTokenDir = dir, dir
	return func() { testCacheDir, testTokenDir = prevCache, prevToken }
}

// ConfigDirOverrides reports the active cache/token overrides ("" in a normal
// run), so a test can assert its own isolation.
func ConfigDirOverrides() (cacheDir, tokenDir string) {
	return testCacheDir, testTokenDir
}

type CacheEntry struct {
	Latest      string         `json:"latest"`
	CheckedAt   time.Time      `json:"checked_at"`
	Body        string         `json:"body,omitempty"`
	HtmlUrl     string         `json:"html_url,omitempty"`
	PublishedAt string         `json:"published_at,omitempty"`
	RepoStatus  string         `json:"repo_status,omitempty"` // "active" or "archived"
	About       string         `json:"about,omitempty"`
	Stars       int            `json:"stars,omitempty"`
	Languages   map[string]int `json:"languages,omitempty"`
	Readme      string         `json:"readme,omitempty"`
	// RetryCard keeps the last good timestamp for a previously fresh card
	// when a forced check fails. The next normal lookup must retry it.
	RetryCard bool `json:"retry_card,omitempty"`
	// Neither README nor release-only queries settle repository metadata.
	ReadmeCheckedAt  time.Time `json:"readme_checked_at,omitzero"`
	ReleaseCheckedAt time.Time `json:"release_checked_at,omitzero"`
	// ReleaseMissing records that the last conclusive release fetch answered 404
	// ("no latest release"): a repo that never published one, a single release
	// converted to a draft, or a repo the token cannot see. It exists so that
	// negative can be remembered *without* clearing the release tuple
	// (Latest/Body/HtmlUrl/PublishedAt), which belongs to the shared repo card and
	// which every pass here preserves on a 404 — getRepoData writes the tuple only
	// when the fetch succeeded, getChangelog falls back to the cached body, and
	// SelfLatest would otherwise be the one writer that destroys another feature's
	// content. Maintained by every release fetch — all three of SelfLatest,
	// getRepoData and getChangelog set it on a 404 and clear it on a fetched
	// release, including getChangelog's error path, which is the *only* pass that
	// still reaches /releases/latest when CheckedAt is fresh and Body is empty.
	// Read only by the self-check, whose banner must not offer an update to a
	// release that is gone.
	ReleaseMissing bool `json:"release_missing,omitempty"`
}

// RepoCard holds full repository metadata for display in the TUI.
type RepoCard struct {
	About       string
	Stars       int
	Languages   map[string]int
	Latest      string
	PublishedAt string
	HtmlUrl     string
	Body        string
	RepoStatus  string
}

// ReleaseInfo holds full release metadata from GitHub.
type ReleaseInfo struct {
	Tag         string
	Body        string
	HtmlUrl     string
	PublishedAt string
}

// RepoData is the combined result of a single network pass over a repository:
// release + repo info + languages. It carries everything the TUI needs for the
// version line and the repo card, so version and card no longer each fetch the
// repo info separately.
type RepoData struct {
	// Partial means that one core endpoint succeeded and the other failed.
	// On a total failure all returned fields come from the cache.
	Partial     bool
	Latest      string
	RepoStatus  string
	About       string
	Stars       int
	Languages   map[string]int
	Body        string
	HtmlUrl     string
	PublishedAt string
	// Err carries the more actionable of the two core fetches' errors (see
	// pickFetchErr) so callers can name what went wrong instead of showing a
	// silent no-op. ErrRateLimited is the one class with a specific answer;
	// everything else is transient. A definitive "no releases" is not a failure
	// and never lands here. The returned data may still hold stale values from
	// the cache — the error is advisory, not a signal that the data is unusable.
	Err error
	// Conclusive reports that this answer settles the tool for the cache window:
	// the entry is fresh, either because a pass just stamped CheckedAt or because
	// it already was. It is false on exactly the passes that deliberately left the
	// entry stale for a retry — a total fetch failure, and a partial one whose
	// missing half must still be refilled.
	//
	// It exists because Err cannot carry that, and still cannot now that Err
	// names every failure class: a definitive "no releases" is a nil Err on a
	// pass that settled the tool, while a rate-limited pass that served a stale
	// card is a non-nil Err on one that did not. The two questions — what went
	// wrong, and is this tool done for the window — have different answers, and a
	// consumer that read "no error" as "answered" stopped retrying on exactly the
	// passes that fetched nothing (internal/model's remoteAnswered marker did).
	Conclusive bool
}

// pickFetchErr chooses which of the two core fetches' errors reaches the caller.
// ErrRateLimited outranks everything else: it is the one class with an answer
// the user can act on (wait, or add a token), while every other failure — 401,
// 5xx, timeout, DNS, a broken transport — is transient and gets the same
// treatment, so the UI has nothing to tell them apart with and picking between
// them would be arbitrary. errNoReleases never participates: a repo without
// releases is a conclusive negative, not a failure, and surfacing it as one
// would put an error on the most ordinary card there is.
func pickFetchErr(relErr, infoErr error) error {
	if errors.Is(relErr, ErrRateLimited) || errors.Is(infoErr, ErrRateLimited) {
		return ErrRateLimited
	}
	if relErr != nil && !errors.Is(relErr, errNoReleases) {
		return relErr
	}
	if infoErr != nil {
		return infoErr
	}
	return nil
}

func repoDataFromEntry(e CacheEntry) RepoData {
	return RepoData{
		Latest:      e.Latest,
		RepoStatus:  e.RepoStatus,
		About:       e.About,
		Stars:       e.Stars,
		Languages:   e.Languages,
		Body:        e.Body,
		HtmlUrl:     e.HtmlUrl,
		PublishedAt: e.PublishedAt,
	}
}

type Cache map[string]CacheEntry

// A repository response always sets RepoStatus, even for an empty
// description. Older caches can carry a CheckedAt from release notes alone.
func (e CacheEntry) cardFresh() bool {
	return !e.RetryCard && e.RepoStatus != "" && time.Since(e.CheckedAt) < cacheTTL
}

// GetRepoData merges the release, repository info and languages. Only
// conclusive release and repository responses settle a card for the TTL.
// Languages are optional. A failed refresh keeps previous values available.
func GetRepoData(githubField string) RepoData {
	return getRepoData(githubField, false)
}

// RefreshRepoData force-refreshes a tool's repo data, bypassing the cache TTL.
// It makes the same single network pass as GetRepoData and writes through the
// same updateCacheEntry merge — including the conclusive-CheckedAt guard — so a
// forced refresh that hits a rate limit on repo-info does not poison the entry.
func RefreshRepoData(githubField string) RepoData {
	return getRepoData(githubField, true)
}

// A forced check bypasses the TTL and can leave a warm entry due for retry.
func getRepoData(githubField string, force bool) RepoData {
	if githubField == "" {
		return RepoData{}
	}
	repo := extractRepo(githubField)
	if repo == "" {
		return RepoData{}
	}

	entry, cached := cachedEntry(repo)
	if !force && cached && entry.cardFresh() {
		d := repoDataFromEntry(entry)
		// A fresh entry is a settled one: some earlier pass stamped CheckedAt
		// under the conclusiveness rule below.
		d.Conclusive = true
		return d
	}

	info, relErr := fetchRelease(repo)
	repoStatus, about, stars, infoErr := fetchRepoInfo(repo)

	// Surface the more actionable failure so the UI can name it instead of
	// rendering a silent no-op. The data itself may still carry stale cache
	// values; the error is advisory.
	fetchErr := pickFetchErr(relErr, infoErr)

	// Skip languages when neither core endpoint returned usable data.
	// Keep a cold miss off disk. For a failed forced refresh of a warm
	// card, invalidate only the snapshot we actually tried to refresh.
	retryWarm := force && entry.cardFresh()
	if relErr != nil && infoErr != nil {
		if retryWarm {
			updateCacheEntry(repo, func(e CacheEntry) CacheEntry {
				if e.CheckedAt.Equal(entry.CheckedAt) {
					e.RetryCard = true
				}
				return e
			})
		}
		d := repoDataFromEntry(entry)
		d.Err = fetchErr
		return d
	}
	langs, _ := fetchLanguages(repo)

	// Only a conclusive pass may advance CheckedAt (mark the entry fresh). A
	// core fetch is conclusive when it either succeeded or returned a definitive
	// negative (a repo with no releases). A transient failure — rate limit,
	// network, 5xx — on either core endpoint must leave CheckedAt stale so the
	// next start retries and fills the gap. Otherwise a partial write (e.g.
	// release + languages succeed but repo-info is rate-limited) would stamp the
	// entry fresh for the full TTL with About/stars/maintenance permanently
	// blank until the cache expires. Only the two CORE endpoints decide this —
	// the tags fallback below is a side pass and deliberately has no vote.
	relConclusive := relErr == nil || errors.Is(relErr, errNoReleases)
	infoConclusive := infoErr == nil
	conclusive := relConclusive && infoConclusive

	// A repo that publishes git tags but never cut a release still has a latest
	// version, and without it the card cannot tell an outdated install from an
	// up-to-date one. The tags pass fires only on the definitive 404 and only
	// after the total-failure return above — a rate-limited pass must not spend a
	// request whose result is then discarded. Its outcome deliberately does NOT
	// enter the conclusive decision: a transient tags failure degrades to exactly
	// the previous behavior (conclusive-but-blank Latest for the window) instead
	// of vetoing the stamp and re-spending the repo-info requests every launch.
	tagFallback := ""
	if errors.Is(relErr, errNoReleases) {
		tagFallback, _ = fetchLatestTag(repo)
	}

	var stored CacheEntry
	updateCacheEntry(repo, func(existing CacheEntry) CacheEntry {
		e := existing
		if conclusive {
			e.CheckedAt = time.Now()
			e.RetryCard = false
		} else if retryWarm && e.CheckedAt.Equal(entry.CheckedAt) {
			e.RetryCard = true
		}
		// The release half of the write — tuple on success, ReleaseMissing both
		// ways — is applyReleaseOutcome's single definition, shared with the two
		// other passes that fetch a release, so no writer can maintain one half of
		// the flag's contract and forget the other.
		e = applyReleaseOutcome(e, info, relErr)
		// The tag write sits beside applyReleaseOutcome, never inside it: a tag
		// is not a release, so it fills Latest alone and leaves ReleaseMissing
		// true (the self-check must stay quiet — a banner would offer an update
		// that has no release page). It is gated on the entry carrying NO release
		// tuple, because applyReleaseOutcome deliberately preserves a deleted
		// release's notes and URL on a 404: a tag written over them would render
		// the new version beside the old release's notes and clickable link, and
		// getChangelog's cached-body gate would serve that hybrid all window.
		if tagFallback != "" && e.Body == "" && e.HtmlUrl == "" && e.PublishedAt == "" {
			e.Latest = tagFallback
		}
		if infoErr == nil {
			e.RepoStatus = repoStatus
			e.About = about
			e.Stars = stars
		}
		if langs != nil {
			e.Languages = langs
		}
		stored = e
		return e
	})
	d := repoDataFromEntry(stored)
	d.Partial = fetchErr != nil
	d.Err = fetchErr
	d.Conclusive = conclusive
	return d
}

// GetChangelog returns full release info for a tool's github field.
// Uses cache when fresh and body is present; fetches otherwise.
func GetChangelog(githubField string) (ReleaseInfo, error) {
	return getChangelog(githubField, false)
}

// RefreshChangelog force-refreshes a tool's release notes, bypassing the cache
// TTL. On fetch error it still falls back to the cached body when present.
func RefreshChangelog(githubField string) (ReleaseInfo, error) {
	return getChangelog(githubField, true)
}

// getChangelog is the shared implementation. force skips only the freshness
// short-circuit; the fetch and cached-fallback logic are identical on both paths.
func getChangelog(githubField string, force bool) (ReleaseInfo, error) {
	if githubField == "" {
		return ReleaseInfo{}, fmt.Errorf("no github field")
	}
	repo := extractRepo(githubField)
	if repo == "" {
		return ReleaseInfo{}, fmt.Errorf("cannot parse github field: %q", githubField)
	}

	entry, cached := cachedEntry(repo)

	if !force && cached && entry.Body != "" &&
		(entry.cardFresh() || time.Since(entry.ReleaseCheckedAt) < cacheTTL) {
		return ReleaseInfo{Tag: entry.Latest, Body: entry.Body, HtmlUrl: entry.HtmlUrl, PublishedAt: entry.PublishedAt}, nil
	}

	info, err := fetchRelease(repo)
	if err != nil {
		// A 404 is conclusive, so it is recorded as a flag here too — the tuple
		// below is still served from cache, this pass destroys nothing (see
		// CacheEntry.ReleaseMissing). It matters because this is the only pass
		// that reaches /releases/latest when CheckedAt is fresh but Body is empty
		// (a release published without notes): getRepoData short-circuits, so
		// without this write nobody would observe a release that has since been
		// deleted or drafted, and the self-check's cached-tag branch would keep
		// offering it for the rest of the TTL.
		if errors.Is(err, errNoReleases) {
			markReleaseMissing(repo)
		}
		// A README or repo-info entry alone says nothing about a release.
		// A confirmed 404 with no retained tuple simply has no notes.
		if entry.Body != "" || entry.HtmlUrl != "" || errors.Is(err, errNoReleases) {
			return ReleaseInfo{Tag: entry.Latest, Body: entry.Body, HtmlUrl: entry.HtmlUrl, PublishedAt: entry.PublishedAt}, nil
		}
		return ReleaseInfo{}, err
	}

	// Mutate a copy of the existing entry instead of building a literal: a
	// literal only carries the fields it knows about and silently wipes every
	// other one (Readme/ReadmeCheckedAt) on each changelog fetch. The release half
	// of the write is applyReleaseOutcome's, shared with the two other passes that
	// fetch a release; this one only adds its own freshness stamp.
	updateCacheEntry(repo, func(existing CacheEntry) CacheEntry {
		e := applyReleaseOutcome(existing, info, nil)
		e.ReleaseCheckedAt = time.Now()
		return e
	})
	return info, nil
}

// GetReadme returns the raw README markdown for a tool's github field, served
// from cache.json while within TTL and fetched otherwise. It costs one request
// per tool per TTL window.
func GetReadme(githubField string) (string, error) {
	return getReadme(githubField, false)
}

// RefreshReadme force-refreshes a tool's README, bypassing the cache TTL. On a
// fetch error it still falls back to a cached README when one is present.
func RefreshReadme(githubField string) (string, error) {
	return getReadme(githubField, true)
}

// getReadme is the shared implementation. force skips only the freshness
// short-circuit; the fetch and cached-fallback logic are identical on both
// paths. A failed fetch never advances ReadmeCheckedAt, so a rate-limited or
// offline attempt does not poison the entry as fresh-but-blank for the TTL.
func getReadme(githubField string, force bool) (string, error) {
	if githubField == "" {
		return "", fmt.Errorf("no github field")
	}
	repo := extractRepo(githubField)
	if repo == "" {
		return "", fmt.Errorf("cannot parse github field: %q", githubField)
	}

	entry, cached := cachedEntry(repo)

	if !force && cached && time.Since(entry.ReadmeCheckedAt) < cacheTTL && entry.Readme != "" {
		return entry.Readme, nil
	}

	md, err := fetchReadme(repo)
	if err != nil {
		// Known content wins over a transient failure; a 404 has no content to
		// fall back to and surfaces as ErrNoReadme.
		if entry.Readme != "" && !errors.Is(err, ErrNoReadme) {
			return entry.Readme, nil
		}
		return "", err
	}

	updateCacheEntry(repo, func(existing CacheEntry) CacheEntry {
		e := existing
		e.Readme = md
		e.ReadmeCheckedAt = time.Now()
		return e
	})
	return md, nil
}

// fetchReadme GETs /repos/{repo}/readme with the raw media type, so the response
// body is the README markdown itself rather than a base64-wrapped JSON envelope.
func fetchReadme(repo string) (string, error) {
	url := apiBase() + "/repos/" + repo + "/readme"
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return "", err
	}
	// Pre-set Accept: doGH only defaults it when the caller left it empty.
	req.Header.Set("Accept", "application/vnd.github.raw+json")
	resp, err := doGH(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return "", ErrNoReadme
	}
	if resp.StatusCode != http.StatusOK {
		return "", classifyStatus(resp)
	}
	// Bounded read: the body is cached to disk and then glamour-parsed inside
	// the Bubble Tea update loop, so an outsized README would both bloat
	// cache.json and stall a keystroke. Truncation is marked so the panel does
	// not silently look complete.
	data, err := io.ReadAll(io.LimitReader(resp.Body, readmeMaxBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > readmeMaxBytes {
		return string(data[:readmeMaxBytes]) + "\n\n*(README truncated)*\n", nil
	}
	return string(data), nil
}

func apiBase() string {
	if testAPIBase != "" {
		return testAPIBase
	}
	return "https://api.github.com"
}

func fetchRepoInfo(repo string) (status, about string, stars int, err error) {
	url := apiBase() + "/repos/" + repo
	req, reqErr := http.NewRequest("GET", url, nil)
	if reqErr != nil {
		return "", "", 0, reqErr
	}
	resp, doErr := doGH(req)
	if doErr != nil {
		return "", "", 0, doErr
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", "", 0, classifyStatus(resp)
	}
	data, readErr := io.ReadAll(resp.Body)
	if readErr != nil {
		return "", "", 0, readErr
	}
	var info struct {
		Archived        bool   `json:"archived"`
		Description     string `json:"description"`
		StargazersCount int    `json:"stargazers_count"`
	}
	if unmarshalErr := json.Unmarshal(data, &info); unmarshalErr != nil {
		return "", "", 0, unmarshalErr
	}
	if info.Archived {
		return "archived", info.Description, info.StargazersCount, nil
	}
	return "active", info.Description, info.StargazersCount, nil
}

func fetchLanguages(repo string) (map[string]int, error) {
	url := apiBase() + "/repos/" + repo + "/languages"
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := doGH(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, classifyStatus(resp)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	var langs map[string]int
	if err := json.Unmarshal(data, &langs); err != nil {
		return nil, err
	}
	return langs, nil
}

// fetchLatestTag reads the first page of GET /repos/{owner}/{repo}/tags and
// returns the highest tag on it. It exists for the repos that publish git tags
// and never cut a GitHub release: their card used to show no latest at all, so
// keepkit could not tell an outdated install from an up-to-date one.
//
// GitHub orders tags by creation, not by version, so the pick is the semver
// maximum via IsNewer rather than the first entry (v1.9.0 routinely precedes
// v1.10.0). When nothing on the page canonicalizes — date tags, build stamps —
// the first entry is returned as-is: the list is still the repo's own order and
// something the user recognizes beats nothing. An empty list answers "".
func fetchLatestTag(repo string) (string, error) {
	req, err := http.NewRequest("GET", apiBase()+"/repos/"+repo+"/tags", nil)
	if err != nil {
		return "", err
	}
	resp, err := doGH(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", classifyStatus(resp)
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	var tags []struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &tags); err != nil {
		return "", err
	}
	if len(tags) == 0 {
		return "", nil
	}
	best := ""
	for _, t := range tags {
		if canonSemver(t.Name) == "" {
			continue
		}
		if best == "" || IsNewer(best, t.Name) {
			best = t.Name
		}
	}
	if best == "" {
		return tags[0].Name, nil
	}
	return best, nil
}

// A card, its release notes and the self-check can ask for the same
// release concurrently. Share only the HTTP pass currently in flight.
// A credential change must start a separate request.
type releaseCall struct {
	done chan struct{}
	info ReleaseInfo
	err  error
}

var releaseCalls sync.Map

func fetchRelease(repo string) (ReleaseInfo, error) {
	token := resolveToken()
	key := struct{ repo, token string }{repo, token}
	call := &releaseCall{done: make(chan struct{})}
	if active, ok := releaseCalls.LoadOrStore(key, call); ok {
		shared := active.(*releaseCall)
		<-shared.done
		return shared.info, shared.err
	}
	defer close(call.done)
	defer releaseCalls.Delete(key)
	call.info, call.err = requestRelease(repo, token)
	return call.info, call.err
}

func requestRelease(repo, token string) (ReleaseInfo, error) {
	url := apiBase() + "/repos/" + repo + "/releases/latest"

	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return ReleaseInfo{}, err
	}
	resp, err := doGHWithToken(req, token)
	if err != nil {
		return ReleaseInfo{}, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return ReleaseInfo{}, errNoReleases
	}
	if resp.StatusCode != http.StatusOK {
		return ReleaseInfo{}, classifyStatus(resp)
	}

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return ReleaseInfo{}, err
	}

	var release struct {
		TagName     string `json:"tag_name"`
		Body        string `json:"body"`
		HtmlUrl     string `json:"html_url"`
		PublishedAt string `json:"published_at"`
	}
	if err := json.Unmarshal(data, &release); err != nil {
		return ReleaseInfo{}, err
	}
	return ReleaseInfo{
		Tag:         release.TagName,
		Body:        release.Body,
		HtmlUrl:     release.HtmlUrl,
		PublishedAt: release.PublishedAt,
	}, nil
}

func extractRepo(githubField string) string {
	return loader.NormalizeRepo(githubField)
}

func cacheFilePath() (string, error) {
	if testCacheDir != "" {
		return filepath.Join(testCacheDir, "cache.json"), nil
	}
	base, err := configdir.Base()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "keepkit", "cache.json"), nil
}

// The immutable snapshot belongs to a particular file, including its identity:
// another KeepKit session can atomically replace it with a file of the same size.
// Readers never expose the shared map or its nested language maps.
var snapshot struct {
	sync.Mutex
	path string
	info os.FileInfo
	data Cache
}

func cachedEntry(repo string) (CacheEntry, bool) {
	entry, ok := cacheSnapshot()[repo]
	entry.Languages = maps.Clone(entry.Languages)
	return entry, ok
}

// LoadCache returns a private, writable copy for read-modify-write callers.
func LoadCache() Cache {
	data := cacheSnapshot()
	out := make(Cache, len(data))
	for repo, entry := range data {
		entry.Languages = maps.Clone(entry.Languages)
		out[repo] = entry
	}
	return out
}

func cacheSnapshot() Cache {
	path, err := cacheFilePath()
	if err != nil {
		logx.Errorf("version.LoadCache: resolve path: %v", err)
		return nil
	}
	snapshot.Lock()
	defer snapshot.Unlock()
	info, err := os.Stat(path)
	if err != nil {
		snapshot.data, snapshot.info = nil, nil
		if !os.IsNotExist(err) {
			logx.Errorf("version.LoadCache: stat %s: %v", path, err)
		}
		return nil
	}
	prev := snapshot.info
	if snapshot.path == path && prev != nil && os.SameFile(info, prev) &&
		info.Size() == prev.Size() && info.ModTime().Equal(prev.ModTime()) {
		return snapshot.data
	}
	// Stat before reading: a replacement during the read forces another
	// lookup on the next call rather than pinning old data to a new file.
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			logx.Errorf("version.LoadCache: read %s: %v", path, err)
		}
		return nil
	}
	var c Cache
	if err := json.Unmarshal(data, &c); err != nil {
		logx.Errorf("version.LoadCache: parse %s: %v", path, err)
		return nil
	}
	snapshot.path, snapshot.info, snapshot.data = path, info, c
	return c
}

// updateCacheEntry atomically applies mutate to a single repo's cache entry.
// It holds cacheMu across a fresh LoadCache → mutate → SaveCache cycle so that
// concurrent goroutines never overwrite each other's writes: mutate receives the
// current on-disk entry (or a zero value if absent) and must return the entry to
// store, pulling any fields it doesn't set from existing.
func updateCacheEntry(repo string, mutate func(existing CacheEntry) CacheEntry) {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	cache := LoadCache()
	cache[repo] = mutate(cache[repo])
	SaveCache(cache)
}

// applyReleaseOutcome folds the result of one /releases/latest fetch into a cache
// entry. It is the single definition of what a release fetch does to the entry,
// used by all three passes that make one (getRepoData, getChangelog, SelfLatest)
// so the two halves of the ReleaseMissing contract — set on a 404, cleared on a
// fetched release — cannot be maintained by one writer and forgotten by the next.
//
// The release tuple is written only on success: it belongs to the shared repo
// card, and a 404 records the negative in the flag instead of destroying content
// another feature displays (see CacheEntry.ReleaseMissing). A transient failure
// (rate limit, network, 5xx) touches nothing at all — the entry stays as it was so
// the next pass retries. Freshness timestamps are the caller's business: each pass
// stamps its own (CheckedAt / ReleaseCheckedAt) under its own conclusiveness rule.
//
// Latest has a second provenance since the tags fallback: getRepoData may write a
// git tag into it BESIDE this function, never through it, on the 404 path and only
// when no release tuple is there to contradict it. A tag is not a release, so that
// write leaves ReleaseMissing alone — which is why the flag stays the self-check's
// answer to "is there a release to offer".
func applyReleaseOutcome(e CacheEntry, info ReleaseInfo, err error) CacheEntry {
	switch {
	case err == nil:
		e.Latest = info.Tag
		e.Body = info.Body
		e.HtmlUrl = info.HtmlUrl
		e.PublishedAt = info.PublishedAt
		e.ReleaseMissing = false
	case errors.Is(err, errNoReleases):
		e.ReleaseMissing = true
	}
	return e
}

// markReleaseMissing records a 404 on its own, for the one caller that observes
// the negative outside an entry write it was making anyway (getChangelog's error
// path, which serves the cached tuple and has nothing else to store).
func markReleaseMissing(repo string) {
	updateCacheEntry(repo, func(existing CacheEntry) CacheEntry {
		return applyReleaseOutcome(existing, ReleaseInfo{}, errNoReleases)
	})
}

func SaveCache(c Cache) {
	path, err := cacheFilePath()
	if err != nil {
		logx.Errorf("version.SaveCache: resolve path: %v", err)
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		logx.Errorf("version.SaveCache: mkdir %s: %v", filepath.Dir(path), err)
		return
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		logx.Errorf("version.SaveCache: marshal: %v", err)
		return
	}
	if err := replaceCache(path, data); err != nil {
		logx.Errorf("version.SaveCache: write %s: %v", path, err)
	}
}

// Readers do not take cacheMu. Publish only a closed, complete file, on
// the same filesystem as the destination. A failed write leaves the old
// snapshot available, including cached READMEs from private repositories.
func replaceCache(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".cache-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) //nolint:errcheck
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}
