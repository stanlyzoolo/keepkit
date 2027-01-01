package version

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestChangelogDoesNotSettleCard(t *testing.T) {
	hits := apiServer(t, apiHandlers{})
	const repo = "owner/repo"
	if info, err := GetChangelog(repo); err != nil || info.Body != "notes" {
		t.Fatal(info, err)
	}
	if _, err := GetChangelog(repo); err != nil {
		t.Fatal(err)
	}
	if rel, info := hits.counts(); rel != 1 || info != 0 {
		t.Fatalf("expected one notes request, got %d / %d", rel, info)
	}
	if !LoadCache()[repo].CheckedAt.IsZero() {
		t.Error("release notes made an unfetched card fresh")
	}
	if got := GetRepoData(repo); !got.Conclusive || got.About != "tracker" || got.Stars != 5 {
		t.Fatalf("missing card: %+v", got)
	}
}

func TestLegacyReleaseOnlyCacheFetchesMissingCard(t *testing.T) {
	apiServer(t, apiHandlers{})
	const repo = "owner/repo"
	SaveCache(Cache{repo: {CheckedAt: time.Now(), Latest: "v1", Body: "old notes"}})
	if got := GetRepoData(repo); got.About != "tracker" || got.RepoStatus != "active" {
		t.Fatalf("legacy card stayed empty: %+v", got)
	}
}

func TestForcedRefreshRecoversBeforeTTL(t *testing.T) {
	for _, part := range []string{"release", "repo", "both"} {
		t.Run(part, func(t *testing.T) {
			var offline atomic.Bool
			fail := func(endpoint string) bool { return offline.Load() && (part == endpoint || part == "both") }
			hits := apiServer(t, apiHandlers{
				release: func(w http.ResponseWriter, _ *http.Request) {
					if fail("release") {
						w.WriteHeader(http.StatusBadGateway)
						return
					}
					if _, err := fmt.Fprint(w, `{"tag_name":"v2.0.0","body":"new notes"}`); err != nil {
						t.Error(err)
					}
				},
				repoInfo: func(w http.ResponseWriter, _ *http.Request) {
					if fail("repo") {
						w.WriteHeader(http.StatusServiceUnavailable)
						return
					}
					if _, err := fmt.Fprint(w, `{"description":"back online","stargazers_count":9}`); err != nil {
						t.Error(err)
					}
				},
			})
			const repo = "owner/repo"
			SaveCache(Cache{repo: {CheckedAt: time.Now(), Latest: "v1.0.0", Body: "old notes", RepoStatus: "active", About: "old description", Readme: "# local"}})
			offline.Store(true)
			bad := RefreshRepoData(repo)
			if bad.Partial != (part != "both") || bad.Err == nil || bad.Conclusive || bad.Latest == "" || bad.About == "" {
				t.Fatalf("lost fallback: %+v", bad)
			}
			if !fail("release") {
				if _, err := RefreshChangelog(repo); err != nil {
					t.Fatal(err)
				}
			}
			offline.Store(false)
			got := GetRepoData(repo)
			if got.Err != nil || !got.Conclusive || got.Latest != "v2.0.0" || got.About != "back online" || LoadCache()[repo].Readme != "# local" {
				t.Fatalf("failed to recover: %+v", got)
			}
			GetRepoData(repo)
			if _, n := hits.counts(); n != 2 {
				t.Fatalf("want failure, recovery, then cache hit; got %d metadata requests", n)
			}
		})
	}
}

func TestIncompleteCacheCannotAnswerChangelog(t *testing.T) {
	apiServer(t, apiHandlers{release: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) }})
	if _, err := GetReadme("owner/tool"); err != nil {
		t.Fatal(err)
	}
	if _, err := GetChangelog("owner/tool"); err == nil {
		t.Fatal("README cache hid release endpoint error")
	}
	updateCacheEntry("owner/tool", func(e CacheEntry) CacheEntry {
		e.Latest = "v2"
		return e
	})
	if _, err := GetChangelog("owner/tool"); err == nil {
		t.Fatal("tag alone hid release endpoint error")
	}
}
